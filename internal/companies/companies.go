// Package companies holds companies with their departments, sites and people, as an audit needs them.
package companies

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// MaxCode is how many characters the code of a site can have. maxCode in web/src/companies.ts is the same.
const MaxCode = 20

func Add(ctx context.Context, q db.Queryer, c model.Company, now time.Time) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO companies (id, name, short_name, usual_start, usual_finish, brand_colour, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.ShortName, c.UsualStart, c.UsualFinish, c.BrandColour, db.Time(now), db.Time(now))
	return err
}

func Get(ctx context.Context, q db.Queryer, companyID string) (model.Company, error) {
	var c model.Company
	err := q.QueryRowContext(ctx,
		`SELECT id, name, short_name, usual_start, usual_finish, brand_colour, coalesce(logo_id, '') FROM companies WHERE id = ?`, companyID).
		Scan(&c.ID, &c.Name, &c.ShortName, &c.UsualStart, &c.UsualFinish, &c.BrandColour, &c.LogoID)
	return c, err
}

// AddSite adds a site, with an id of its own when it has none.
func AddSite(ctx context.Context, q db.Queryer, companyID string, s model.Site, now time.Time) error {
	if s.ID == "" {
		s.ID = uuid.Must(uuid.NewV7()).String()
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO sites (id, company_id, name, name_key, code, address, postcode, latitude, longitude, time_zone, department_id, usual_fixer_id, created_at, updated_at)
		 VALUES (?, ?, ?, fold(?), ?, ?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), ?, ?)`,
		s.ID, companyID, s.Name, s.Name, s.Code, s.Address, s.Postcode, s.Latitude, s.Longitude, s.TimeZone, s.DepartmentID, s.UsualFixerID, db.Time(now), db.Time(now))
	return err
}

// ErrNotFound is the answer for an id that another company has, so that nobody learns that it exists.
var ErrNotFound = errors.New("there is no such site")

const siteColumns = `id, name, code, address, postcode, latitude, longitude, time_zone, coalesce(department_id, ''), coalesce(usual_fixer_id, '')`

func siteFields(s *model.Site) []any {
	return []any{&s.ID, &s.Name, &s.Code, &s.Address, &s.Postcode, &s.Latitude, &s.Longitude, &s.TimeZone, &s.DepartmentID, &s.UsualFixerID}
}

// ErrNoNewSite is for somebody whose access does not cover a site that is not there yet.
var ErrNoNewSite = errors.New("this person may not add a site")

// SaveSite adds a site that was made on a phone, and returns the one that is stored. Sending it again changes
// nothing. A name that another site has got meanwhile gets a number: the audits of the new site must not wait for
// somebody to choose another name. Whoever could add it when it was made can still send it for 30 days.
func SaveSite(ctx context.Context, tx *sql.Tx, who access.Person, s model.Site, now time.Time) (model.Site, error) {
	var owner string
	var stored model.Site
	err := tx.QueryRowContext(ctx, `SELECT company_id, `+siteColumns+` FROM sites WHERE id = ?`, s.ID).
		Scan(append([]any{&owner}, siteFields(&stored)...)...)
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return s, err
	}
	if !isNew && owner != who.CompanyID {
		return s, ErrNotFound
	}
	with := access.Thing{Site: s.ID, Department: stored.DepartmentID}
	if !who.Can(model.MayDoAudits, with) {
		before, was, err := access.Then(ctx, tx, who, with, db.Time(madeAt(s.ID, now)), now)
		switch {
		case err != nil:
			return s, err
		case before.Can(model.MayDoAudits, was):
		case isNew:
			return s, ErrNoNewSite
		default:
			return s, ErrNotFound
		}
	}
	if !isNew {
		return stored, nil
	}
	if s.Name, err = freeName(ctx, tx, who.CompanyID, s.Name); err != nil {
		return s, err
	}
	return s, AddSite(ctx, tx, who.CompanyID, s, now)
}

// madeAt is when the phone made an id. The ones of the app have the time in them.
func madeAt(id string, now time.Time) time.Time {
	made, err := uuid.Parse(id)
	if err != nil || made.Version() != 7 {
		return now
	}
	seconds, nanoseconds := made.Time().UnixTime()
	return time.Unix(seconds, nanoseconds)
}

func freeName(ctx context.Context, tx *sql.Tx, companyID, name string) (string, error) {
	for free, n := name, 2; ; free, n = fmt.Sprintf("%s (%d)", name, n), n+1 {
		var taken bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE company_id = ? AND name_key = fold(?) AND archived_at IS NULL)`, companyID, free).Scan(&taken)
		if err != nil || !taken {
			return free, err
		}
	}
}

const departmentColumns = `id, name, short_name, usual_start, usual_finish, coalesce(logo_id, ''), archived_at IS NOT NULL`

func departmentFields(d *model.Department) []any {
	return []any{&d.ID, &d.Name, &d.ShortName, &d.UsualStart, &d.UsualFinish, &d.LogoID, &d.Archived}
}

// Of returns the company as the reports of a department show it: with the name, the hours and the logo of the
// department, and the colour of the company. Without a department it is the company itself.
func Of(ctx context.Context, q db.Queryer, companyID, departmentID string) (model.Company, error) {
	company, err := Get(ctx, q, companyID)
	if err != nil || departmentID == "" {
		return company, err
	}
	var d model.Department
	if err := q.QueryRowContext(ctx, `SELECT `+departmentColumns+` FROM departments WHERE id = ? AND company_id = ?`, departmentID, companyID).
		Scan(departmentFields(&d)...); err != nil {
		return company, err
	}
	company.Name, company.ShortName, company.UsualStart, company.UsualFinish = d.Name, d.ShortName, d.UsualStart, d.UsualFinish
	if d.LogoID != "" {
		company.LogoID = d.LogoID
	}
	return company, nil
}

// Shown is an SQL condition for the departments d that somebody has a site in, or could have one in.
func Shown(who access.Person) (string, []any) {
	covered, args := who.Covered(`s.id`, ``)
	if covered == `true` {
		return covered, nil
	}
	whole, more := who.CoveredDepartment(`d.id`)
	return `(` + whole + ` OR EXISTS (SELECT 1 FROM sites s WHERE s.department_id = d.id AND ` + covered + `))`, append(more, args...)
}

// Departments returns the ones that somebody has to do with, by name: those in use, the archived ones that a site still
// belongs to, and the ones of these sites.
func Departments(ctx context.Context, q db.Queryer, who access.Person, siteIDs []string) ([]model.Department, error) {
	shown, args := Shown(who)
	rows, err := q.QueryContext(ctx,
		`SELECT `+departmentColumns+` FROM departments d
		 WHERE company_id = ? AND (archived_at IS NULL OR EXISTS (SELECT 1 FROM sites s WHERE s.department_id = d.id AND s.archived_at IS NULL))
		   AND (`+shown+` OR id IN (SELECT department_id FROM sites WHERE id IN (SELECT value FROM json_each(?)))) ORDER BY name_key, id`,
		append(append([]any{who.CompanyID}, args...), db.List(siteIDs))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	departments := []model.Department{}
	for rows.Next() {
		var d model.Department
		if err := rows.Scan(departmentFields(&d)...); err != nil {
			return nil, err
		}
		departments = append(departments, d)
	}
	return departments, rows.Err()
}

// Fixers returns the ones in use, by name. Somebody who has left the company is not one of them.
func Fixers(ctx context.Context, q db.Queryer, companyID string) ([]model.Fixer, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT f.id, coalesce(f.user_id, ''), coalesce(trim(u.first_name || ' ' || u.last_name), f.name) AS name, coalesce(u.email, f.email), coalesce(f.department_id, ''), f.is_default
		 FROM fixers f LEFT JOIN users u ON u.id = f.user_id
		 WHERE f.company_id = ? AND f.archived_at IS NULL AND u.disabled_at IS NULL ORDER BY fold(name), f.id`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fixers := []model.Fixer{}
	for rows.Next() {
		var f model.Fixer
		if err := rows.Scan(&f.ID, &f.UserID, &f.Name, &f.Email, &f.DepartmentID, &f.IsDefault); err != nil {
			return nil, err
		}
		fixers = append(fixers, f)
	}
	return fixers, rows.Err()
}

// Priorities returns the ones in use, the shortest time first. Those of one checklist are only for who works with it,
// or has it among these ones.
func Priorities(ctx context.Context, q db.Queryer, who access.Person, also []string) ([]model.PriorityOption, error) {
	covered, args := who.Worked(``, `checklist_id`)
	rows, err := q.QueryContext(ctx,
		`SELECT id, coalesce(standard, ''), coalesce(checklist_id, ''), name, coalesce(department_id, ''), due_in_days, colour, is_default
		 FROM priorities WHERE company_id = ? AND archived_at IS NULL AND (checklist_id IS NULL OR `+covered+` OR checklist_id IN (SELECT value FROM json_each(?)))
		 ORDER BY due_in_days, place, id`, append(append([]any{who.CompanyID}, args...), db.List(also))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	priorities := []model.PriorityOption{}
	for rows.Next() {
		var p model.PriorityOption
		if err := rows.Scan(&p.ID, &p.Standard, &p.ChecklistID, &p.Name, &p.DepartmentID, &p.DueInDays, &p.Colour, &p.IsDefault); err != nil {
			return nil, err
		}
		priorities = append(priorities, p)
	}
	return priorities, rows.Err()
}

// ExtraFields returns the ones in use. Those of one checklist are only for who works with it, or has it among these ones.
func ExtraFields(ctx context.Context, q db.Queryer, who access.Person, also []string) ([]model.ExtraField, error) {
	covered, args := who.Worked(``, `f.checklist_id`)
	rows, err := q.QueryContext(ctx,
		`SELECT f.id, f.version, coalesce(f.checklist_id, ''), coalesce(f.department_id, ''), f.name, w.label, w.type, w.choices, f.in_list, f.required
		 FROM extra_fields f JOIN extra_field_versions w ON w.field_id = f.id AND w.version = f.version
		 WHERE f.company_id = ? AND f.archived_at IS NULL AND (f.checklist_id IS NULL OR `+covered+` OR f.checklist_id IN (SELECT value FROM json_each(?)))
		 ORDER BY f.place, f.id`, append(append([]any{who.CompanyID}, args...), db.List(also))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fields := []model.ExtraField{}
	for rows.Next() {
		var f model.ExtraField
		var choices string
		if err := rows.Scan(&f.ID, &f.Version, &f.ChecklistID, &f.DepartmentID, &f.Name, &f.Label, &f.Type, &choices, &f.InList, &f.Required); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(choices), &f.Choices); err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}
	return fields, rows.Err()
}

// People returns everyone of the company who can be asked to do something, by name.
func People(ctx context.Context, q db.Queryer, companyID string) ([]model.Person, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, trim(first_name || ' ' || last_name) AS name, job_title, NOT `+access.Has(model.MayDoAudits, `u`)+` FROM users u
		 WHERE company_id = ? AND disabled_at IS NULL ORDER BY name COLLATE NOCASE, id`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []model.Person{}
	for rows.Next() {
		var p model.Person
		if err := rows.Scan(&p.ID, &p.Name, &p.JobTitle, &p.NoAudits); err != nil {
			return nil, err
		}
		people = append(people, p)
	}
	return people, rows.Err()
}

// Sites returns the sites in use that somebody works with, by name, and these ones, which are marked when they have no
// access to them.
func Sites(ctx context.Context, q db.Queryer, who access.Person, also []string) ([]model.Site, error) {
	covered, args := who.Worked(`id`, ``)
	rows, err := q.QueryContext(ctx,
		`SELECT `+siteColumns+`, NOT covered FROM (SELECT *, `+covered+` AS covered FROM sites WHERE company_id = ? AND archived_at IS NULL)
		 WHERE covered OR id IN (SELECT value FROM json_each(?)) ORDER BY name_key, id`, append(args, who.CompanyID, db.List(also))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sites := []model.Site{}
	for rows.Next() {
		var s model.Site
		if err := rows.Scan(append(siteFields(&s), &s.Elsewhere)...); err != nil {
			return nil, err
		}
		sites = append(sites, s)
	}
	return sites, rows.Err()
}

// SeesLogo says whether somebody may see a logo. The one of a department is only for who has to do with it, and seen is
// the condition for the audits a that they may see. One that nothing has now is on an old report, or about to be used: only who
// was shown its id can ask for it.
func SeesLogo(ctx context.Context, q db.Queryer, who access.Person, id, seen string, seenArgs []any) (bool, error) {
	shown, args := Shown(who)
	var sees bool
	err := q.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM companies WHERE id = ? AND logo_id = ?) OR NOT EXISTS (SELECT 1 FROM departments WHERE company_id = ? AND logo_id = ?)
		   OR EXISTS (SELECT 1 FROM departments d WHERE company_id = ? AND logo_id = ? AND (`+shown+`
		     OR EXISTS (SELECT 1 FROM sites s JOIN audits a ON a.site_id = s.id JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE s.department_id = d.id AND `+seen+`)))`,
		append(append([]any{who.CompanyID, id, who.CompanyID, id, who.CompanyID, id}, args...), seenArgs...)...).Scan(&sees)
	return sees, err
}

// Logo returns the picture of a logo of the company, with its type.
func Logo(ctx context.Context, q db.Queryer, companyID, id string) (kind string, content []byte, err error) {
	err = q.QueryRowContext(ctx, `SELECT type, content FROM logos WHERE id = ? AND company_id = ?`, id, companyID).Scan(&kind, &content)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return kind, content, err
}

// Today returns which day it is now at the sites of a company, by their time zone as it is stored. account is the zone
// for a site without one.
func Today(ctx context.Context, q db.Queryer, companyID string, now time.Time) (today map[string]string, account *time.Location, err error) {
	var stored string
	err = q.QueryRowContext(ctx, `SELECT time_zone FROM users WHERE company_id = ? AND is_owner = 1 ORDER BY created_at, id LIMIT 1`, companyID).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	account = ZoneOf(stored, time.UTC)
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT time_zone FROM sites WHERE company_id = ?`, companyID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	today = map[string]string{}
	for rows.Next() {
		if err := rows.Scan(&stored); err != nil {
			return nil, nil, err
		}
		today[stored] = now.In(ZoneOf(stored, account)).Format(time.DateOnly)
	}
	return today, account, rows.Err()
}

// ZoneOf returns the zone with this name, or the other one when there is none.
func ZoneOf(name string, otherwise *time.Location) *time.Location {
	if zone, err := time.LoadLocation(name); err == nil && name != "" {
		return zone
	}
	return otherwise
}
