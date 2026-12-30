package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// roles returns every role of a company with its rules, and says which of them whoever asks may change.
func roles(ctx context.Context, q db.Queryer, who access.Person, team []person, rules []model.RuleRow) ([]model.RoleRow, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, rev, archived_at IS NOT NULL, name, type, description, (SELECT json_group_array(rule_id) FROM role_access_rules WHERE role_id = r.id) FROM roles r WHERE company_id = ? ORDER BY name_key, id`, who.CompanyID)
	list, err := scanAll(rows, err, func(rows *sql.Rows, r *model.RoleRow) error {
		var ids string
		if err := rows.Scan(&r.ID, &r.Rev, &r.Archived, &r.Name, &r.Type, &r.Description, &ids); err != nil {
			return err
		}
		return json.Unmarshal([]byte(ids), &r.RuleIDs)
	})
	if err != nil {
		return nil, err
	}
	gives := make([]access.Access, len(list))
	for i := range list {
		r := &list[i]
		gives[i] = access.OfRole(rulesOf(rules, r.RuleIDs))
		r.Yours = true
		for _, p := range team {
			if p.details.RoleID == r.ID {
				r.Yours = r.Yours && p.Yours
				if !p.Disabled {
					r.People++
				}
			}
		}
	}
	all, err := access.AllWithin(ctx, q, who.Access, gives)
	for i := range list {
		list[i].Yours = list[i].Yours && all[i]
	}
	return list, err
}

// rules returns every access rule of a company.
func rules(ctx context.Context, q db.Queryer, companyID string) ([]model.RuleRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, rev, archived_at IS NOT NULL, name, `+access.RuleColumn+` FROM access_rules r WHERE company_id = ? ORDER BY name_key, id`, companyID)
	return scanAll(rows, err, func(rows *sql.Rows, r *model.RuleRow) error {
		var rule string
		if err := rows.Scan(&r.ID, &r.Rev, &r.Archived, &r.Name, &rule); err != nil {
			return err
		}
		return json.Unmarshal([]byte(rule), &r.AccessRule)
	})
}

func rulesOf(all []model.RuleRow, ids []string) []model.AccessRule {
	var out []model.AccessRule
	for _, r := range all {
		if slices.Contains(ids, r.ID) {
			out = append(out, r.AccessRule)
		}
	}
	return out
}

// PeopleSetUp returns what the forms for people, roles and access rules choose from.
func (s *Service) PeopleSetUp(ctx context.Context, who access.Person) (out model.PeopleSetUp, err error) {
	// One transaction, so that the parts belong together.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if out.Roles, out.Rules, err = rolesAndRules(ctx, tx, who); err != nil {
		return out, err
	}
	if out.Departments, out.Sites, out.Checklists, err = placeChoices(ctx, tx, who, func(column string) string {
		picked := `EXISTS (SELECT 1 FROM access_rule_places WHERE ` + column + ` = p.id)`
		if column != "department_id" {
			picked += ` OR EXISTS (SELECT 1 FROM user_places WHERE ` + column + ` = p.id)`
		}
		return picked
	}); err != nil {
		return out, err
	}
	categories, err := tagCategories(ctx, tx, who.CompanyID)
	if err != nil {
		return out, err
	}
	out.TagCategories = slices.DeleteFunc(categories, func(c model.TagCategoryRow) bool { return c.ShownOn != model.TagUsePeople })
	out.MailServer, err = has(ctx, tx, `SELECT 1 FROM connections WHERE company_id = ? AND kind = 'mail'`, who.CompanyID)
	return out, err
}

// placeChoices returns the departments, sites and checklists to pick from that somebody has access to, with the archived
// ones that are picked already. picked is the condition for that, with the name of the column that has the id.
func placeChoices(ctx context.Context, q db.Queryer, who access.Person, picked func(column string) string) (departments, sites, checklists []model.PlaceChoice, err error) {
	inDepartment, departmentArgs := who.CoveredDepartment(`p.id`)
	atSite, siteArgs := who.Covered(`p.id`, ``)
	ofChecklist, checklistArgs := who.Covered(``, `p.id`)
	for _, one := range []struct {
		table, column, department, covered string
		args                               []any
		into                               *[]model.PlaceChoice
	}{
		{"departments", "department_id", `''`, inDepartment, departmentArgs, &departments},
		{"sites", "site_id", `coalesce(p.department_id, '')`, atSite, siteArgs, &sites},
		{"checklists", "checklist_id", `''`, ofChecklist, checklistArgs, &checklists},
	} {
		rows, err := q.QueryContext(ctx, `SELECT p.id, p.name, p.archived_at IS NOT NULL, `+one.department+` FROM `+one.table+` p WHERE p.company_id = ? AND (p.archived_at IS NULL OR `+picked(one.column)+`) AND `+one.covered+` ORDER BY p.name_key, p.id`,
			append([]any{who.CompanyID}, one.args...)...)
		if *one.into, err = scanAll(rows, err, func(rows *sql.Rows, c *model.PlaceChoice) error {
			return rows.Scan(&c.ID, &c.Name, &c.Archived, &c.DepartmentID)
		}); err != nil {
			return nil, nil, nil, err
		}
	}
	return departments, sites, checklists, nil
}

// rolesAndRules returns both. Whoever asks may change a rule when it gives nothing by itself but what they have, and when
// they may change every role that has it.
func rolesAndRules(ctx context.Context, q db.Queryer, who access.Person) ([]model.RoleRow, []model.RuleRow, error) {
	team, err := people(ctx, q, who, `true`)
	if err != nil {
		return nil, nil, err
	}
	rules, err := rules(ctx, q, who.CompanyID)
	if err != nil {
		return nil, nil, err
	}
	roles, err := roles(ctx, q, who, team, rules)
	if err != nil {
		return nil, nil, err
	}
	gives := make([]access.Access, len(rules))
	for i, r := range rules {
		gives[i] = access.OfRule(r.AccessRule).Wherever(who.Access)
		if r.Kind == model.RuleKindPlaces {
			gives[i] = who.Access.Wherever(access.OfRule(r.AccessRule))
		}
	}
	all, err := access.AllWithin(ctx, q, who.Access, gives)
	for i := range rules {
		rules[i].Yours = all[i]
		for _, role := range roles {
			if slices.Contains(role.RuleIDs, rules[i].ID) {
				rules[i].Yours = rules[i].Yours && role.Yours
				rules[i].People += role.People
			}
		}
	}
	return roles, rules, err
}

const (
	havingRole = `u.role_id = ?`
	havingRule = `u.role_id IN (SELECT role_id FROM role_access_rules WHERE rule_id = ?)`
)

// SaveRole adds a role or changes one, with what everybody who has it may do.
func (s *Service) SaveRole(ctx context.Context, who access.Person, id string, in model.SaveRole) (model.RoleRow, error) {
	d := in.RoleDetails
	d.Name, d.Description, d.RuleIDs = oneLine(d.Name), strings.TrimSpace(d.Description), unique(d.RuleIDs)
	var out model.RoleRow
	err := access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		before, all, err := s.role(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if before == nil && in.Rev != 1 {
			return audits.ErrNotFound
		}
		if before != nil {
			slices.Sort(before.RuleIDs)
			again, err := changes(before.Rev, in.Rev, func() (bool, error) {
				return reflect.DeepEqual(before.RoleDetails, model.RoleDetails{Name: d.Name, Type: d.Type, Description: d.Description, RuleIDs: slices.Sorted(slices.Values(d.RuleIDs))}), nil
			})
			if again || err != nil {
				out = *before
				return err
			}
			if err := yours(ctx, tx, who, before.Yours, havingRole, id); err != nil {
				return err
			}
		}
		r := &audits.Refusal{}
		checkName(r, "name", d.Name)
		if taken, err := nameTaken(ctx, tx, "roles", who.CompanyID, id, d.Name); err != nil {
			return err
		} else if taken && (before == nil || !before.Archived) {
			r.Add("name", "Another role has this name.")
		}
		if d.Type != model.RoleTypeAuditor && d.Type != model.RoleTypeAdmin {
			r.Add("type", "Choose a type.")
		}
		checkLength(r, "description", d.Description, maxText)
		if len(d.RuleIDs) == 0 {
			r.Add("ruleIds", "Pick at least one access rule.")
		}
		for _, ruleID := range d.RuleIDs {
			known := slices.ContainsFunc(all, func(one model.RuleRow) bool {
				return one.ID == ruleID && (!one.Archived || before != nil && slices.Contains(before.RuleIDs, ruleID))
			})
			if !known {
				r.Add("ruleIds", "Choose the access rules from the list.")
			}
		}
		if err := result(r); err != nil {
			return err
		}
		if err := s.changeAccess(ctx, tx, who, "ruleIds", havingRole, []any{id}, func() error {
			now := db.Time(s.now())
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO roles (id, company_id, name, name_key, type, description, created_at, updated_at) VALUES (?, ?, ?, fold(?), ?, ?, ?, ?)
				 ON CONFLICT (id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key, type = excluded.type, description = excluded.description, rev = rev + 1, updated_at = excluded.updated_at`,
				id, who.CompanyID, d.Name, d.Name, d.Type, d.Description, now, now); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM role_access_rules WHERE role_id = ?`, id); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO role_access_rules (role_id, rule_id) SELECT ?, value FROM json_each(?)`, id, db.List(d.RuleIDs))
			return err
		}); err != nil {
			return err
		}
		if out, err = s.savedRole(ctx, tx, who, id); err == nil && !out.Yours {
			err = refuse("ruleIds", moreThanMine)
		}
		return err
	})
	return out, err
}

// role returns a role, or nil when there is none with this id yet, and all rules of the company.
func (s *Service) role(ctx context.Context, tx *sql.Tx, who access.Person, id string) (*model.RoleRow, []model.RuleRow, error) {
	isNew, err := free(ctx, tx, who.CompanyID, "roles", id)
	if err != nil {
		return nil, nil, err
	}
	roles, rules, err := rolesAndRules(ctx, tx, who)
	if err != nil || isNew {
		return nil, rules, err
	}
	return &roles[slices.IndexFunc(roles, func(r model.RoleRow) bool { return r.ID == id })], rules, nil
}

func (s *Service) savedRole(ctx context.Context, tx *sql.Tx, who access.Person, id string) (model.RoleRow, error) {
	role, _, err := s.role(ctx, tx, who, id)
	if err != nil {
		return model.RoleRow{}, err
	}
	return *role, nil
}

// yours refuses the change of a role or a rule that whoever asks may not change, and says why.
func yours(ctx context.Context, tx *sql.Tx, who access.Person, may bool, having, id string) error {
	if may {
		return nil
	}
	own, err := has(ctx, tx, `SELECT 1 FROM users u WHERE u.id = ? AND `+having, who.ID, id)
	if err != nil {
		return err
	}
	if own {
		return ErrOwnAccess
	}
	return ErrMore
}

// ArchiveRole archives a role that nobody has, or brings one back.
func (s *Service) ArchiveRole(ctx context.Context, who access.Person, id string, in model.ArchiveRev) (model.RoleRow, error) {
	var out model.RoleRow
	err := access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		before, rules, err := s.role(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if before == nil {
			return audits.ErrNotFound
		}
		again, err := changes(before.Rev, in.Rev, func() (bool, error) { return before.Archived == in.Archived, nil })
		if again || err != nil {
			out = *before
			return err
		}
		if err := yours(ctx, tx, who, before.Yours, havingRole, id); err != nil {
			return err
		}
		if in.Archived {
			users, err := usedBy(ctx, tx, `trim(u.first_name || ' ' || u.last_name) || iif(u.disabled_at IS NULL, '', ' (disabled)') AS shown FROM users u WHERE u.role_id = ? ORDER BY fold(shown)`, id)
			if err != nil {
				return err
			}
			if users != "" {
				return refuse("archived", "This role cannot be archived while somebody has it: "+users+". Give them another role first.")
			}
		} else {
			if slices.ContainsFunc(rules, func(r model.RuleRow) bool { return r.Archived && slices.Contains(before.RuleIDs, r.ID) }) {
				return refuse("archived", "This role has an access rule that is archived. Bring that back first.")
			}
			if err := checkBack(ctx, tx, "roles", "role", who.CompanyID, id); err != nil {
				return err
			}
		}
		if err := setArchivedRev(ctx, tx, "roles", id, in.Archived, s); err != nil {
			return err
		}
		out, err = s.savedRole(ctx, tx, who, id)
		return err
	})
	return out, err
}

// SaveRule adds an access rule or changes one, with what everybody may do who has it through a role.
func (s *Service) SaveRule(ctx context.Context, who access.Person, id string, in model.SaveRule) (model.RuleRow, error) {
	d := in.RuleDetails
	d.Name, d.AccessRule = oneLine(d.Name), onlyItsKind(d.AccessRule)
	var out model.RuleRow
	err := access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		before, err := s.rule(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if before == nil && in.Rev != 1 {
			return audits.ErrNotFound
		}
		var had model.AccessRule
		if before != nil {
			had = before.AccessRule
			again, err := changes(before.Rev, in.Rev, func() (bool, error) {
				return before.Name == d.Name && reflect.DeepEqual(onlyItsKind(had), d.AccessRule), nil
			})
			if again || err != nil {
				out = *before
				return err
			}
			if err := yours(ctx, tx, who, before.Yours, havingRule, id); err != nil {
				return err
			}
		}
		r := &audits.Refusal{}
		checkName(r, "name", d.Name)
		if taken, err := nameTaken(ctx, tx, "access_rules", who.CompanyID, id, d.Name); err != nil {
			return err
		} else if taken && (before == nil || !before.Archived) {
			r.Add("name", "Another access rule has this name.")
		}
		field, err := checkRule(ctx, tx, r, who, d.AccessRule, had)
		if err != nil {
			return err
		}
		if err := result(r); err != nil {
			return err
		}
		if err := s.changeAccess(ctx, tx, who, field, havingRule, []any{id}, func() error { return writeRule(ctx, tx, who.CompanyID, id, d, db.Time(s.now())) }); err != nil {
			return err
		}
		if out, err = s.savedRule(ctx, tx, who, id); err == nil && !out.Yours {
			err = refuse(field, moreThanMine)
		}
		return err
	})
	return out, err
}

// onlyItsKind takes out what belongs to another kind of rule, and puts the lists in one order.
func onlyItsKind(r model.AccessRule) model.AccessRule {
	out := model.AccessRule{Kind: r.Kind, Parts: []model.Part{}, Permissions: []model.May{}, DepartmentIDs: []string{}, SiteIDs: []string{}, ChecklistIDs: []string{}}
	switch r.Kind {
	case model.RuleKindPlaces:
		out.DepartmentIDs, out.SiteIDs, out.ChecklistIDs = unique(r.DepartmentIDs), unique(r.SiteIDs), unique(r.ChecklistIDs)
	case model.RuleKindParts:
		out.Parts = unique(r.Parts)
	case model.RuleKindPermissions:
		out.Permissions = unique(r.Permissions)
	}
	slices.Sort(out.DepartmentIDs)
	slices.Sort(out.SiteIDs)
	slices.Sort(out.ChecklistIDs)
	slices.Sort(out.Parts)
	slices.Sort(out.Permissions)
	return out
}

// checkRule looks at what a rule covers, and returns the field where that is chosen.
func checkRule(ctx context.Context, tx *sql.Tx, r *audits.Refusal, who access.Person, now, before model.AccessRule) (string, error) {
	const none, wrong = "Pick at least one.", "Choose from the list."
	switch now.Kind {
	case model.RuleKindPlaces:
		if len(now.DepartmentIDs)+len(now.SiteIDs)+len(now.ChecklistIDs) == 0 {
			r.Add("siteIds", "Pick at least one department, site or checklist.")
		}
		return "siteIds", checkPlaces(ctx, tx, r, who, now, before)
	case model.RuleKindParts:
		if len(now.Parts) == 0 {
			r.Add("parts", none)
		}
		if slices.ContainsFunc(now.Parts, func(p model.Part) bool { return !slices.Contains(model.Parts, p) }) {
			r.Add("parts", wrong)
		}
		return "parts", nil
	case model.RuleKindPermissions:
		if len(now.Permissions) == 0 {
			r.Add("permissions", none)
		}
		if slices.ContainsFunc(now.Permissions, func(p model.May) bool { return !slices.Contains(model.Permissions, p) }) {
			r.Add("permissions", wrong)
		}
		return "permissions", nil
	}
	r.Add("kind", "Choose a type.")
	return "kind", nil
}

func writeRule(ctx context.Context, tx *sql.Tx, companyID, id string, d model.RuleDetails, now string) error {
	gives := []string{}
	for _, part := range d.Parts {
		gives = append(gives, string(part))
	}
	for _, permission := range d.Permissions {
		gives = append(gives, string(permission))
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO access_rules (id, company_id, name, name_key, kind, gives, created_at, updated_at) VALUES (?, ?, ?, fold(?), ?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key, kind = excluded.kind, gives = excluded.gives, rev = rev + 1, updated_at = excluded.updated_at`,
		id, companyID, d.Name, d.Name, d.Kind, db.List(gives), now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM access_rule_places WHERE rule_id = ?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO access_rule_places (rule_id, department_id, site_id, checklist_id)
		 SELECT ?1, value, NULL, NULL FROM json_each(?2) UNION ALL SELECT ?1, NULL, value, NULL FROM json_each(?3) UNION ALL SELECT ?1, NULL, NULL, value FROM json_each(?4)`,
		id, db.List(d.DepartmentIDs), db.List(d.SiteIDs), db.List(d.ChecklistIDs))
	return err
}

// rule returns an access rule, or nil when there is none with this id yet.
func (s *Service) rule(ctx context.Context, tx *sql.Tx, who access.Person, id string) (*model.RuleRow, error) {
	isNew, err := free(ctx, tx, who.CompanyID, "access_rules", id)
	if err != nil || isNew {
		return nil, err
	}
	_, list, err := rolesAndRules(ctx, tx, who)
	if err != nil {
		return nil, err
	}
	return &list[slices.IndexFunc(list, func(r model.RuleRow) bool { return r.ID == id })], nil
}

func (s *Service) savedRule(ctx context.Context, tx *sql.Tx, who access.Person, id string) (model.RuleRow, error) {
	rule, err := s.rule(ctx, tx, who, id)
	if err != nil {
		return model.RuleRow{}, err
	}
	return *rule, nil
}

// ArchiveRule archives a rule that no role uses, or brings one back.
func (s *Service) ArchiveRule(ctx context.Context, who access.Person, id string, in model.ArchiveRev) (model.RuleRow, error) {
	var out model.RuleRow
	err := access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		before, err := s.rule(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if before == nil {
			return audits.ErrNotFound
		}
		again, err := changes(before.Rev, in.Rev, func() (bool, error) { return before.Archived == in.Archived, nil })
		if again || err != nil {
			out = *before
			return err
		}
		if err := yours(ctx, tx, who, before.Yours, havingRule, id); err != nil {
			return err
		}
		if in.Archived {
			roles, err := usedBy(ctx, tx, `r.name FROM roles r JOIN role_access_rules x ON x.role_id = r.id WHERE x.rule_id = ? AND r.archived_at IS NULL ORDER BY r.name_key`, id)
			if err != nil {
				return err
			}
			if roles != "" {
				return refuse("archived", "This access rule cannot be archived while a role has it: "+roles+". Take it out there first.")
			}
		} else if err := checkBack(ctx, tx, "access_rules", "access rule", who.CompanyID, id); err != nil {
			return err
		}
		if err := setArchivedRev(ctx, tx, "access_rules", id, in.Archived, s); err != nil {
			return err
		}
		out, err = s.savedRule(ctx, tx, who, id)
		return err
	})
	return out, err
}

func setArchivedRev(ctx context.Context, tx *sql.Tx, table, id string, archived bool, s *Service) error {
	if err := setArchived(ctx, tx, table, id, archived, s.now()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE `+table+` SET rev = rev + 1 WHERE id = ?`, id)
	return err
}

// usedBy names the first ones that a query finds, and says how many more there are. It is empty when there is none.
func usedBy(ctx context.Context, q db.Queryer, query string, args ...any) (string, error) {
	found, err := some(ctx, q, query, args...)
	names := strings.Join(found.Names, ", ")
	if more := found.Count - len(found.Names); more > 0 {
		names += fmt.Sprintf(" and %d more", more)
	}
	return names, err
}
