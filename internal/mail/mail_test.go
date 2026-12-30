package mail_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	reports "audit/internal/mail"
	"audit/internal/model"
	"audit/internal/pdf"
	"audit/internal/testkit"
)

func TestOneEmailToEverybody(t *testing.T) {
	t.Parallel()
	for _, security := range []model.MailSecurity{model.MailSecurityStartTLS, model.MailSecurityTLS, model.MailSecurityNone} {
		t.Run(string(security), func(t *testing.T) {
			t.Parallel()
			k := newKit(t, security)
			k.connect()
			id := k.save(slices.Concat(to("to", "tom", "priya"), to("cc", "office"), to("bcc", "secretly")))
			k.run()
			k.expect(id, model.SendSent, "tom sent", "priya sent", "office sent", "secretly sent")
			took := k.server.Took()
			if len(took) != 1 || len(took[0].To) != 4 || took[0].From != "audits@northside.example" {
				t.Fatalf("%d emails: %v", len(took), took)
			}
			if strings.Contains(strings.ToLower(took[0].Data), "secretly") || strings.Contains(strings.ToLower(took[0].Data), "bcc:") {
				t.Error("the email tells who is in bcc")
			}
			m := read(t, took[0].Data)
			for name, want := range map[string]string{
				"To": "<tom@northside.example>, <priya@northside.example>", "Cc": "<office@northside.example>",
				"From": `"Northside audits" <audits@northside.example>`, "Subject": "Fire safety report",
			} {
				if got := m.words(t, name); got != want {
					t.Errorf("%s: %s, want %s", name, got, want)
				}
			}
			if m.pdf != "%PDF-1.7 a report" || m.pdfName != "Fire safety, Harbour Street, 2027-01-12.pdf" {
				t.Errorf("the PDF is %q, called %q", m.pdf, m.pdfName)
			}
			want := "Hello,\nHere it is.\n\n80%. No critical failures\n8 passed, 2 failed\n4. Exit signs lit\n10. Fire log up to date\n"
			if m.text != want {
				t.Errorf("the text is %q, want %q", m.text, want)
			}
			if send := k.sent(id); send.SentAt == nil || send.By != "Amara Osei" || send.Reason != "" {
				t.Errorf("the send is %+v", send)
			}
			k.wait(48 * time.Hour)
			k.run()
			k.expectCopies(map[string]int{"tom": 1, "priya": 1, "office": 1, "secretly": 1})
		})
	}
}

func TestAnEmailToEach(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.deliver(func(d *model.Delivery) { d.Combined, d.Highlights = false, false })
	id := k.save(slices.Concat(to("to", "tom", "priya"), to("cc", "office"), to("bcc", "secretly")))
	k.run()
	k.expect(id, model.SendSent, "tom sent", "priya sent", "office sent", "secretly sent")
	ids := map[string]bool{}
	for _, mail := range k.server.Took() {
		if len(mail.To) != 1 {
			t.Fatalf("an email to %v", mail.To)
		}
		m := read(t, mail.Data)
		ids[m.Get("Message-ID")] = true
		want := "<" + mail.To[0] + ">"
		if mail.To[0] == "secretly@northside.example" {
			want = "undisclosed-recipients:;"
		}
		if m.Get("To") != want || m.Get("Cc") != "" {
			t.Errorf("the one to %s says to %q, cc %q", mail.To[0], m.Get("To"), m.Get("Cc"))
		}
		for _, other := range []string{"tom", "priya", "office", "secretly"} {
			if strings.Contains(mail.Data, other+"@") && (mail.To[0] != other+"@northside.example" || other == "secretly") {
				t.Errorf("the one to %s names %s", mail.To[0], other)
			}
		}
		if strings.Contains(m.text, "failed") {
			t.Error("the highlights are there")
		}
	}
	if len(ids) != 4 {
		t.Errorf("%d different ids", len(ids))
	}
	k.expectCopies(map[string]int{"tom": 1, "priya": 1, "office": 1, "secretly": 1})
}

func TestOnlyBcc(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityTLS)
	k.connect()
	k.save(to("bcc", "secretly", "quietly"))
	k.run()
	took := k.server.Took()
	if len(took) != 1 || strings.Contains(took[0].Data, "secretly") || strings.Contains(took[0].Data, "quietly") {
		t.Fatalf("%v", took)
	}
	if to := read(t, took[0].Data).Header["To"]; !slices.Equal(to, []string{"undisclosed-recipients:;"}) {
		t.Errorf("to %v", to)
	}
}

// refusing makes the mail server answer this for one address, as often as times says.
func (k *kit) refusing(name, answer string, times int) {
	k.server.Lock()
	defer k.server.Unlock()
	var mu sync.Mutex
	k.server.Answer = func(command, argument string) string {
		mu.Lock()
		defer mu.Unlock()
		if command != "RCPT" || argument != name+"@northside.example" || times == 0 {
			return ""
		}
		times--
		return answer
	}
}

func TestARefusedAddressDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	for _, combined := range []bool{true, false} {
		t.Run(fmt.Sprintf("combined %v", combined), func(t *testing.T) {
			t.Parallel()
			k := newKit(t, model.MailSecurityStartTLS)
			k.connect()
			k.deliver(func(d *model.Delivery) { d.Combined = combined })
			k.refusing("priya", "550 5.1.1 nobody here", -1)
			id := k.save(to("to", "tom", "priya", "joel"))
			k.run()
			k.expect(id, model.SendFailed, "tom sent", "priya failed", "joel sent")
			if reason := k.sent(id).Recipients[1].Reason; reason != "The mail server refused this address." {
				t.Errorf("the reason is %q", reason)
			}
			if !strings.Contains(k.log.String(), "nobody here") {
				t.Error("the log does not have the answer of the mail server")
			}
			k.refusing("priya", "", 0)
			k.wait(48 * time.Hour)
			k.run()
			k.expectCopies(map[string]int{"tom": 1, "joel": 1})
		})
	}
}

// One address is refused for now. The try after it goes to that address only, with the same email.
func TestATryGoesOnlyToThoseWhoAreLeft(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		combined bool
		answer   string
		first    map[string]int
	}{
		"combined, not now":        {true, "451 4.7.1 later", map[string]int{"a": 1, "b": 1, "d": 1, "e": 1}},
		"separate, not now":        {false, "451 4.7.1 later", map[string]int{"a": 1, "b": 1, "d": 1, "e": 1}},
		"separate, the line broke": {false, testkit.HangUp, map[string]int{"a": 1, "b": 1}},
		"combined, the line broke": {true, testkit.HangUp, map[string]int{}},
		"separate, hanging up":     {false, "421 4.3.2 closing", map[string]int{"a": 1, "b": 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t, model.MailSecurityStartTLS)
			k.connect()
			k.deliver(func(d *model.Delivery) { d.Combined = test.combined })
			k.refusing("c", test.answer, 1)
			id := k.save(slices.Concat(to("to", "a", "b", "c", "d"), to("bcc", "e")))
			k.run()
			k.expectCopies(test.first)
			send := k.sent(id)
			if send.Status != model.SendWaiting || send.Reason == "" || send.NextAt == nil {
				t.Errorf("the send is %+v", send)
			}
			k.run()
			k.expectCopies(test.first) // not before its time
			k.wait(time.Minute)
			k.run()
			k.expect(id, model.SendSent, "a sent", "b sent", "c sent", "d sent", "e sent")
			k.expectCopies(map[string]int{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1})
			ids := map[string]bool{}
			for _, mail := range k.server.Took() {
				ids[read(t, mail.Data).Get("Message-ID")] = true
			}
			if want := map[bool]int{true: 1, false: 5}[test.combined]; len(ids) != want {
				t.Errorf("%d ids, want %d", len(ids), want)
			}
		})
	}
}

// The mail server took the email, and the connection broke before it could say so. Nobody can tell, so that one is
// tried again as the same email. The others are left alone.
func TestDroppedAfterTheEmailWasTaken(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.deliver(func(d *model.Delivery) { d.Combined = false })
	var emails, breaks int
	k.server.Lock()
	k.server.Answer = func(command, _ string) string {
		if command == "." {
			if emails++; emails == 2 || breaks > 0 {
				breaks++
				return testkit.HangUp
			}
		}
		return ""
	}
	k.server.Unlock()
	id := k.save(to("to", "tom", "priya", "joel"))
	k.run()
	k.expect(id, model.SendWaiting, "tom sent", "priya waiting", "joel waiting")
	if reason := k.sent(id).Recipients[1].Reason; reason != "The connection broke before the mail server answered. It may have arrived all the same." {
		t.Errorf("the reason is %q", reason)
	}
	if reason := k.sent(id).Recipients[2].Reason; strings.Contains(reason, "may have arrived") {
		t.Errorf("joel was not tried, but the reason is %q", reason)
	}
	k.server.Lock()
	k.server.Answer = nil
	k.server.Unlock()
	k.wait(time.Minute)
	k.run()
	k.expect(id, model.SendSent, "tom sent", "priya sent", "joel sent")
	k.expectCopies(map[string]int{"tom": 1, "priya": 2, "joel": 1})
	var ids []string
	for _, mail := range k.server.Took() {
		if mail.To[0] == "priya@northside.example" {
			ids = append(ids, read(t, mail.Data).Get("Message-ID"))
		}
	}
	if len(ids) != 2 || ids[0] != ids[1] {
		t.Errorf("the ids are %v", ids)
	}
}

func TestSixTriesOverADay(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	tries := 0
	k.server.Lock()
	k.server.Answer = func(command, _ string) string {
		if command == "MAIL" {
			tries++
			return "451 later"
		}
		return ""
	}
	k.server.Unlock()
	id := k.save(to("to", "tom"))
	k.run()
	for i, wait := range []time.Duration{time.Minute, 10 * time.Minute, time.Hour, 5 * time.Hour, 18 * time.Hour} {
		k.expect(id, model.SendWaiting, "tom waiting")
		k.wait(wait - time.Second)
		k.run()
		if tries != i+1 {
			t.Fatalf("a second too early: %d tries", tries)
		}
		k.wait(time.Second)
		k.run()
		if tries != i+2 {
			t.Fatalf("%d tries, want %d", tries, i+2)
		}
	}
	k.expect(id, model.SendFailed, "tom failed")
	if send := k.sent(id); send.Reason != "The mail server cannot take emails right now." || send.NextAt != nil {
		t.Errorf("%+v", send)
	}
	k.wait(48 * time.Hour)
	k.run()
	if tries != 6 {
		t.Errorf("%d tries", tries)
	}
}

func TestMailServerDownThenUp(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	settings := k.server.Settings()
	gone := testkit.NewMailServer(t, model.MailSecurityStartTLS) // only for a port that nobody else has
	settings.Port = gone.Port
	gone.Answer = func(string, string) string { return testkit.HangUp }
	if _, err := k.mail.SaveConnection(t.Context(), k.company, model.SaveMailServer{MailServer: settings, Password: password}); err != nil {
		t.Fatal(err)
	}
	id := k.save(to("to", "tom"))
	k.run()
	k.expect(id, model.SendWaiting, "tom waiting")
	k.connect()
	k.wait(time.Minute)
	k.run()
	k.expect(id, model.SendSent, "tom sent")
	k.expectCopies(map[string]int{"tom": 1})
}

// The mail server says the password back in its answer, as it was sent and in the open.
func TestWrongPasswordIsNowhere(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.server.Lock()
	k.server.Password = "another one"
	k.server.Unlock()
	const wrong = "s3cret-that-is-wrong"
	if _, err := k.mail.SaveConnection(t.Context(), k.company, model.SaveMailServer{MailServer: k.server.Settings(), Password: wrong}); err != nil {
		t.Fatal(err)
	}
	id := k.save(to("to", "tom"))
	k.run()
	k.expect(id, model.SendWaiting, "tom waiting")
	send := k.sent(id)
	if send.Reason != "The mail server refused the user name or password." || send.Recipients[0].Reason != send.Reason {
		t.Errorf("%+v", send)
	}
	result, err := k.mail.Test(t.Context(), k.company, "tom@northside.example")
	if err != nil || result.OK || result.Message != "Signing in: The mail server refused the user name or password." {
		t.Errorf("the test email: %+v, %v", result, err)
	}

	// Let in, and only then does it start to repeat what it was given.
	k.server.Lock()
	given := k.server.SignIns[0]
	k.server.Password = wrong
	k.server.Answer = func(command, _ string) string {
		if command == "RCPT" {
			return "550 no, " + given[1:] + " and " + wrong
		}
		return ""
	}
	k.server.Unlock()
	k.wait(time.Minute)
	k.run()
	k.expect(id, model.SendFailed, "tom failed")

	saved, err := k.mail.Connection(t.Context(), k.company)
	if err != nil || saved.Password != model.PasswordSaved {
		t.Fatalf("%+v, %v", saved, err)
	}
	everywhere := k.log.String() + fmt.Sprintf("%+v %+v %+v", saved, *saved.Server, k.sent(id)) + k.dump("jobs", "sends", "send_recipients", "connections")
	for _, secret := range []string{wrong, "AHN", "czNjcmV0", "YXVkaXRzQG5vcnRoc2lkZS5leGFtcGxl"} {
		if strings.Contains(everywhere, secret) {
			t.Errorf("%q can be read somewhere", secret)
		}
	}
	if !strings.Contains(k.log.String(), "code=535") || !strings.Contains(k.log.String(), "no, "+userName) {
		t.Error("the log does not say what the mail server answered")
	}
}

// dump is every value in these tables.
func (k *kit) dump(tables ...string) string {
	k.t.Helper()
	var all strings.Builder
	for _, table := range tables {
		rows, err := k.db.Read.QueryContext(k.t.Context(), "SELECT * FROM "+table)
		if err != nil {
			k.t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			k.t.Fatal(err)
		}
		values, into := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			into[i] = &values[i]
		}
		for rows.Next() {
			if err := rows.Scan(into...); err != nil {
				k.t.Fatal(err)
			}
			for _, value := range values {
				fmt.Fprintf(&all, "%s\n", value)
			}
		}
		rows.Close()
	}
	return all.String()
}

func TestTheLogHoldsNoEmail(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.server.Lock()
	k.server.Answer = func(command, _ string) string {
		if command == "." {
			return "554 I do not like Here it is. or Fire safety report or 4. Exit signs lit"
		}
		return ""
	}
	k.server.Unlock()
	id := k.save(to("to", "tom"))
	k.run()
	k.expect(id, model.SendFailed, "tom failed")
	for _, text := range []string{"Here it is", "Fire safety report", "Exit signs"} {
		if strings.Contains(k.log.String(), text) {
			t.Errorf("the log has %q", text)
		}
	}
	if !strings.Contains(k.log.String(), "I do not like") {
		t.Error("the log does not have the answer")
	}
}

// Nothing goes out, and no password, unless the way there is safe.
func TestNoSafeConnection(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		security model.MailSecurity
		change   func(*kit)
		want     string
	}{
		"no STARTTLS offered": {model.MailSecurityStartTLS, func(k *kit) { k.server.NoEncryption = true }, "The mail server offers no encryption, so nothing was sent."},
		"STARTTLS refused": {model.MailSecurityStartTLS, func(k *kit) {
			k.server.Answer = func(command, _ string) string {
				if command == "STARTTLS" {
					return "454 not now"
				}
				return ""
			}
		}, "No safe connection to the mail server could be made."},
		"an old TLS":                    {model.MailSecurityTLS, func(k *kit) { k.server.OldTLS = true }, "No safe connection to the mail server could be made."},
		"an old TLS after STARTTLS":     {model.MailSecurityStartTLS, func(k *kit) { k.server.OldTLS = true }, "No safe connection to the mail server could be made."},
		"a certificate nobody knows":    {model.MailSecurityTLS, func(k *kit) { k.server.Roots = testkit.NewMailServer(t, "tls").Roots }, "The certificate of the mail server is not valid for this address."},
		"the same after STARTTLS":       {model.MailSecurityStartTLS, func(k *kit) { k.server.Roots = testkit.NewMailServer(t, "tls").Roots }, "The certificate of the mail server is not valid for this address."},
		"a certificate of another name": {model.MailSecurityTLS, func(k *kit) { k.server.Host = "localhost" }, "The certificate of the mail server is not valid for this address."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t, test.security)
			k.server.Lock()
			test.change(k)
			k.server.Unlock()
			k.start()
			k.connect()
			id := k.save(to("to", "tom"))
			k.run()
			k.expect(id, model.SendWaiting, "tom waiting")
			if send := k.sent(id); send.Reason != test.want {
				t.Errorf("the reason is %q", send.Reason)
			}
			k.server.Lock()
			defer k.server.Unlock()
			if len(k.server.SignIns)+len(k.server.Mails) > 0 {
				t.Errorf("it went on all the same: %v", k.server.SignIns)
			}
			for _, said := range k.server.Said {
				if strings.HasPrefix(said, "MAIL") || strings.HasPrefix(said, "RCPT") {
					t.Errorf("it said %q", said)
				}
			}
		})
	}
}

// Whatever a name or a subject holds, the headers are the ones we wrote.
func TestNothingAddsAHeader(t *testing.T) {
	t.Parallel()
	const evil = "x\r\nBcc: thief@elsewhere.example\r\n\r\n<script>alert(1)</script>\u2028\x00"
	k := newKit(t, model.MailSecurityStartTLS)
	for _, change := range []string{`UPDATE sites SET name = ?`, `UPDATE checklists SET name = ?`, `UPDATE companies SET name = ?`, `UPDATE users SET first_name = ?`} {
		if _, err := k.db.Write.ExecContext(t.Context(), change, evil); err != nil {
			t.Fatal(err)
		}
	}
	k.audit = testkit.Finished(t, k.db)
	settings := k.server.Settings()
	settings.FromName, settings.ReplyTo = evil, "office@northside.example"
	if _, err := k.mail.SaveConnection(t.Context(), k.company, model.SaveMailServer{MailServer: settings, Password: password}); err != nil {
		t.Fatal(err)
	}
	send := func() {
		subject, message := evil+"[site] [checklist] [person]", evil+"[site]"
		if _, err := k.mail.Save(t.Context(), k.me(), k.audit, testkit.NewID(), model.SaveSend{Recipients: to("to", "tom"), Subject: subject, Message: message}); err != nil {
			t.Fatal(err)
		}
		k.run()
	}
	send()
	if _, err := k.db.Write.ExecContext(t.Context(), `DELETE FROM connections`); err != nil {
		t.Fatal(err)
	}
	send()
	if _, err := k.mail.Test(t.Context(), k.company, "tom@northside.example"); err != nil {
		t.Fatal(err)
	}

	var emails []string
	for _, mail := range k.server.Took() {
		emails = append(emails, mail.Data)
	}
	emails = append(emails, k.saved()...)
	if len(emails) != 3 {
		t.Fatalf("%d emails", len(emails))
	}
	usual := []string{"Content-Type", "Date", "From", "Message-Id", "Mime-Version", "Subject", "To"}
	for i, data := range emails {
		m := read(t, data)
		want := usual
		if i == 0 {
			want = slices.Sorted(slices.Values(append([]string{"Reply-To"}, usual...)))
		}
		if got := slices.Sorted(maps.Keys(m.Header)); !slices.Equal(got, want) {
			t.Errorf("email %d has the headers %v", i, got)
		}
		if strings.Contains(m.html, "<script") {
			t.Error("the HTML part holds a script")
		}
		if i < 2 && !strings.Contains(m.text, "<script>alert(1)</script>") {
			t.Error("the text part does not say what the person wrote")
		}
		if name := m.words(t, "From"); !strings.HasSuffix(name, ".example>") && !strings.HasSuffix(name, "@audit.invalid>") {
			t.Errorf("from %q", name)
		}
	}
	for _, address := range []string{"tom@northside.example\r\nBcc: thief@elsewhere.example", "tom@northside.example>\r\nRCPT TO:<thief@elsewhere.example"} {
		_, err := k.mail.Save(t.Context(), k.me(), k.audit, testkit.NewID(), model.SaveSend{Recipients: []model.Recipient{{Kind: "to", Email: address}}, Subject: "x"})
		if refusal := new(audits.Refusal); !errors.As(err, &refusal) || refusal.Fields["recipients"] == "" {
			t.Errorf("%q: %v", address, err)
		}
		if _, err := k.mail.Test(t.Context(), k.company, address); !errors.As(err, new(*audits.Refusal)) {
			t.Errorf("a test email to %q: %v", address, err)
		}
	}
}

// saved returns the emails that were kept as files.
func (k *kit) saved() []string {
	k.t.Helper()
	names, err := filepath.Glob(filepath.Join(k.dir, "*"))
	if err != nil {
		k.t.Fatal(err)
	}
	var list []string
	for _, name := range names {
		if about, err := os.Stat(name); err != nil || about.Mode().Perm() != 0o600 || filepath.Ext(name) != ".eml" {
			k.t.Errorf("%s: %v, %v", name, about.Mode(), err)
		}
		body, err := os.ReadFile(name)
		if err != nil {
			k.t.Fatal(err)
		}
		list = append(list, string(body))
	}
	return list
}

func TestWithNoMailServerItIsAFile(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	id := k.save(to("to", "tom"))
	k.run()
	k.expect(id, model.SendSaved, "tom saved")
	files := k.saved()
	if len(files) != 1 || read(t, files[0]).Get("To") != "<tom@northside.example>" {
		t.Fatalf("%d files", len(files))
	}
	k.connect()
	k.wait(48 * time.Hour)
	k.run()
	k.expect(id, model.SendSaved, "tom saved")
	if took := k.server.Took(); len(took) != 0 {
		t.Error("a mail server that was saved later got the old email")
	}
}

// Emails that wait when the mail server is removed become files at their next try. Who has it already keeps it.
func TestTheMailServerIsRemovedWhileAnEmailWaits(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		combined bool
		files    int
	}{"combined": {true, 1}, "separate": {false, 2}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t, model.MailSecurityStartTLS)
			k.connect()
			k.deliver(func(d *model.Delivery) { d.Combined = test.combined })
			k.server.Lock()
			k.server.Answer = func(command, argument string) string {
				if command == "RCPT" && argument != "tom@northside.example" {
					return "451 4.7.1 later"
				}
				return ""
			}
			k.server.Unlock()
			id := k.save(to("to", "tom", "priya", "joel"))
			k.run()
			k.expect(id, model.SendWaiting, "tom sent", "priya waiting", "joel waiting")
			if _, err := k.mail.RemoveConnection(t.Context(), k.company); err != nil {
				t.Fatal(err)
			}
			k.run()
			k.expect(id, model.SendWaiting, "tom sent", "priya waiting", "joel waiting") // not before its time
			later := k.save(to("to", "tom"))
			k.wait(time.Minute)
			k.run()
			k.expect(id, model.SendSaved, "tom sent", "priya saved", "joel saved")
			k.expect(later, model.SendSaved, "tom saved")
			if files := k.saved(); len(files) != test.files+1 {
				t.Errorf("%d files, want %d", len(files), test.files+1)
			}
			// A mail server that is added again does not send what is a file by then.
			k.server.Lock()
			k.server.Answer = nil
			k.server.Unlock()
			k.connect()
			k.wait(48 * time.Hour)
			k.run()
			k.expect(id, model.SendSaved, "tom sent", "priya saved", "joel saved")
			k.expectCopies(map[string]int{"tom": 1})
		})
	}
}

// Nobody can tell whether the mail server took it, and that stays said once the email is a file.
func TestTheMailServerIsRemovedAfterAnEmailThatMayHaveArrived(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.server.Lock()
	k.server.Answer = func(command, _ string) string {
		if command == "." {
			return testkit.HangUp
		}
		return ""
	}
	k.server.Unlock()
	id := k.save(to("to", "tom"))
	k.run()
	if _, err := k.mail.RemoveConnection(t.Context(), k.company); err != nil {
		t.Fatal(err)
	}
	k.wait(time.Minute)
	k.run()
	k.expect(id, model.SendSaved, "tom saved")
	if reason := k.sent(id).Recipients[0].Reason; reason != "The connection broke before the mail server answered. It may have arrived all the same." {
		t.Errorf("the reason is %q", reason)
	}
}

func TestTheServerFillsInWhatIsLeft(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	// The report is frozen: new names do not change it.
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE sites SET name = 'New name'`); err != nil {
		t.Fatal(err)
	}
	send, err := k.mail.Save(t.Context(), k.me(), k.audit, testkit.NewID(), model.SaveSend{
		Recipients: to("to", "tom"), Subject: "[checklist], [site], [date]: [score]", Message: "[person]",
	})
	if err != nil || send.Subject != "Fire safety, Harbour Street, 12 January 2027: 80%" || send.Message != "Amara Osei" {
		t.Errorf("%+v, %v", send, err)
	}
}

func TestTheSameSendTwiceIsOneEmail(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	id := testkit.NewID()
	in := model.SaveSend{Recipients: to("to", "tom"), Subject: "One", Message: "One"}
	var all sync.WaitGroup
	for range 5 {
		all.Go(func() {
			if _, err := k.mail.Save(t.Context(), k.me(), k.audit, id, in); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	k.run()
	in.Subject, in.Recipients = "Two", to("to", "priya")
	if send, err := k.mail.Save(t.Context(), k.me(), k.audit, id, in); err != nil || send.Subject != "One" || send.Status != model.SendSent {
		t.Errorf("%+v, %v", send, err)
	}
	k.run()
	k.expectCopies(map[string]int{"tom": 1})

	// The id belongs to the report of one audit.
	k.audit = testkit.Finished(t, k.db)
	if _, err := k.mail.Save(t.Context(), k.me(), k.audit, id, in); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("the id with another audit: %v", err)
	}
	if _, err := k.mail.Save(t.Context(), k.me(), k.audit, "not-an-id", in); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("no id: %v", err)
	}
	in.Recipients[0].Kind = "from"
	if _, err := k.mail.Save(t.Context(), k.me(), k.audit, testkit.NewID(), in); !errors.As(err, new(*audits.Refusal)) {
		t.Errorf("a kind that does not exist: %v", err)
	}
}

func TestThePDF(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	link := origin + "/audits/" + k.audit + "/report"

	// The app is stopped while the PDF is being made. That is not a try, however often it happens.
	id := k.save(to("to", "tom"))
	for range 10 {
		ctx, stop := context.WithCancel(t.Context())
		k.pdfs.stop = stop
		k.queue.RunDue(ctx)
		k.wait(time.Hour)
	}
	k.expect(id, model.SendWaiting, "tom waiting")
	k.pdfs.stop = nil
	k.run()
	k.expect(id, model.SendSent, "tom sent")
	var attempts int
	if err := k.db.Read.QueryRowContext(t.Context(), `SELECT attempts FROM sends WHERE id = ?`, id).Scan(&attempts); err != nil || attempts != 1 {
		t.Errorf("%d tries, %v", attempts, err)
	}
	if m := read(t, k.server.Took()[0].Data); strings.Contains(m.text+m.html, link) {
		t.Error("there is a link beside the PDF")
	}

	for _, err := range []error{pdf.ErrFailed, pdf.ErrNoChrome} {
		k.pdfs.err = err
		id = k.save(to("to", "tom"))
		k.run()
		k.expect(id, model.SendFailed, "tom failed")
		if reason := k.sent(id).Recipients[0].Reason; reason != "The PDF of this report could not be made, so nothing was sent." {
			t.Errorf("the reason is %q", reason)
		}
	}
	k.pdfs.err = nil

	for size, attached := range map[int64]bool{20_000_000: true, 20_000_001: false} {
		if err := os.Truncate(k.pdfs.path, size); err != nil {
			t.Fatal(err)
		}
		id = k.save(to("to", "tom"))
		k.run()
		k.expect(id, model.SendSent, "tom sent")
		took := k.server.Took()
		m := read(t, took[len(took)-1].Data)
		if got := int64(len(m.pdf)) == size; got != attached || strings.Contains(m.text, link) == attached || strings.Contains(m.html, link) == attached {
			t.Errorf("a PDF of %d bytes: attached %v, text %q", size, got, m.text)
		}
	}

	k.deliver(func(d *model.Delivery) { d.AttachPDF = false })
	k.pdfs.err = pdf.ErrFailed // nobody asks for it
	id = k.save(to("to", "tom"))
	k.run()
	k.expect(id, model.SendSent, "tom sent")
	took := k.server.Took()
	if m := read(t, took[len(took)-1].Data); m.pdf != "" || !strings.Contains(m.text, link) {
		t.Errorf("without the PDF: %q", m.text)
	}
}

// Nobody gets an email while a photo is missing from its PDF, with a mail server or without one.
func TestAPhotoIsMissingFromThePDF(t *testing.T) {
	t.Parallel()
	const reason = "A photo could not be read from the photo storage, so nothing was sent"
	for name, change := range map[string]func(*kit){
		"one email":      func(k *kit) { k.connect() },
		"one to each":    func(k *kit) { k.connect(); k.deliver(func(d *model.Delivery) { d.Combined = false }) },
		"no mail server": func(*kit) {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t, model.MailSecurityStartTLS)
			change(k)
			k.pdfs.err = pdf.ErrGaps
			id := k.save(append(to("to", "tom"), to("bcc", "priya")...))
			nobody := func() {
				t.Helper()
				var handed int
				if err := k.db.Read.QueryRowContext(t.Context(), `SELECT count(handed_at) FROM send_recipients`).Scan(&handed); err != nil || handed != 0 {
					t.Errorf("%d were handed over, %v", handed, err)
				}
				if files, _ := os.ReadDir(k.dir); len(files) != 0 || len(k.server.Took()) != 0 {
					t.Errorf("%d files, %d emails", len(files), len(k.server.Took()))
				}
			}
			for _, wait := range []time.Duration{time.Minute, 10 * time.Minute, time.Hour, 5 * time.Hour, 18 * time.Hour} {
				k.run()
				k.expect(id, model.SendWaiting, "tom waiting", "priya waiting")
				if send := k.sent(id); send.Reason != reason+" yet." || send.NextAt == nil || *send.NextAt != db.Time(k.clock().Add(wait)) {
					t.Errorf("%q, next at %v", send.Reason, send.NextAt)
				}
				nobody()
				k.wait(wait)
			}
			k.run()
			k.expect(id, model.SendFailed, "tom failed", "priya failed")
			if send := k.sent(id); send.Reason != reason+"." || send.Recipients[1].Reason != reason+"." || send.NextAt != nil {
				t.Errorf("%+v", send)
			}
			k.pdfs.err = nil // too late for this one
			k.wait(48 * time.Hour)
			k.run()
			nobody()
		})
	}
}

func TestTooLargeForTheMailServer(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*testkit.MailServer){
		"it says so first": func(m *testkit.MailServer) { m.Extensions = []string{"SIZE 1000"} },
		"it says so after": func(m *testkit.MailServer) {
			m.Answer = func(command, _ string) string {
				if command == "." {
					return "552 5.3.4 too big"
				}
				return ""
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k := newKit(t, model.MailSecurityStartTLS)
			k.server.Lock()
			change(k.server)
			k.server.Unlock()
			k.connect()
			id := k.save(to("to", "tom", "priya"))
			k.run()
			k.expect(id, model.SendFailed, "tom failed", "priya failed")
			if reason := k.sent(id).Reason; reason != "The email is too large for the mail server." {
				t.Errorf("the reason is %q", reason)
			}
		})
	}
}

// The app is stopped while the mail server thinks about the second address. It says goodbye to that one, and goes
// on after the next start without the first.
func TestStoppedBetweenTwoAddresses(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.deliver(func(d *model.Delivery) { d.Combined = false })
	ctx, stop := context.WithCancel(t.Context())
	k.server.Lock()
	k.server.Answer = func(command, argument string) string {
		if command == "RCPT" && strings.HasPrefix(argument, "priya") {
			stop()
		}
		return ""
	}
	k.server.Unlock()
	id := k.save(to("to", "tom", "priya", "joel"))
	if err := k.queue.RunDue(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	k.expect(id, model.SendWaiting, "tom sent", "priya sent", "joel waiting")
	k.start()
	k.run()
	k.expect(id, model.SendSent, "tom sent", "priya sent", "joel sent")
	k.expectCopies(map[string]int{"tom": 1, "priya": 1, "joel": 1})
}

func TestAnotherSecret(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	k.secret = "another secret for tests"
	k.start()
	saved, err := k.mail.Connection(t.Context(), k.company)
	if err != nil || saved.Password != model.PasswordLost || saved.Server == nil {
		t.Errorf("%+v, %v", saved, err)
	}
	id := k.save(to("to", "tom"))
	k.run()
	k.expect(id, model.SendWaiting, "tom waiting")
	if reason := k.sent(id).Reason; !strings.Contains(reason, "Enter the password again") {
		t.Errorf("the reason is %q", reason)
	}
	if result, err := k.mail.Test(t.Context(), k.company, "tom@northside.example"); err != nil || result.OK || !strings.Contains(result.Message, "Enter the password again") {
		t.Errorf("%+v, %v", result, err)
	}
	if _, err := k.mail.SaveConnection(t.Context(), k.company, model.SaveMailServer{MailServer: k.server.Settings()}); !errors.As(err, new(*audits.Refusal)) {
		t.Errorf("saved without a password: %v", err)
	}
	if len(k.server.SignIns) > 0 {
		t.Error("it signed in without the password")
	}
	k.connect()
	k.wait(time.Minute)
	k.run()
	k.expect(id, model.SendSent, "tom sent")
}

func TestWhereThePasswordMayGo(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	k.connect()
	field := func(change func(*model.SaveMailServer)) map[string]string {
		in := model.SaveMailServer{MailServer: k.server.Settings()}
		change(&in)
		_, err := k.mail.SaveConnection(t.Context(), k.company, in)
		if refusal := new(audits.Refusal); errors.As(err, &refusal) {
			return refusal.Fields
		}
		if err != nil {
			t.Fatal(err)
		}
		return nil
	}
	for name, test := range map[string]struct {
		change func(*model.SaveMailServer)
		field  string
	}{
		"another server":            {func(in *model.SaveMailServer) { in.Server = "mail.elsewhere.example" }, "password"},
		"another port":              {func(in *model.SaveMailServer) { in.Port++ }, "password"},
		"another user name":         {func(in *model.SaveMailServer) { in.UserName = "someone@elsewhere.example" }, "password"},
		"no server":                 {func(in *model.SaveMailServer) { in.Server = " " }, "server"},
		"a web address":             {func(in *model.SaveMailServer) { in.Server = "https://mail.example/" }, "server"},
		"a line break":              {func(in *model.SaveMailServer) { in.Server = "mail.example\r\nx" }, "server"},
		"no port":                   {func(in *model.SaveMailServer) { in.Port = 0 }, "port"},
		"a port that is too high":   {func(in *model.SaveMailServer) { in.Port = 65536 }, "port"},
		"no choice of encryption":   {func(in *model.SaveMailServer) { in.Security = "" }, "security"},
		"in the open to another":    {func(in *model.SaveMailServer) { in.Server, in.Security, in.Password = "mail.example", "none", "x" }, "security"},
		"no from address":           {func(in *model.SaveMailServer) { in.FromAddress = "" }, "fromAddress"},
		"two from addresses":        {func(in *model.SaveMailServer) { in.FromAddress = "a@x.example, b@x.example" }, "fromAddress"},
		"a reply address of blanks": {func(in *model.SaveMailServer) { in.ReplyTo = "nobody" }, "replyTo"},
		"a password and no name":    {func(in *model.SaveMailServer) { in.UserName, in.Password = "", "x" }, "userName"},
	} {
		if got := field(test.change); got[test.field] == "" {
			t.Errorf("%s: %v", name, got)
		}
	}
	// What cannot send it elsewhere needs no password.
	if got := field(func(in *model.SaveMailServer) { in.FromName, in.ReplyTo = "Audits", "office@northside.example" }); got != nil {
		t.Errorf("another from name: %v", got)
	}
	if got := field(func(in *model.SaveMailServer) { in.UserName = "" }); got != nil {
		t.Errorf("no user name: %v", got)
	}
	if saved, err := k.mail.Connection(t.Context(), k.company); err != nil || saved.Password != model.PasswordNone {
		t.Errorf("%+v, %v", saved, err)
	}
	if got := field(func(*model.SaveMailServer) {}); got["password"] == "" {
		t.Error("the password came back")
	}

	// What is encrypted for one company is nothing in the row of another.
	k.connect()
	testkit.Elsewhere(t, k.db)
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE connections SET secret = (SELECT secret FROM connections WHERE company_id <> 'other') WHERE company_id = 'other'`); err != nil {
		t.Fatal(err)
	}
	if saved, err := k.mail.Connection(t.Context(), "other"); err != nil || saved.Password != model.PasswordLost {
		t.Errorf("%+v, %v", saved, err)
	}
}

func TestATestEmail(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	test := func() model.TestMailResult {
		t.Helper()
		result, err := k.mail.Test(t.Context(), k.company, "tom@northside.example")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := test(); !got.OK || !strings.HasPrefix(got.Message, "Saved as a file") || len(k.saved()) != 1 {
		t.Errorf("with no mail server: %+v", got)
	}
	k.connect()
	if got := test(); !got.OK || len(k.server.Took()) != 1 || got.Message != "The mail server took the test email for tom@northside.example." {
		t.Errorf("%+v", got)
	}
	for step, answers := range map[string][2]string{
		"From address: The mail server refused the from address.":                  {"MAIL", "550 no"},
		"Address: The mail server refused this address.":                           {"RCPT", "550 no"},
		"Handing over the email: The mail server refused the email.":               {".", "554 no"},
		"Connecting: The mail server does not answer as one.":                      {"EHLO", testkit.HangUp},
		"Handing over the email: The mail server cannot take the email right now.": {"DATA", "451 no"},
	} {
		k.server.Lock()
		k.server.Answer = func(command, _ string) string {
			if command == answers[0] {
				return answers[1]
			}
			return ""
		}
		k.server.Unlock()
		if got := test(); got.OK || got.Message != step {
			t.Errorf("%+v, want %s", got, step)
		}
	}
}

func TestNotFinishedOrOfAnotherCompany(t *testing.T) {
	t.Parallel()
	k := newKit(t, model.MailSecurityStartTLS)
	other := testkit.Elsewhere(t, k.db)
	in := model.SaveSend{Recipients: to("to", "tom"), Subject: "x"}
	if _, err := k.mail.Save(t.Context(), k.me(), other.Audit, testkit.NewID(), in); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("an audit of another company: %v", err)
	}
	if _, err := k.mail.List(t.Context(), k.me(), other.Audit); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("its sends: %v", err)
	}
	if _, err := k.mail.Save(t.Context(), testkit.Who(t, k.db, other.Person), other.Audit, testkit.NewID(), in); !errors.Is(err, reports.ErrNotFinished) {
		t.Errorf("an audit in progress: %v", err)
	}
	if _, err := k.mail.SaveDelivery(t.Context(), k.me(), "other-list", model.Delivery{Subject: "x"}); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("the settings of another company: %v", err)
	}
}
