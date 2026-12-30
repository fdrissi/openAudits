package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"audit/internal/db"
	"audit/internal/model"
)

// Person is somebody who asks for something, with what they may do in their company.
type Person struct {
	CompanyID, ID string
	Access
}

// App is the app itself, for what no person asks for.
func App(companyID string) Person {
	return Person{CompanyID: companyID, Access: Of(model.Access{Owner: true})}
}

var (
	// ErrDisabled is for somebody who had access when they asked and does not have it any more.
	ErrDisabled = errors.New("this person is disabled")
	// ErrNotAllowed is for somebody who may not do this at all.
	ErrNotAllowed = errors.New("this person may not do that")
)

// Needs is all that somebody has to be allowed for one thing.
type Needs []model.May

func (n Needs) Met(by Access) bool {
	return !slices.ContainsFunc(n, func(one model.May) bool { return !by.May(one) })
}

// Tx runs work in one write transaction, with the person as they are in it: what they may do can have changed since they asked.
func Tx(ctx context.Context, database *db.DB, who Person, needs Needs, work func(tx *sql.Tx, who Person) error) error {
	return database.Tx(ctx, func(tx *sql.Tx) error {
		now, err := Now(ctx, tx, who)
		if err != nil {
			return err
		}
		if !needs.Met(now.Access) {
			return ErrNotAllowed
		}
		return work(tx, now)
	})
}

const (
	places = `'departmentIds', json((SELECT json_group_array(department_id) FROM access_rule_places WHERE rule_id = r.id AND department_id IS NOT NULL)),
		'siteIds', json((SELECT json_group_array(site_id) FROM access_rule_places WHERE rule_id = r.id AND site_id IS NOT NULL)),
		'checklistIds', json((SELECT json_group_array(checklist_id) FROM access_rule_places WHERE rule_id = r.id AND checklist_id IS NOT NULL))`
	// RuleColumn is a model.AccessRule as JSON, of a rule r.
	RuleColumn = `json_object('kind', r.kind, 'parts', json(iif(r.kind = 'parts', r.gives, '[]')), 'permissions', json(iif(r.kind = 'permissions', r.gives, '[]')), ` + places + `)`
	// Column is a model.Access as JSON, of a user u.
	Column = `iif(u.is_owner = 1, '{"owner":true}', json_object('keepsAudits', json(iif(u.keeps_audits = 1, 'true', 'false')),
		'parts', json(printf('[%s]', concat_ws(',', iif(u.uses_app = 1, '"app"', NULL), iif(u.uses_web = 1, '"web"', NULL), iif(u.uses_results = 1, '"results"', NULL)))),
		'siteIds', json((SELECT json_group_array(site_id) FROM user_places WHERE user_id = u.id AND site_id IS NOT NULL)),
		'checklistIds', json((SELECT json_group_array(checklist_id) FROM user_places WHERE user_id = u.id AND checklist_id IS NOT NULL)),
		'rules', json((SELECT json_group_array(` + RuleColumn + `) FROM role_access_rules x JOIN access_rules r ON r.id = x.rule_id WHERE x.role_id = u.role_id))))`
)

// Read makes sense of what Column gives.
func Read(column string) (Access, error) {
	var has model.Access
	err := json.Unmarshal([]byte(column), &has)
	return Of(has), err
}

// Now returns a person as they are in this transaction. Their request may have waited for a change of what they may do.
func Now(ctx context.Context, q db.Queryer, who Person) (Person, error) {
	if who.ID == "" {
		return who, nil
	}
	var column string
	err := q.QueryRowContext(ctx, `SELECT `+Column+` FROM users u WHERE u.id = ? AND u.company_id = ? AND u.disabled_at IS NULL`, who.ID, who.CompanyID).Scan(&column)
	if errors.Is(err, sql.ErrNoRows) {
		return who, ErrDisabled
	}
	if err == nil {
		who.Access, err = Read(column)
	}
	return who, err
}

// Filter is Can as an SQL condition for a list. A column that is empty does not matter.
func (a Access) Filter(what model.May, siteColumn, checklistColumn string) (string, []any) {
	if !a.May(what) {
		return `false`, nil
	}
	return a.Covered(siteColumn, checklistColumn)
}

// Covered is Covers as an SQL condition.
func (a Access) Covered(siteColumn, checklistColumn string) (string, []any) {
	var all []string
	var args []any
	// in is a condition that is true for some ids, which are plain texts.
	in := func(column, from string, ids []string) string {
		args = append(args, db.List(ids))
		return column + ` IN (` + from + `(SELECT value FROM json_each(?)))`
	}
	const of = `SELECT id FROM sites WHERE department_id IN `
	if siteColumn != "" && len(a.sites) > 0 {
		all = append(all, in(siteColumn, ``, a.sites))
	}
	if checklistColumn != "" && len(a.checklists) > 0 {
		all = append(all, in(checklistColumn, ``, a.checklists))
	}
	var any []string
	before := len(args)
	for _, r := range a.places {
		var both, site []string
		if siteColumn != "" && len(r.SiteIDs) > 0 {
			site = append(site, in(siteColumn, ``, r.SiteIDs))
		}
		if siteColumn != "" && len(r.DepartmentIDs) > 0 {
			site = append(site, in(siteColumn, of, r.DepartmentIDs))
		}
		if len(site) > 0 {
			both = append(both, `(`+strings.Join(site, ` OR `)+`)`)
		}
		if checklistColumn != "" && len(r.ChecklistIDs) > 0 {
			both = append(both, in(checklistColumn, ``, r.ChecklistIDs))
		}
		if len(both) == 0 { // this one covers everything
			any, args = nil, args[:before]
			break
		}
		any = append(any, strings.Join(both, ` AND `))
	}
	if len(any) > 0 {
		all = append(all, `(`+strings.Join(any, ` OR `)+`)`)
	}
	if len(all) == 0 {
		return `true`, nil
	}
	return `(` + strings.Join(all, ` AND `) + `)`, args
}

// Worked is Covered for the sites and checklists that somebody works with. Without a permission about them there are none.
func (a Access) Worked(siteColumn, checklistColumn string) (string, []any) {
	if !a.May(model.MayDoAudits) && !a.May(model.MaySetUp) && !a.May(model.MaySeeResults) {
		return `false`, nil
	}
	return a.Covered(siteColumn, checklistColumn)
}

// CoveredDepartment is CoversDepartment as an SQL condition.
func (a Access) CoveredDepartment(column string) (string, []any) {
	if a.May(model.MayAddSites) {
		return `true`, nil
	}
	if len(a.sites) > 0 {
		return `false`, nil
	}
	var all []string
	for _, r := range a.places {
		all = append(all, r.DepartmentIDs...)
	}
	return column + ` IN (SELECT value FROM json_each(?))`, []any{db.List(all)}
}

// Has is an SQL condition that says whether a user may do something at all, wherever that is.
func Has(what model.May, user string) string {
	gives := fmt.Sprintf(`r.kind = 'permissions' AND g.value = '%s'`, what)
	mine := ``
	if part := partOf[what]; part != "" {
		mine = fmt.Sprintf(` AND %s.uses_%s = 1`, user, part)
		if slices.Contains(withPart, what) {
			gives += fmt.Sprintf(` OR r.kind = 'parts' AND g.value = '%s'`, part)
		}
	}
	if what == model.MayRemoveAudits {
		mine += ` AND ` + user + `.keeps_audits = 0`
	}
	return `(` + user + `.is_owner = 1 OR EXISTS (SELECT 1 FROM role_access_rules x JOIN access_rules r ON r.id = x.rule_id, json_each(r.gives) g
		WHERE x.role_id = ` + user + `.role_id AND (` + gives + `))` + mine + `)`
}

// Keeps is how long work that was started before somebody lost their access is still taken.
const Keeps = 30 * 24 * time.Hour

// Then returns what a person had at a moment, and the thing as it was. What ended more than 30 days ago is left out:
// then it is what came after that, up to what they have now.
func Then(ctx context.Context, q db.Queryer, who Person, with Thing, then string, now time.Time) (Access, Thing, error) {
	since := db.Time(now.Add(-Keeps))
	// The access and the department of that moment are the first ones that ended after it. Without one it is as it is now.
	var column, department sql.NullString
	var moved bool
	err := q.QueryRowContext(ctx,
		`SELECT (SELECT access FROM access_before WHERE user_id = ?1 AND ended_at > ?2 AND ended_at >= ?3 ORDER BY ended_at, rowid LIMIT 1), d.ended_at IS NOT NULL, d.department_id
		 FROM (SELECT 1) LEFT JOIN (SELECT ended_at, department_id FROM site_departments_before WHERE site_id = ?4 AND ended_at > ?2 AND ended_at >= ?3 ORDER BY ended_at, rowid LIMIT 1) d`,
		who.ID, then, since, with.Site).Scan(&column, &moved, &department)
	before := who.Access
	if err == nil && column.Valid {
		before, err = Read(column.String)
	}
	if moved {
		with.Department = department.String
	}
	return before, with, err
}
