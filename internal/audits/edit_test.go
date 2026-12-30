package audits_test

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

func (k *approving) editing(id string) model.AuditEditing {
	k.t.Helper()
	got, err := k.audits.Editing(k.t.Context(), k.me(), id)
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

func TestEditDetails(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	id := k.by(k.joel, k.joel)
	k.finish(k.joel, id, round(0, map[string]int{"plain": 1}, nil))
	was := k.report(id)
	now := k.editing(id)
	if now.Rev != 0 || now.Auditor.Name != "Joel Marsh" || now.InCharge != nil || now.Date != "2027-01-11" || now.LastDate != "2027-01-11" || now.Decides || len(now.Auditors) == 0 || len(now.People) != 4 {
		t.Fatalf("%+v", now)
	}
	in := model.EditAudit{AuditorID: k.priya, InChargeID: k.tom, Date: "2027-01-08"}
	k.now = k.now.Add(time.Minute)
	for range 2 { // the second one is the first one sent again
		got, err := k.audits.Edit(t.Context(), k.me(), id, in)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rev != 3 || got.Auditor.ID != k.priya || got.InCharge == nil || got.InCharge.ID != k.tom || got.Date != "2027-01-08" {
			t.Errorf("%+v", got)
		}
	}
	report := k.report(id)
	by := model.AuditChange{ByName: "Amara Osei", At: db.Time(k.now)}
	want := map[model.ChangeKind][2]string{model.ChangeKindAuditor: {"Joel Marsh", "Priya Nair"}, model.ChangeKindInCharge: {"", "Tom Lindqvist"}, model.ChangeKindDate: {"2027-01-11", "2027-01-08"}}
	if len(report.Changes) != len(want) {
		t.Errorf("the changes are %+v", report.Changes)
	}
	for _, c := range report.Changes {
		if w := want[c.Kind]; c.Before != w[0] || c.After != w[1] || c.ByName != by.ByName || c.At != by.At {
			t.Errorf("%+v, want %v", c, w)
		}
	}
	if report.Auditor.Name != "Priya Nair" || report.InCharge == nil || report.InCharge.Name != "Tom Lindqvist" || report.Date != "2027-01-08" {
		t.Errorf("the report has %+v, %+v, %s", report.Auditor, report.InCharge, report.Date)
	}
	report.Auditor, report.InCharge, report.Date, report.Changes = was.Auditor, nil, was.Date, nil
	if !reflect.DeepEqual(report, was) {
		t.Errorf("more than that changed: %+v\nwant %+v", report, was)
	}
	list, err := k.audits.List(t.Context(), k.me(), model.AuditFilter{AuditorID: k.priya, From: "2027-01-08", To: "2027-01-08"}, "")
	if err != nil || len(list.Audits) != 1 || list.Audits[0].AuditorName != "Priya Nair" {
		t.Errorf("the list has %+v, %v", list.Audits, err)
	}
	// Nobody in charge again.
	got, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{Rev: 3, AuditorID: k.priya, Date: "2027-01-08"})
	if err != nil || got.InCharge != nil || k.report(id).InCharge != nil || got.Rev != 4 {
		t.Errorf("%+v, %v", got, err)
	}
	var made int
	k.get(`SELECT count(*) FROM jobs WHERE key = ? AND done_at IS NULL`, &made, audits.ReportKey(id))
	if made != 1 {
		t.Errorf("%d PDFs are asked for", made)
	}
}

func TestEditIsRefused(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, "", false)
	id, open, sent := k.waiting(k.joel), k.by(k.joel, k.joel), k.waiting(k.joel)
	if _, err := k.decide(k.tom, sent, 1, back); err != nil {
		t.Fatal(err)
	}
	var elsewhere string
	k.get(`SELECT id FROM sites WHERE code <> 'HS' AND company_id = ? LIMIT 1`, &elsewhere, k.company)
	ok := model.EditAudit{AuditorID: k.joel, Date: "2027-01-10"}
	for name, c := range map[string]struct {
		in    model.EditAudit
		field string
	}{
		"tomorrow at the site":  {model.EditAudit{AuditorID: k.joel, Date: "2027-01-12"}, "date"},
		"no date":               {model.EditAudit{AuditorID: k.joel}, "date"},
		"not a day":             {model.EditAudit{AuditorID: k.joel, Date: "2027-02-30"}, "date"},
		"nobody as auditor":     {model.EditAudit{Date: "2027-01-10"}, "auditorId"},
		"of another company":    {model.EditAudit{AuditorID: k.other.Person, Date: "2027-01-10"}, "auditorId"},
		"in charge from theirs": {model.EditAudit{AuditorID: k.joel, InChargeID: k.other.Person, Date: "2027-01-10"}, "inChargeId"},
	} {
		_, err := k.audits.Edit(t.Context(), k.me(), id, c.in)
		if f := fields(t, err); len(f.Fields) != 1 || f.Fields[c.field] == "" {
			t.Errorf("%s: %+v", name, f.Fields)
		}
	}
	for _, id := range []string{open, sent} {
		if _, err := k.audits.Edit(t.Context(), k.me(), id, ok); !errors.Is(err, audits.ErrOnPhone) {
			t.Errorf("one that its auditor works on: %v", err)
		}
	}
	if _, err := k.audits.Edit(t.Context(), k.who(k.joel), id, ok); !errors.Is(err, access.ErrNotAllowed) {
		t.Errorf("an auditor: %v", err)
	}
	// A new auditor has to have access to the site, and so has whoever corrects.
	k.exec(`INSERT INTO user_places (user_id, site_id) VALUES (?, ?)`, k.priya, elsewhere)
	_, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{AuditorID: k.priya, Date: "2027-01-10"})
	if f := fields(t, err); f.Fields["auditorId"] == "" {
		t.Errorf("%+v", f.Fields)
	}
	if _, err := k.audits.Edit(t.Context(), k.who(k.priya), id, ok); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("an admin of another site: %v", err)
	}
	if _, err := k.audits.Archive(t.Context(), k.me(), model.ArchiveAudits{IDs: []string{id}, Archived: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.audits.Edit(t.Context(), k.me(), id, ok); !errors.Is(err, audits.ErrArchived) {
		t.Errorf("an archived one: %v", err)
	}
	var changes int
	k.get(`SELECT count(*) FROM audit_changes`, &changes)
	if changes != 0 {
		t.Errorf("%d changes are written down", changes)
	}
}

// Midnight is not at the same time at every site.
func TestDateIsAtTheSite(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Auckland' WHERE id = ?`, k.site)
	id := k.by(k.joel, k.joel)
	k.finish(k.joel, id, round(0, map[string]int{"plain": 1}, nil))
	if now := k.editing(id); now.LastDate != "2027-01-12" {
		t.Errorf("today there is %s", now.LastDate)
	}
	if _, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{AuditorID: k.joel, Date: "2027-01-12"}); err != nil {
		t.Error(err)
	}
}

func TestTwoEditAtTheSameTime(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	id := k.by(k.joel, k.joel)
	k.finish(k.joel, id, round(0, map[string]int{"plain": 1}, nil))
	both := []model.EditAudit{{AuditorID: k.priya, Date: "2027-01-11"}, {AuditorID: k.joel, Date: "2027-01-09"}}
	errs := make([]error, 2)
	var group sync.WaitGroup
	for i, in := range both {
		group.Go(func() { _, errs[i] = k.audits.Edit(t.Context(), k.who([]string{k.kit.by, k.tom}[i]), id, in) })
	}
	group.Wait()
	first, second := errs[0], errs[1]
	if first != nil {
		first, second = second, first
	}
	var edited *audits.EditedError
	if first != nil || !errors.As(second, &edited) {
		t.Fatalf("%v and %v, want one of them told about the other", errs[0], errs[1])
	}
	if edited.Now.Rev != 1 || len(edited.Now.Changes) != 1 || (edited.Now.Auditor.ID == k.joel) == (edited.Now.Date == "2027-01-11") {
		t.Errorf("they are told %+v", edited.Now)
	}
	if got := k.report(id); len(got.Changes) != 1 {
		t.Errorf("%+v", got.Changes)
	}
}

// Taking somebody else as the auditor lets nobody approve what is their own.
func TestANewAuditorDoesNotApprove(t *testing.T) {
	t.Parallel()
	k := newApproving(t)
	k.rule(k.tom, k.priya, false)
	id := k.waiting(k.joel)
	if name := k.asked(id); name != "Tom" {
		t.Fatalf("%q is asked first", name)
	}
	if _, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{AuditorID: k.tom, Date: "2027-01-11"}); err != nil {
		t.Fatal(err)
	}
	if name := k.asked(id); name != "Priya" {
		t.Errorf("%q is asked, want the stand-in", name)
	}
	k.refused(k.tom, id, 1)
	// Joel did it, and an admin's role does not change that. Neither does another correction.
	k.exec(`UPDATE users SET role_id = (SELECT role_id FROM users WHERE id = ?) WHERE id = ?`, k.tom, k.joel)
	k.refused(k.joel, id, 1)
	if _, err := k.audits.Edit(t.Context(), k.me(), id, model.EditAudit{Rev: 1, AuditorID: k.priya, Date: "2027-01-11"}); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{k.tom, k.joel, k.priya} {
		k.refused(who, id, 1)
	}
	if name := k.asked(id); name != "Amara" {
		t.Errorf("%q is asked, want the owner", name)
	}
	// What the phone still has does not bring the old one back.
	if _, err := k.audits.Finish(t.Context(), k.who(k.joel), id, round(0, map[string]int{"plain": 1}, nil)); err != nil {
		t.Error(err)
	}
	if got := k.report(id); got.Auditor.Name != "Priya Nair" || got.Signature.Name != "Amara Osei" {
		t.Errorf("%+v, signed by %s", got.Auditor, got.Signature.Name)
	}
}
