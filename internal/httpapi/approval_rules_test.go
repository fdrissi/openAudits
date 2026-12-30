package httpapi_test

import (
	"net/http"
	"testing"

	"audit/internal/model"
	"audit/internal/testkit"
)

// mayApprove gives somebody who is there already the permission to approve audits and fixes.
func (a *app) mayApprove(id string) {
	a.t.Helper()
	a.exec(`UPDATE users SET role_id = (SELECT id FROM roles WHERE type = 'admin' AND company_id = users.company_id ORDER BY id LIMIT 1) WHERE id = ?`, id)
}

func TestApprovalRules(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	person := func(first string) string {
		return a.text(`SELECT id FROM users WHERE first_name = ? AND company_id <> 'other'`, first)
	}
	site := func(name string) string { return a.text(`SELECT id FROM sites WHERE name = ?`, name) }
	amara, tom, priya, mill, harbour := person("Amara"), person("Tom"), person("Priya"), site("Mill Road"), site("Harbour Street")
	checklist := a.text(`SELECT id FROM checklists WHERE archived_at IS NULL ORDER BY name_key LIMIT 1`)
	if a.mayApprove(tom); a.setUpApprovals(owner).Alone {
		t.Error("the owner is alone although somebody else may approve")
	}
	id := testkit.NewID()
	in := model.SaveApprovalRule{Rev: 1, ApprovalRule: model.ApprovalRule{Kind: model.ApprovalKindAudits, ApproverID: tom, StandInID: amara, Signature: true, SiteIDs: []string{mill, harbour, mill}, ChecklistIDs: []string{checklist}}}
	var saved, again model.ApprovalRow
	a.send(owner, "PUT", "/api/setup/approvals/"+id, in, &saved)
	a.send(owner, "PUT", "/api/setup/approvals/"+id, in, &again)
	if saved.Rev != 1 || len(saved.SiteIDs) != 2 || !saved.Signature || !saved.Fits || saved.ApproverName != "Tom Lindqvist" || saved.StandInName != "Amara Osei" || toJSON(t, saved) != toJSON(t, again) {
		t.Errorf("%s and then %s", toJSON(t, saved), toJSON(t, again))
	}
	field := func(id, field string, change func(*model.SaveApprovalRule)) {
		t.Helper()
		next := in
		change(&next)
		if e := refused(t, a.send(owner, "PUT", "/api/setup/approvals/"+id, next, nil), 422, "invalid_fields"); e.Fields[field] == "" || len(e.Fields) != 1 {
			t.Errorf("%v, want %s", e.Fields, field)
		}
	}
	fresh := testkit.NewID()
	field(fresh, "approverId", func(r *model.SaveApprovalRule) { r.ApproverID, r.StandInID = "", "" })
	field(fresh, "approverId", func(r *model.SaveApprovalRule) { r.ApproverID = priya })
	field(fresh, "standInId", func(r *model.SaveApprovalRule) { r.StandInID = priya })
	field(fresh, "standInId", func(r *model.SaveApprovalRule) { r.StandInID = tom })
	field(fresh, "siteIds", func(r *model.SaveApprovalRule) { r.SiteIDs = []string{testkit.NewID()} })
	field(fresh, "checklistIds", func(r *model.SaveApprovalRule) { r.ChecklistIDs = []string{testkit.NewID()} })
	field(fresh, "kind", func(r *model.SaveApprovalRule) { r.Kind = "all" })
	field(id, "kind", func(r *model.SaveApprovalRule) { r.Rev, r.Kind = 2, model.ApprovalKindActions })
	refused(t, a.send(owner, "PUT", "/api/setup/approvals/"+testkit.NewID(), model.SaveApprovalRule{Rev: 2, ApprovalRule: in.ApprovalRule}, nil), 404, "not_found")
	next := in
	next.Signature = false
	refused(t, a.send(owner, "PUT", "/api/setup/approvals/"+id, next, nil), 409, "changed")

	// Whoever may approve at one of two sites only is not offered for both.
	a.mayApprove(priya)
	a.exec(`INSERT INTO user_places (user_id, site_id) VALUES (?, ?)`, priya, mill)
	check := func(id string, rule model.ApprovalRule) (names string, out model.ApprovalCheck) {
		t.Helper()
		a.send(owner, "POST", "/api/setup/approvals/"+id+"/check", rule, &out)
		for _, p := range out.People {
			names += p.Name + ", "
		}
		return names, out
	}
	if names, out := check(id, in.ApprovalRule); names != "Amara Osei, Tom Lindqvist, " || !out.People[0].Owner || len(out.Others) != 0 || !out.Counts {
		t.Errorf("%+v", out)
	}
	if names, _ := check(testkit.NewID(), model.ApprovalRule{Kind: model.ApprovalKindAudits, SiteIDs: []string{mill}}); names != "Amara Osei, Priya Nair, Tom Lindqvist, " {
		t.Errorf("at one site: %s", names)
	}
	field(fresh, "approverId", func(r *model.SaveApprovalRule) { r.ApproverID = priya })
	if _, out := check(testkit.NewID(), model.ApprovalRule{Kind: model.ApprovalKindAudits, SiteIDs: []string{mill}}); len(out.Others) != 1 || out.Others[0] != id || !out.Counts {
		t.Errorf("won over by a more exact one: %+v", out)
	}
	if _, out := check(testkit.NewID(), model.ApprovalRule{Kind: model.ApprovalKindActions, SiteIDs: []string{mill}}); len(out.Others) != 0 {
		t.Errorf("a rule for audits is before one for fixes: %+v", out)
	}

	// The rule of a person who may not approve any more says so, and does not come back.
	a.exec(`UPDATE users SET role_id = NULL WHERE id = ?`, tom)
	if set := a.setUpApprovals(owner); set.Rules[0].Fits || set.OwnerName != "Amara Osei" {
		t.Errorf("%+v", set)
	}
	a.send(owner, "PUT", "/api/setup/approvals/"+id+"/archived", model.ArchiveRev{Archived: true, Rev: 2}, &saved)
	a.send(owner, "PUT", "/api/setup/approvals/"+id+"/archived", model.ArchiveRev{Archived: true, Rev: 2}, &saved)
	if !saved.Archived || saved.Rev != 2 {
		t.Errorf("%+v", saved)
	}
	refused(t, a.send(owner, "PUT", "/api/setup/approvals/"+id+"/archived", model.ArchiveRev{Rev: 3}, nil), 422, "invalid_fields")
	a.mayApprove(tom)
	made := a.text(`SELECT created_at FROM approval_rules WHERE id = ?`, id)
	a.send(owner, "PUT", "/api/setup/approvals/"+id+"/archived", model.ArchiveRev{Rev: 3}, &saved)
	if saved.Archived || !saved.Fits || a.text(`SELECT created_at FROM approval_rules WHERE id = ?`, id) != made {
		t.Errorf("%+v", saved)
	}

	// A rule for fixes has no stand-in and no signature.
	fixes := testkit.NewID()
	a.send(owner, "PUT", "/api/setup/approvals/"+fixes, model.SaveApprovalRule{Rev: 1, ApprovalRule: model.ApprovalRule{Kind: model.ApprovalKindActions, ApproverID: amara, StandInID: tom, Signature: true}}, &saved)
	if saved.StandInID != "" || saved.Signature {
		t.Errorf("%+v", saved)
	}
	testkit.Elsewhere(t, a.db)
	a.exec(`UPDATE approval_rules SET company_id = 'other' WHERE id = ?`, fixes)
	refused(t, a.send(owner, "PUT", "/api/setup/approvals/"+fixes, model.SaveApprovalRule{Rev: 2, ApprovalRule: model.ApprovalRule{Kind: model.ApprovalKindActions, ApproverID: amara}}, nil), 404, "not_found")
}

func (a *app) setUpApprovals(cookie string) (out model.ApprovalSetUp) {
	a.t.Helper()
	a.send(cookie, "GET", "/api/setup/approvals", nil, &out)
	return out
}

func TestAuditsNeedApproval(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	rosa, _ := a.person("Rosa Reyes", model.RoleTypeAdmin, where{})
	amara := a.text(`SELECT id FROM users WHERE first_name = 'Amara'`)
	tom := a.text(`SELECT id FROM users WHERE first_name = 'Tom'`)
	save := func(id string, change func(*model.SavePerson)) model.PersonRow {
		t.Helper()
		p := a.as(owner, id)
		change(&p)
		var row model.PersonRow
		a.send(owner, "PUT", "/api/people/"+id, p, &row)
		return row
	}
	need := func(p *model.SavePerson) { p.NeedsApproval = true }
	if row := save(tom, need); row.Details == nil || !row.Details.NeedsApproval {
		t.Fatalf("%+v", row)
	}
	if save(amara, need).Details.NeedsApproval {
		t.Error("the owner needs approval")
	}
	tomIn := sessionCookie(t, a.signIn("tom@northside.example", testkit.Password)).Value
	mine := a.started(tomIn)
	a.exec(`UPDATE audits SET auditor_id = ? WHERE id = ?`, tom, mine.id)
	done(t, a.send(tomIn, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, nil))
	asked := func() string {
		return a.text(`SELECT coalesce((SELECT asked_id FROM audit_approvals WHERE audit_id = ?), '')`, mine.id)
	}
	if status := a.text(`SELECT status FROM audits WHERE id = ?`, mine.id); status != "waiting" || asked() != amara {
		t.Fatalf("%s, asked is %s", status, asked())
	}

	// The mark goes when somebody becomes the owner.
	save(rosa, need)
	done(t, a.send(owner, "PUT", "/api/owner", model.HandOver{PersonID: rosa, Password: testkit.Password}, nil))
	if a.count(`SELECT count(*) FROM users WHERE id = ? AND needs_approval = 0`, rosa) != 1 || asked() != amara {
		t.Errorf("asked is %q, want whoever was asked and still may approve", asked())
	}
	rosaIn := sessionCookie(t, a.signIn("rosa.reyes@northside.example", testkit.Password)).Value
	// Whoever is asked and disabled is not asked any more.
	a.send(rosaIn, "PUT", "/api/people/"+amara+"/disabled", model.DisablePerson{Disabled: true, Rev: a.count(`SELECT rev FROM users WHERE id = ?`, amara) + 1}, &model.PersonRow{})
	if asked() != rosa {
		t.Errorf("asked is %s, want Rosa", asked())
	}
}

func done(t *testing.T, r *http.Response) {
	t.Helper()
	if text := body(t, r); r.StatusCode >= 300 {
		t.Fatalf("status %d: %s", r.StatusCode, text)
	}
}
