package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"audit/internal/model"
	"audit/internal/testkit"
)

func TestSendAReport(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	path := "/api/audits/" + mine.id + "/sends/"
	in := model.SaveSend{Recipients: []model.Recipient{{Kind: model.RecipientTo, Email: "tom@northside.example"}}, Subject: "The report", Message: "Hello"}
	refused(t, a.send(cookie, "PUT", path+testkit.NewID(), in, nil), http.StatusConflict, "audit_in_progress")

	id := testkit.Finished(t, a.db)
	path = "/api/audits/" + id + "/sends/"
	var send, again model.Send
	var list model.SendList
	first := testkit.NewID()
	a.send(cookie, "PUT", path+first, in, &send)
	in.Subject = "Another"
	a.send(cookie, "PUT", path+first, in, &again)
	a.send(cookie, "GET", "/api/audits/"+id+"/sends", nil, &list)
	if send.Status != model.SendWaiting || again.Subject != "The report" || len(list.Sends) != 1 || list.Sends[0].ID != first {
		t.Errorf("%+v, %+v, %+v", send, again, list)
	}
	in.Subject, in.Recipients = " ", append(in.Recipients, model.Recipient{Kind: model.RecipientCc, Email: "tom@northside"})
	e := refused(t, a.send(cookie, "PUT", path+testkit.NewID(), in, nil), http.StatusUnprocessableEntity, "invalid_fields")
	if len(e.Fields) != 2 {
		t.Errorf("fields %v", e.Fields)
	}
}

func TestDelivery(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	var before, after model.Bootstrap
	a.send(cookie, "GET", "/api/bootstrap", nil, &before)
	if len(before.Deliveries) != len(before.Checklists) || len(before.SiteRecipients) == 0 {
		t.Fatalf("%d deliveries, %d usual recipients", len(before.Deliveries), len(before.SiteRecipients))
	}
	// It is also said when the PDF is too large to be attached, or is left out.
	if message := before.Deliveries[0].Message; message != "Hello,\nHere is the [checklist] report for [site]. The score is [score].\n[person]" {
		t.Errorf("the usual message is %q", message)
	}
	change := before.Deliveries[0]
	change.To, change.Subject, change.Combined = []string{"tom@northside.example"}, "[site]: [score]", false
	path := "/api/checklists/" + change.ChecklistID + "/delivery"
	var saved model.Delivery
	a.send(cookie, "PUT", path, change, &saved)
	a.send(cookie, "PUT", path, change, &saved)
	a.send(cookie, "GET", "/api/bootstrap", nil, &after)
	if got := after.Deliveries[0]; !slices.Equal(got.To, change.To) || got.Subject != change.Subject || got.Combined || !slices.Equal(saved.To, change.To) {
		t.Errorf("%+v", got)
	}
	change.Subject, change.Cc = "", []string{"nobody"}
	if e := refused(t, a.send(cookie, "PUT", path, change, nil), http.StatusUnprocessableEntity, "invalid_fields"); len(e.Fields) != 2 {
		t.Errorf("fields %v", e.Fields)
	}
}

func TestRemoveTheMailServer(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	testkit.Elsewhere(t, a.db)
	smtp := testkit.NewMailServer(t, model.MailSecurityNone)
	in := model.SaveMailServer{MailServer: smtp.Settings(), Password: "a test password"}
	in.UserName = "audits@northside.example"
	var saved model.MailConnection
	a.send(cookie, "PUT", "/api/connections/mail", in, &saved)
	if saved.Server == nil || saved.Password != model.PasswordSaved {
		t.Fatalf("saved %+v", saved)
	}
	for range 2 {
		var removed, after model.MailConnection
		if status := a.send(cookie, "DELETE", "/api/connections/mail", nil, &removed).StatusCode; status != http.StatusOK {
			t.Errorf("status %d", status)
		}
		a.send(cookie, "GET", "/api/connections/mail", nil, &after)
		for _, c := range []model.MailConnection{removed, after} {
			if c.Server != nil || c.Password != model.PasswordNone {
				t.Errorf("%+v", c)
			}
		}
	}
	// The row is gone, with the encrypted password, and that of the other company is not.
	var left string
	if err := a.db.Read.QueryRowContext(t.Context(), `SELECT group_concat(company_id) FROM connections`).Scan(&left); err != nil || left != "other" {
		t.Errorf("left: %q, %v", left, err)
	}
}

func TestThePasswordIsNeverShown(t *testing.T) {
	t.Parallel()
	const password = "not-for-anyone-to-see"
	a := newApp(t)
	cookie := a.cookie()
	testkit.Elsewhere(t, a.db)
	if text := body(t, a.send(cookie, "GET", "/api/connections/mail", nil, nil)); strings.Contains(text, "lsewhere") || !strings.Contains(text, `"server":null`) {
		t.Errorf("before anything is saved: %s", text)
	}
	smtp := testkit.NewMailServer(t, model.MailSecurityNone)
	in := model.SaveMailServer{MailServer: smtp.Settings(), Password: password}
	in.UserName = "audits@northside.example"
	var all string
	for _, answer := range []*http.Response{
		a.send(cookie, "PUT", "/api/connections/mail", in, nil),
		a.send(cookie, "GET", "/api/connections/mail", nil, nil),
		a.send(cookie, "POST", "/api/connections/mail/test", model.TestMail{Email: "tom@northside.example"}, nil),
		a.send(cookie, "GET", "/api/bootstrap", nil, nil),
	} {
		if answer.StatusCode != http.StatusOK {
			t.Errorf("status %d", answer.StatusCode)
		}
		all += body(t, answer)
	}
	in.Port++
	in.Password = ""
	refusal := a.send(cookie, "PUT", "/api/connections/mail", in, nil)
	if refusal.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("another port without the password: %d", refusal.StatusCode)
	}
	in.Password = password
	in.FromAddress = "nobody"
	all += body(t, refusal) + body(t, a.send(cookie, "PUT", "/api/connections/mail", in, nil))
	// A body that cannot be read is not said back either.
	all += body(t, a.do(call{method: "PUT", path: "/api/connections/mail", cookie: cookie, body: `{"password":"` + password + `","port":"` + password + `"}`}))
	if strings.Contains(all+a.log.String(), password) {
		t.Error("the password can be read")
	}
}
