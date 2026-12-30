// Package approvals decides which rule asks for the approval of an audit or a fix, and who is asked. Nothing else does.
package approvals

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// Rule is an approval rule that is in use. Lists that are empty are for everything.
type Rule struct {
	model.ApprovalRule
	ID, CreatedAt string
}

// Load returns the rules of one kind that a company uses.
func Load(ctx context.Context, q db.Queryer, companyID string, kind model.ApprovalKind) ([]Rule, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.created_at, `+Column+` FROM approval_rules r WHERE r.company_id = ? AND r.kind = ? AND r.archived_at IS NULL`, companyID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Rule
	for rows.Next() {
		var r Rule
		var rule string
		if err := rows.Scan(&r.ID, &r.CreatedAt, &rule); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(rule), &r.ApprovalRule); err != nil {
			return nil, err
		}
		all = append(all, r)
	}
	return all, rows.Err()
}

// Column is a model.ApprovalRule as JSON, of a rule r.
const Column = `json_object('kind', r.kind, 'approverId', r.approver_id, 'standInId', coalesce(r.stand_in_id, ''), 'signature', json(iif(r.signature = 1, 'true', 'false')),
	'departmentIds', json((SELECT json_group_array(department_id) FROM approval_rule_places WHERE rule_id = r.id AND department_id IS NOT NULL)),
	'siteIds', json((SELECT json_group_array(site_id) FROM approval_rule_places WHERE rule_id = r.id AND site_id IS NOT NULL)),
	'checklistIds', json((SELECT json_group_array(checklist_id) FROM approval_rule_places WHERE rule_id = r.id AND checklist_id IS NOT NULL)))`

// names says which of checklist, site and department a rule names for an audit, or that it is not for that audit. The
// sites of a rule are the ones it names and all of the departments it names.
func (r Rule) names(t access.Thing) (checklist, site, department, fits bool) {
	checklist, site, department = slices.Contains(r.ChecklistIDs, t.Checklist), slices.Contains(r.SiteIDs, t.Site), t.Department != "" && slices.Contains(r.DepartmentIDs, t.Department)
	fits = (checklist || len(r.ChecklistIDs) == 0) && (site || department || len(r.SiteIDs)+len(r.DepartmentIDs) == 0)
	return checklist, site, department, fits
}

// Wins returns the rule that counts for an audit or a fix there: the one that names more of checklist, site and
// department, then the one that names the checklist, then the site, and of two that are equal the newest.
func Wins(rules []Rule, t access.Thing) (Rule, bool) {
	fit := slices.DeleteFunc(slices.Clone(rules), func(r Rule) bool { _, _, _, fits := r.names(t); return !fits })
	if len(fit) == 0 {
		return Rule{}, false
	}
	return slices.MaxFunc(fit, func(a, b Rule) int {
		return cmp.Or(cmp.Compare(a.rank(t), b.rank(t)), cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
	}), true
}

func (r Rule) rank(t access.Thing) int {
	rank := 0
	checklist, site, department, _ := r.names(t)
	for _, one := range []struct {
		named  bool
		weight int
	}{{checklist, 4}, {site, 2}, {department, 1}} {
		if one.named {
			rank += 8 + one.weight // one more counts for more than which one it is
		}
	}
	return rank
}

// Person is somebody who may approve something, somewhere.
type Person struct {
	access.Person
	Name, Email string
}

// People returns everybody of a company who may approve audits, or fixes, somewhere. The owner comes first.
func People(ctx context.Context, q db.Queryer, companyID string, may model.May) ([]Person, error) {
	rows, err := q.QueryContext(ctx, `SELECT u.id, trim(u.first_name || ' ' || u.last_name) AS name, u.email, `+access.Column+` FROM users u
		WHERE u.company_id = ? AND u.disabled_at IS NULL AND `+access.Has(may, `u`)+` ORDER BY u.is_owner DESC, fold(name), u.id`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Person
	for rows.Next() {
		p := Person{Person: access.Person{CompanyID: companyID}}
		var column string
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &column); err != nil {
			return nil, err
		}
		if p.Access, err = access.Read(column); err != nil {
			return nil, err
		}
		all = append(all, p)
	}
	return all, rows.Err()
}

// Asked returns who of these people is asked about something: the first one of a rule who may approve it, then the
// owner, then anybody else who may. not are the ones whose own work it is. Without anybody it is nil.
func Asked(people []Person, may model.May, about access.Thing, first, not []string) *Person {
	can := func(p Person) bool { return p.Can(may, about) && !slices.Contains(not, p.ID) }
	for _, id := range first {
		if at := slices.IndexFunc(people, func(p Person) bool { return p.ID == id && can(p) }); at >= 0 {
			return &people[at]
		}
	}
	if at := slices.IndexFunc(people, can); at >= 0 {
		return &people[at]
	}
	return nil
}

// Before returns the rules that count instead of one of them somewhere, and whether that one counts anywhere. sites are
// all there are, with their departments. Without any site or checklist there is nothing to say yet.
func Before(rules []Rule, id string, sites []access.Thing, checklists []string) (others []string, counts bool) {
	at := slices.IndexFunc(rules, func(r Rule) bool { return r.ID == id })
	fits := false
	for _, t := range kinds(rules, sites, checklists) {
		if _, _, _, is := rules[at].names(t); !is {
			continue
		}
		fits = true
		if first, _ := Wins(rules, t); first.ID == id {
			counts = true
		} else if !slices.Contains(others, first.ID) {
			others = append(others, first.ID)
		}
	}
	return others, counts || !fits
}

// kinds leaves out every site and checklist that is the same to all rules as another one, because there can be many.
func kinds(rules []Rule, sites []access.Thing, checklists []string) []access.Thing {
	named := func(list func(Rule) []string) map[string]bool {
		all := map[string]bool{}
		for _, r := range rules {
			for _, id := range list(r) {
				all[id] = true
			}
		}
		return all
	}
	bySite, byDepartment := named(func(r Rule) []string { return r.SiteIDs }), named(func(r Rule) []string { return r.DepartmentIDs })
	byChecklist := named(func(r Rule) []string { return r.ChecklistIDs })
	seen := map[string]bool{}
	var lists []string
	for _, id := range checklists {
		kind := id
		if !byChecklist[id] {
			kind = ""
		}
		if !seen[kind] {
			seen[kind], lists = true, append(lists, id)
		}
	}
	var out []access.Thing
	clear(seen)
	for _, s := range sites {
		kind := s.Site
		if !bySite[s.Site] {
			if kind = "other"; byDepartment[s.Department] {
				kind = "in " + s.Department
			}
		}
		if seen[kind] {
			continue
		}
		seen[kind] = true
		for _, checklist := range lists {
			out = append(out, access.Thing{Site: s.Site, Department: s.Department, Checklist: checklist})
		}
	}
	return out
}
