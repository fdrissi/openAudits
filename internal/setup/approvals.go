package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"

	"audit/internal/access"
	"audit/internal/approvals"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// approving is the permission that whoever a rule names needs.
var approving = map[model.ApprovalKind]model.May{
	model.ApprovalKindAudits: model.MayApproveAudits, model.ApprovalKindActions: model.MayApproveActions,
}

// approvalRules returns the approval rules of a company, the newest first.
func approvalRules(ctx context.Context, q db.Queryer, companyID, which string, args ...any) ([]model.ApprovalRow, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT r.id, r.rev, r.archived_at IS NOT NULL, `+approvals.Column+`, trim(a.first_name || ' ' || a.last_name), coalesce(trim(b.first_name || ' ' || b.last_name), '')
		 FROM approval_rules r JOIN users a ON a.id = r.approver_id LEFT JOIN users b ON b.id = r.stand_in_id WHERE r.company_id = ? AND `+which+` ORDER BY r.created_at DESC, r.id DESC`, append([]any{companyID}, args...)...)
	list, err := scanAll(rows, err, func(rows *sql.Rows, r *model.ApprovalRow) error {
		var rule string
		if err := rows.Scan(&r.ID, &r.Rev, &r.Archived, &rule, &r.ApproverName, &r.StandInName); err != nil {
			return err
		}
		return json.Unmarshal([]byte(rule), &r.ApprovalRule)
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	for kind, may := range approving {
		people, err := approvals.People(ctx, q, companyID, may)
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			var theirs []*model.ApprovalRow
			var needs []access.Access
			for i := range list {
				if r := &list[i]; r.Kind == kind && r.ApproverID == p.ID {
					theirs, needs = append(theirs, r), append(needs, needed(r.ApprovalRule))
				}
			}
			fits, err := access.AllWithin(ctx, q, p.Access, needs)
			if err != nil {
				return nil, err
			}
			for i, r := range theirs {
				r.Fits = fits[i]
			}
		}
	}
	return list, nil
}

// needed is what somebody has to have to approve everything that a rule is for.
func needed(r model.ApprovalRule) access.Access {
	return access.OfRole([]model.AccessRule{
		{Kind: model.RuleKindPermissions, Permissions: []model.May{approving[r.Kind]}},
		{Kind: model.RuleKindPlaces, DepartmentIDs: r.DepartmentIDs, SiteIDs: r.SiteIDs, ChecklistIDs: r.ChecklistIDs},
	})
}

// canApprove returns who may approve everything that a rule is for, the owner first.
func canApprove(ctx context.Context, q db.Queryer, companyID string, r model.ApprovalRule) ([]model.ApprovalPerson, error) {
	people, err := approvals.People(ctx, q, companyID, approving[r.Kind])
	if err != nil {
		return nil, err
	}
	out, needs := []model.ApprovalPerson{}, []access.Access{needed(r)}
	for _, p := range people {
		may, err := access.AllWithin(ctx, q, p.Access, needs)
		if err != nil {
			return nil, err
		}
		if may[0] {
			out = append(out, model.ApprovalPerson{ID: p.ID, Name: p.Name, Owner: p.IsOwner()})
		}
	}
	return out, nil
}

// ApprovalSetUp returns the approval rules and what their form chooses from.
func (s *Service) ApprovalSetUp(ctx context.Context, who access.Person) (out model.ApprovalSetUp, err error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if out.Rules, err = approvalRules(ctx, tx, who.CompanyID, `true`); err != nil {
		return out, err
	}
	if out.Departments, out.Sites, out.Checklists, err = placeChoices(ctx, tx, who, func(column string) string {
		return `EXISTS (SELECT 1 FROM approval_rule_places WHERE ` + column + ` = p.id)`
	}); err != nil {
		return out, err
	}
	people, err := approvals.People(ctx, tx, who.CompanyID, model.MayApproveAudits)
	if err != nil {
		return out, err
	}
	out.Alone = !slices.ContainsFunc(people, func(p approvals.Person) bool { return !p.IsOwner() })
	err = tx.QueryRowContext(ctx, `SELECT trim(first_name || ' ' || last_name) FROM users WHERE company_id = ? AND is_owner = 1 ORDER BY created_at, id LIMIT 1`, who.CompanyID).Scan(&out.OwnerName)
	return out, err
}

// CheckApprovalRule says who may approve what a rule is for as it is so far, and which other rules count instead of it.
func (s *Service) CheckApprovalRule(ctx context.Context, who access.Person, id string, in model.ApprovalRule) (out model.ApprovalCheck, err error) {
	in = tidyApproval(in)
	if approving[in.Kind] == "" {
		return out, refuse("kind", "Choose what the rule is for.")
	}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if out.People, err = canApprove(ctx, tx, who.CompanyID, in); err != nil {
		return out, err
	}
	rules, err := approvals.Load(ctx, tx, who.CompanyID, in.Kind)
	if err != nil {
		return out, err
	}
	if at := slices.IndexFunc(rules, func(r approvals.Rule) bool { return r.ID == id }); at >= 0 {
		rules[at].ApprovalRule = in
	} else {
		rules = append(rules, approvals.Rule{ApprovalRule: in, ID: id, CreatedAt: db.Time(s.now())})
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, coalesce(department_id, '') FROM sites WHERE company_id = ? AND archived_at IS NULL ORDER BY name_key, id`, who.CompanyID)
	sites, err := scanAll(rows, err, func(rows *sql.Rows, t *access.Thing) error { return rows.Scan(&t.Site, &t.Department) })
	if err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT id FROM checklists WHERE company_id = ? AND archived_at IS NULL ORDER BY name_key, id`, who.CompanyID)
	checklists, err := scanAll(rows, err, func(rows *sql.Rows, id *string) error { return rows.Scan(id) })
	if err != nil {
		return out, err
	}
	others, counts := approvals.Before(rules, id, sites, checklists)
	out.Others, out.Counts = orNone(others), counts
	return out, nil
}

// tidyApproval takes out what does not belong to the kind of a rule, and puts the lists in one order. The owner stands
// in for whoever approves fixes.
func tidyApproval(r model.ApprovalRule) model.ApprovalRule {
	r.DepartmentIDs, r.SiteIDs, r.ChecklistIDs = unique(r.DepartmentIDs), unique(r.SiteIDs), unique(r.ChecklistIDs)
	slices.Sort(r.DepartmentIDs)
	slices.Sort(r.SiteIDs)
	slices.Sort(r.ChecklistIDs)
	if r.Kind == model.ApprovalKindActions {
		r.StandInID, r.Signature = "", false
	}
	return r
}

func oneApprovalRule(ctx context.Context, tx *sql.Tx, companyID, id string) (*model.ApprovalRow, error) {
	isNew, err := free(ctx, tx, companyID, "approval_rules", id)
	if err != nil || isNew {
		return nil, err
	}
	list, err := approvalRules(ctx, tx, companyID, `r.id = ?`, id)
	if err != nil {
		return nil, err
	}
	return &list[0], nil
}

// SaveApprovalRule adds an approval rule or changes one. What waits already goes on with the rule as it was.
func (s *Service) SaveApprovalRule(ctx context.Context, who access.Person, id string, in model.SaveApprovalRule) (model.ApprovalRow, error) {
	rule := tidyApproval(in.ApprovalRule)
	var out *model.ApprovalRow
	err := access.Tx(ctx, s.db, who, forAll, func(tx *sql.Tx, who access.Person) error {
		before, err := oneApprovalRule(ctx, tx, who.CompanyID, id)
		if err != nil {
			return err
		}
		if before == nil && in.Rev != 1 {
			return audits.ErrNotFound
		}
		var had model.ApprovalRule
		if before != nil {
			had = tidyApproval(before.ApprovalRule)
			again, err := changes(before.Rev, in.Rev, func() (bool, error) { return reflect.DeepEqual(had, rule), nil })
			if again || err != nil {
				out = before
				return err
			}
		}
		r := &audits.Refusal{}
		if approving[rule.Kind] == "" || before != nil && had.Kind != rule.Kind {
			r.Add("kind", "Choose what the rule is for.")
			return r
		}
		places := func(r model.ApprovalRule) model.AccessRule {
			return model.AccessRule{DepartmentIDs: r.DepartmentIDs, SiteIDs: r.SiteIDs, ChecklistIDs: r.ChecklistIDs}
		}
		if err := checkPlaces(ctx, tx, r, who, places(rule), places(had)); err != nil {
			return err
		}
		if err := checkApprovers(ctx, tx, r, who.CompanyID, rule); err != nil {
			return err
		}
		if err := result(r); err != nil {
			return err
		}
		now := db.Time(s.now())
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO approval_rules (id, company_id, kind, approver_id, stand_in_id, signature, created_at, updated_at) VALUES (?, ?, ?, ?, nullif(?, ''), ?, ?, ?)
			 ON CONFLICT (id) DO UPDATE SET approver_id = excluded.approver_id, stand_in_id = excluded.stand_in_id, signature = excluded.signature, rev = rev + 1, updated_at = excluded.updated_at`,
			id, who.CompanyID, rule.Kind, rule.ApproverID, rule.StandInID, rule.Signature, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM approval_rule_places WHERE rule_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO approval_rule_places (rule_id, department_id, site_id, checklist_id)
			 SELECT ?1, value, NULL, NULL FROM json_each(?2) UNION ALL SELECT ?1, NULL, value, NULL FROM json_each(?3) UNION ALL SELECT ?1, NULL, NULL, value FROM json_each(?4)`,
			id, db.List(rule.DepartmentIDs), db.List(rule.SiteIDs), db.List(rule.ChecklistIDs)); err != nil {
			return err
		}
		out, err = oneApprovalRule(ctx, tx, who.CompanyID, id)
		return err
	})
	if err != nil {
		return model.ApprovalRow{}, err
	}
	return *out, nil
}

// checkApprovers looks whether the two people of a rule may approve everything that it is for.
func checkApprovers(ctx context.Context, tx *sql.Tx, r *audits.Refusal, companyID string, rule model.ApprovalRule) error {
	people, err := canApprove(ctx, tx, companyID, rule)
	if err != nil {
		return err
	}
	may := func(id string) bool {
		return slices.ContainsFunc(people, func(p model.ApprovalPerson) bool { return p.ID == id })
	}
	const not = "This person may not approve everything that the rule is for. Choose somebody else, or fewer sites and checklists."
	switch {
	case rule.ApproverID == "":
		r.Add("approverId", "Choose who approves.")
	case !may(rule.ApproverID):
		r.Add("approverId", not)
	}
	switch {
	case rule.StandInID == "":
	case rule.StandInID == rule.ApproverID:
		r.Add("standInId", "Choose somebody else than the approver.")
	case !may(rule.StandInID):
		r.Add("standInId", not)
	}
	return nil
}

// ArchiveApprovalRule takes an approval rule out of use, or brings it back.
func (s *Service) ArchiveApprovalRule(ctx context.Context, who access.Person, id string, in model.ArchiveRev) (model.ApprovalRow, error) {
	var out *model.ApprovalRow
	err := access.Tx(ctx, s.db, who, forAll, func(tx *sql.Tx, who access.Person) error {
		before, err := oneApprovalRule(ctx, tx, who.CompanyID, id)
		if err != nil {
			return err
		}
		if before == nil {
			return audits.ErrNotFound
		}
		again, err := changes(before.Rev, in.Rev, func() (bool, error) { return before.Archived == in.Archived, nil })
		if again || err != nil {
			out = before
			return err
		}
		if !in.Archived {
			r := &audits.Refusal{}
			if err := checkApprovers(ctx, tx, r, who.CompanyID, before.ApprovalRule); err != nil {
				return err
			}
			if len(r.Fields) > 0 {
				return refuse("archived", "This rule names somebody who may not approve there any more. Add a new rule instead.")
			}
		}
		if err := setArchivedRev(ctx, tx, "approval_rules", id, in.Archived, s); err != nil {
			return err
		}
		out, err = oneApprovalRule(ctx, tx, who.CompanyID, id)
		return err
	})
	if err != nil {
		return model.ApprovalRow{}, err
	}
	return *out, nil
}
