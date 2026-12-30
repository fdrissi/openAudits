package mail_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	reports "audit/internal/mail"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/testkit"
)

const (
	origin   = "http://127.0.0.1:8080"
	password = "p&ss <word> \"42\""
	userName = "audits@northside.example"
)

// pdfs stands in for the making of PDFs.
type pdfs struct {
	path string
	err  error
	stop func() // called while it is being made
}

func (p *pdfs) Whole(ctx context.Context, _, _ string) (*os.File, string, error) {
	if p.stop != nil {
		p.stop()
		return nil, "", ctx.Err()
	}
	if p.err != nil {
		return nil, "", p.err
	}
	file, err := os.Open(p.path)
	return file, "Fire safety, Harbour Street, 2027-01-12.pdf", err
}

type kit struct {
	t       *testing.T
	db      *db.DB
	company string
	owner   string
	audit   string
	server  *testkit.MailServer
	pdfs    *pdfs
	dir     string
	log     bytes.Buffer
	secret  string

	mu      sync.Mutex
	now     time.Time
	queue   *jobs.Queue
	audits  *audits.Service
	actions *actions.Service
	planned *schedule.Service
	told    *messages.Service
	mail    *reports.Service
}

func newKit(t *testing.T, security model.MailSecurity) *kit {
	t.Helper()
	k := &kit{t: t, db: testkit.Sample(t), now: testkit.Start, dir: filepath.Join(t.TempDir(), "mail"), secret: "a secret for tests"}
	k.server = testkit.NewMailServer(t, security)
	k.server.Lock()
	k.server.UserName, k.server.Password = userName, password
	k.server.Unlock()
	k.pdfs = &pdfs{path: filepath.Join(t.TempDir(), "report.pdf")}
	if err := os.WriteFile(k.pdfs.path, []byte("%PDF-1.7 a report"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.db.Read.QueryRowContext(t.Context(), `SELECT company_id, id FROM users WHERE is_owner`).Scan(&k.company, &k.owner); err != nil {
		t.Fatal(err)
	}
	k.audit = testkit.Finished(t, k.db, "Fire log up to date", "Exit signs lit")
	k.start()
	return k
}

// start is what happens when the app starts.
func (k *kit) start() {
	k.t.Helper()
	log := slog.New(slog.NewTextHandler(&k.log, nil))
	k.queue, k.audits = jobs.New(k.db, log, k.clock), audits.New(k.db, log, k.clock)
	k.actions = actions.New(k.db, k.secret, k.clock)
	k.audits.OnFinish(k.actions.Give)
	k.planned = schedule.New(k.db, k.clock)
	k.told = messages.New(k.db, k.clock)
	k.audits.OnBegin(k.planned.Start)
	k.audits.OnFinish(k.planned.Finish)
	k.queue.Handle(schedule.WatchJob, k.planned.Watch)
	k.queue.Handle(actions.WeeklyJob, k.actions.Weekly)
	var err error
	k.mail, err = reports.New(reports.Options{
		DB: k.db, Audits: k.audits, Actions: k.actions, Planned: k.planned, Messages: k.told, PDFs: k.pdfs, Queue: k.queue, Log: log, Now: k.clock,
		Secret: k.secret, Origin: origin, Dir: k.dir, Roots: k.server.Roots,
	})
	if err != nil {
		k.t.Fatal(err)
	}
}

// me is the owner, as they ask for something.
func (k *kit) me() access.Person { return testkit.Who(k.t, k.db, k.owner) }

func (k *kit) clock() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.now
}

func (k *kit) wait(d time.Duration) {
	k.mu.Lock()
	k.now = k.now.Add(d)
	k.mu.Unlock()
}

// connect saves the settings of the mail server.
func (k *kit) connect() {
	k.t.Helper()
	if _, err := k.mail.SaveConnection(k.t.Context(), k.company, model.SaveMailServer{MailServer: k.server.Settings(), Password: k.server.Password}); err != nil {
		k.t.Fatal(err)
	}
}

// deliver changes how the fire safety reports are mailed.
func (k *kit) deliver(change func(*model.Delivery)) {
	k.t.Helper()
	d := model.Delivery{SiteRecipients: true, Subject: "[checklist]", AttachPDF: true, Highlights: true, Combined: true}
	change(&d)
	var checklist string
	if err := k.db.Read.QueryRowContext(k.t.Context(), `SELECT id FROM checklists WHERE name = 'Fire safety'`).Scan(&checklist); err != nil {
		k.t.Fatal(err)
	}
	if _, err := k.mail.SaveDelivery(k.t.Context(), k.me(), checklist, d); err != nil {
		k.t.Fatal(err)
	}
}

func to(kind model.RecipientKind, names ...string) []model.Recipient {
	var list []model.Recipient
	for _, name := range names {
		list = append(list, model.Recipient{Kind: kind, Email: name + "@northside.example"})
	}
	return list
}

// save asks for a report to be sent and does not send it yet.
func (k *kit) save(recipients []model.Recipient) string {
	k.t.Helper()
	id := testkit.NewID()
	if _, err := k.mail.Save(k.t.Context(), k.me(), k.audit, id, model.SaveSend{Recipients: recipients, Subject: "Fire safety report", Message: "Hello,\nHere it is."}); err != nil {
		k.t.Fatal(err)
	}
	return id
}

// run does everything that is due.
func (k *kit) run() {
	k.t.Helper()
	if err := k.queue.RunDue(k.t.Context()); err != nil {
		k.t.Fatal(err)
	}
}

func (k *kit) sent(id string) model.Send {
	k.t.Helper()
	list, err := k.mail.List(k.t.Context(), k.me(), k.audit)
	if err != nil {
		k.t.Fatal(err)
	}
	for _, send := range list.Sends {
		if send.ID == id {
			return send
		}
	}
	k.t.Fatal("the send is not in the list")
	return model.Send{}
}

// states is what became of each address, such as "tom sent".
func states(send model.Send) []string {
	var list []string
	for _, r := range send.Recipients {
		name, _, _ := strings.Cut(r.Email, "@")
		list = append(list, name+" "+string(r.Status))
	}
	return list
}

// copies counts the emails that each address got.
func (k *kit) copies() map[string]int {
	count := map[string]int{}
	for _, m := range k.server.Took() {
		for _, address := range m.To {
			name, _, _ := strings.Cut(address, "@")
			count[name]++
		}
	}
	return count
}

func (k *kit) expect(id string, status model.SendStatus, want ...string) {
	k.t.Helper()
	send := k.sent(id)
	if got := states(send); send.Status != status || !slices.Equal(got, want) {
		k.t.Errorf("%s %v, want %s %v (%s)", send.Status, got, status, want, send.Reason)
	}
}

func (k *kit) expectCopies(want map[string]int) {
	k.t.Helper()
	if got := k.copies(); fmt.Sprint(got) != fmt.Sprint(want) {
		k.t.Errorf("copies: %v, want %v", got, want)
	}
}

// message is an email the way the person who gets it reads it.
type message struct {
	mail.Header
	text, html, pdf, pdfName string
}

func read(t *testing.T, data string) message {
	t.Helper()
	parsed, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	m := message{Header: parsed.Header}
	m.part(t, parsed.Header.Get("Content-Type"), parsed.Header.Get("Content-Transfer-Encoding"), "", parsed.Body)
	return m
}

func (m *message) part(t *testing.T, contentType, encoding, disposition string, body io.Reader) {
	t.Helper()
	kind, about, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(kind, "multipart/") {
		parts := multipart.NewReader(body, about["boundary"])
		for {
			part, err := parts.NextRawPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			m.part(t, part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part.Header.Get("Content-Disposition"), part)
		}
	}
	switch encoding {
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	}
	content, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	switch kind {
	case "text/plain":
		m.text = strings.ReplaceAll(string(content), "\r\n", "\n")
	case "text/html":
		m.html = strings.ReplaceAll(string(content), "\r\n", "\n")
	case "application/pdf":
		m.pdf = string(content)
		_, name, err := mime.ParseMediaType(disposition)
		if err != nil {
			t.Fatal(err)
		}
		m.pdfName = name["filename"]
	default:
		t.Errorf("a part of kind %s", kind)
	}
}

// words is a header with its encoding undone.
func (m message) words(t *testing.T, name string) string {
	t.Helper()
	text, err := new(mime.WordDecoder).DecodeHeader(m.Get(name))
	if err != nil {
		t.Fatal(err)
	}
	return text
}
