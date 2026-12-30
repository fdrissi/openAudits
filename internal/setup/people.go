package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/validation"
)

var (
	// ErrEdited is for somebody who saw a person, a role or a rule as it was before another person changed it.
	ErrEdited = errors.New("somebody changed this meanwhile")
	// ErrOwnAccess is for somebody who changes what they may do themselves.
	ErrOwnAccess = errors.New("nobody changes their own access")
	// ErrMore is for a person, a role or a rule with something that whoever asks does not have.
	ErrMore = errors.New("this gives more than whoever asks may do")
	// ErrOwner is for what only the owner does.
	ErrOwner = errors.New("only the owner may do this")
)

var managing = access.Needs{model.MayManagePeople}

const (
	peoplePerPage = 50
	maxPersonName = 100
	// moreThanMine is said in the form, where another choice helps.
	moreThanMine = "This gives more than you may do yourself. Choose less, or ask somebody who has all of it."
)

type PeopleFilter struct {
	Search   string
	Disabled bool
	Page     int
}

// person is somebody of the company with what they may do.
type person struct {
	model.PersonRow
	details model.PersonDetails
	column  string
	link    model.LinkMail
	// signsIn means that they have a password that they chose themselves.
	signsIn bool
}

// people loads some people of a company by name, and says who of them whoever asks may change.
func people(ctx context.Context, q db.Queryer, who access.Person, which string, args ...any) ([]person, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT u.id, u.first_name, u.last_name, u.email, u.job_title, u.short_name, coalesce(u.role_id, ''), coalesce(r.name, ''), u.time_zone, u.keeps_audits, u.needs_approval, u.is_owner, u.disabled_at IS NOT NULL,
		   u.rev, u.password_hash <> '' AND u.new_password = 0, EXISTS (SELECT 1 FROM fixers WHERE company_id = u.company_id AND user_id = u.id AND archived_at IS NULL), `+access.Column+`,
		   (SELECT json_group_array(tag_id) FROM user_tags WHERE user_id = u.id),
		   coalesce(m.kind, ''), coalesce(m.status, ''), coalesce(m.last_error, ''), coalesce(m.updated_at, '')
		 FROM users u LEFT JOIN roles r ON r.id = u.role_id
		 LEFT JOIN person_mails m ON m.rowid = (SELECT max(rowid) FROM person_mails WHERE user_id = u.id)
		 WHERE u.company_id = ? AND `+which+` ORDER BY fold(trim(u.first_name || ' ' || u.last_name)), u.id`, append([]any{who.CompanyID}, args...)...)
	list, err := scanAll(rows, err, func(rows *sql.Rows, p *person) error {
		d := &p.details
		var tags string
		if err := rows.Scan(&p.ID, &d.FirstName, &d.LastName, &d.Email, &d.JobTitle, &d.ShortName, &d.RoleID, &p.Role, &d.TimeZone, &d.KeepsAudits, &d.NeedsApproval, &p.Owner, &p.Disabled,
			&p.Rev, &p.signsIn, &d.Fixer, &p.column, &tags, &p.link.Kind, &p.link.Status, &p.link.Reason, &p.link.At); err != nil {
			return err
		}
		return json.Unmarshal([]byte(tags), &d.TagIDs)
	})
	if err != nil {
		return nil, err
	}
	within, err := within(ctx, q, who, list)
	if err != nil {
		return nil, err
	}
	for i := range list {
		p := &list[i]
		p.Name, p.JobTitle, p.Me = strings.TrimSpace(p.details.FirstName+" "+p.details.LastName), p.details.JobTitle, p.ID == who.ID
		var has model.Access
		if err := json.Unmarshal([]byte(p.column), &has); err != nil {
			return nil, err
		}
		p.details.Parts, p.details.SiteIDs, p.details.ChecklistIDs = orNone(has.Parts), orNone(has.SiteIDs), orNone(has.ChecklistIDs)
		p.Yours = who.IsOwner() || within[p.column] && !p.Me
		if !p.Yours {
			p.Rev = 0
			continue
		}
		p.Details = &p.details
		if p.link.Kind != "" {
			p.Link = &p.link
		}
	}
	return list, nil
}

func orNone[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// within says for what people have whether all of it is there for whoever asks. Many people have the same.
func within(ctx context.Context, q db.Queryer, who access.Person, list []person) (map[string]bool, error) {
	var columns []string
	var these []access.Access
	out := map[string]bool{}
	for _, p := range list {
		if _, known := out[p.column]; known {
			continue
		}
		has, err := access.Read(p.column)
		if err != nil {
			return nil, err
		}
		out[p.column], columns, these = false, append(columns, p.column), append(these, has)
	}
	all, err := access.AllWithin(ctx, q, who.Access, these)
	for i, column := range columns {
		out[column] = all[i]
	}
	return out, err
}

// People returns one page of the people that match. An email finds somebody only for who may change them.
func (s *Service) People(ctx context.Context, who access.Person, f PeopleFilter) (model.PeopleList, error) {
	which := `u.disabled_at IS NULL`
	if f.Disabled {
		which = `u.disabled_at IS NOT NULL`
	}
	list, err := people(ctx, s.db.Read, who, which)
	out := model.PeopleList{People: []model.PersonRow{}}
	words := strings.ToLower(oneLine(f.Search))
	first := max(f.Page, 0) * peoplePerPage
	for _, p := range list {
		if !strings.Contains(strings.ToLower(p.Name), words) && !strings.Contains(strings.ToLower(p.JobTitle), words) && !(p.Yours && strings.Contains(p.details.Email, words)) {
			continue
		}
		if out.Total >= first && out.Total < first+peoplePerPage {
			out.People = append(out.People, p.PersonRow)
		}
		out.Total++
	}
	return out, err
}

// onePerson returns a person. It is ErrNotFound for somebody of another company.
func onePerson(ctx context.Context, q db.Queryer, who access.Person, id string) (person, error) {
	list, err := people(ctx, q, who, `u.id = ?`, id)
	if err != nil {
		return person{}, err
	}
	if len(list) == 0 {
		return person{}, audits.ErrNotFound
	}
	return list[0], nil
}

// theirs returns a person that whoever asks may change, or says why they may not.
func theirs(ctx context.Context, q db.Queryer, who access.Person, id string) (person, error) {
	p, err := onePerson(ctx, q, who, id)
	switch {
	case err != nil:
		return p, err
	case p.Yours:
		return p, nil
	case p.Me:
		return p, ErrOwnAccess
	}
	return p, ErrMore
}

// changes says whether a change was made already, and is only sent again. Another one that came first is ErrEdited.
func changes(now, next int, sent func() (bool, error)) (bool, error) {
	if next == now+1 {
		return false, nil
	}
	if next == now {
		if same, err := sent(); same || err != nil {
			return same, err
		}
	}
	return false, ErrEdited
}

// changeAccess does work that can change what the users u of a condition may do. Whoever asks needs all that these
// people had before and have after it, and is not one of them. field is where the form says that it became too much.
func (s *Service) changeAccess(ctx context.Context, tx *sql.Tx, who access.Person, field, which string, args []any, work func() error) error {
	all, err := access.Change(ctx, tx, s.now(), which, args, work)
	if err != nil {
		return err
	}
	if !who.IsOwner() {
		before, after := []access.Access{}, []access.Access{}
		for _, one := range all {
			if one.ID == who.ID {
				return ErrOwnAccess
			}
			before, after = append(before, one.Before), append(after, one.After)
		}
		if had, err := access.AllWithin(ctx, tx, who.Access, before); err != nil {
			return err
		} else if slices.Contains(had, false) {
			return ErrMore
		}
		if have, err := access.AllWithin(ctx, tx, who.Access, after); err != nil {
			return err
		} else if slices.Contains(have, false) {
			return refuse(field, moreThanMine)
		}
	}
	return s.accessChanged(ctx, tx, who.CompanyID)
}

// accessChanged looks after the work of people who may not do it any more. It belongs to every change of what somebody
// may do.
func (s *Service) accessChanged(ctx context.Context, tx *sql.Tx, companyID string) error {
	if err := s.plans.GiveBack(ctx, tx, companyID); err != nil {
		return err
	}
	return s.askAgain(ctx, tx, companyID)
}

// askAgain finds somebody else to approve what waits for a person who may not approve it any more. A site that is in
// another department can do that too.
func (s *Service) askAgain(ctx context.Context, tx *sql.Tx, companyID string) error {
	if err := audits.AskAgain(ctx, tx, companyID, s.now()); err != nil {
		return err
	}
	if err := actions.AskAgain(ctx, tx, companyID, s.now()); err != nil {
		return err
	}
	return messages.Settle(ctx, tx, companyID, s.now())
}

// SavePerson adds a person or changes one.
func (s *Service) SavePerson(ctx context.Context, who access.Person, id string, in model.SavePerson) (model.PersonRow, error) {
	d := &in.PersonDetails
	d.FirstName, d.LastName, d.JobTitle, d.ShortName, d.Email = oneLine(d.FirstName), oneLine(d.LastName), oneLine(d.JobTitle), oneLine(d.ShortName), auth.CleanEmail(d.Email)
	if d.ShortName == "" {
		d.ShortName = auth.Initials(d.FirstName, d.LastName)
	}
	d.Parts, d.SiteIDs, d.ChecklistIDs, d.TagIDs = unique(d.Parts), unique(d.SiteIDs), unique(d.ChecklistIDs), unique(d.TagIDs)
	r := &audits.Refusal{}
	checkPerson(r, d)
	hash, err := s.givenPassword(ctx, r, who, in)
	if err != nil {
		return model.PersonRow{}, err
	}
	var out person
	err = access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		isNew, err := free(ctx, tx, who.CompanyID, "users", id)
		if err != nil {
			return err
		}
		var before person
		if !isNew {
			if before, err = theirs(ctx, tx, who, id); err != nil {
				return err
			}
			again, err := changes(before.Rev, in.Rev, func() (bool, error) { return s.samePerson(ctx, tx, before, in) })
			if again || err != nil {
				out = before
				return err
			}
		} else if in.Rev != 1 {
			return audits.ErrNotFound
		}
		if before.Owner {
			d.RoleID, d.KeepsAudits, d.NeedsApproval, d.Parts, d.SiteIDs, d.ChecklistIDs = "", false, false, []model.Part{}, []string{}, []string{}
			if in.Password != "" {
				r.Add("password", "Change your own password in Settings.")
			}
		} else if err := checkRole(ctx, tx, r, who, d, before.details); err != nil {
			return err
		}
		if err := checkTags(ctx, tx, r, who.CompanyID, model.TagUsePeople, d.TagIDs, before.details.TagIDs); err != nil {
			return err
		}
		if isNew && in.Password == "" && !in.Welcome {
			r.Add("password", "Type a password, or send the welcome email so that they choose one.")
		}
		if err := checkFree(ctx, tx, r, id, d.Email); err != nil {
			return err
		}
		if err := result(r); err != nil {
			return err
		}
		if err := s.changeAccess(ctx, tx, who, "roleId", `u.id = ?`, []any{id}, func() error { return s.writePerson(ctx, tx, who, id, in, before, hash) }); err != nil {
			return err
		}
		out, err = onePerson(ctx, tx, who, id)
		return err
	})
	return out.PersonRow, err
}

// checkPerson looks at what has nothing to do with anybody else.
func checkPerson(r *audits.Refusal, d *model.PersonDetails) {
	if d.FirstName == "" {
		r.Add("firstName", "Type a first name.")
	}
	checkLength(r, "firstName", d.FirstName, maxPersonName)
	checkLength(r, "lastName", d.LastName, maxPersonName)
	if auth.CheckEmail(d.Email) != nil || !validation.ValidAddress(d.Email) {
		r.Add("email", "Type an email address, such as name@company.com.")
	}
	checkLength(r, "jobTitle", d.JobTitle, maxPersonName)
	checkLength(r, "shortName", d.ShortName, maxShort)
	if !validation.ValidTimeZone(d.TimeZone) {
		r.Add("timeZone", "Choose a time zone from the list.")
	}
	if slices.ContainsFunc(d.Parts, func(p model.Part) bool { return !slices.Contains(model.Parts, p) }) {
		r.Add("parts", "Choose from the list.")
	}
}

// givenPassword checks the password that somebody chose for this person, and returns what is kept of it.
func (s *Service) givenPassword(ctx context.Context, r *audits.Refusal, who access.Person, in model.SavePerson) (string, error) {
	if in.Password == "" {
		return "", nil
	}
	company, err := companies.Get(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return "", err
	}
	if err := auth.CheckNewPassword(in.Password, in.FirstName, in.LastName, in.Email, company.Name); err != nil {
		r.Add("password", Sentence(err))
		return "", nil
	}
	return auth.HashPassword(ctx, in.Password)
}

// checkRole looks for the role, the sites and the checklists of a person. What they had before can stay.
func checkRole(ctx context.Context, tx *sql.Tx, r *audits.Refusal, who access.Person, d *model.PersonDetails, before model.PersonDetails) error {
	if d.RoleID == "" {
		r.Add("roleId", "Choose a role.")
	} else if ok, err := usable(ctx, tx, "roles", who.CompanyID, d.RoleID, before.RoleID); err != nil {
		return err
	} else if !ok {
		r.Add("roleId", "Choose a role from the list.")
	}
	return checkPlaces(ctx, tx, r, who, model.AccessRule{SiteIDs: d.SiteIDs, ChecklistIDs: d.ChecklistIDs}, model.AccessRule{SiteIDs: before.SiteIDs, ChecklistIDs: before.ChecklistIDs})
}

// checkPlaces looks for places that whoever asks does not have access to, that do not exist, or that are archived. The
// ones that were picked before can stay.
func checkPlaces(ctx context.Context, tx *sql.Tx, r *audits.Refusal, who access.Person, now, before model.AccessRule) error {
	sites, siteArgs := who.Covered(`id`, ``)
	checklists, checklistArgs := who.Covered(``, `id`)
	departments, departmentArgs := who.CoveredDepartment(`id`)
	for _, one := range []struct {
		field, table, covered string
		args                  []any
		ids, before           []string
	}{
		{"departmentIds", "departments", departments, departmentArgs, now.DepartmentIDs, before.DepartmentIDs},
		{"siteIds", "sites", sites, siteArgs, now.SiteIDs, before.SiteIDs},
		{"checklistIds", "checklists", checklists, checklistArgs, now.ChecklistIDs, before.ChecklistIDs},
	} {
		if len(one.ids) == 0 {
			continue
		}
		wrong, err := has(ctx, tx, `SELECT 1 FROM json_each(?) j WHERE j.value NOT IN (SELECT value FROM json_each(?))
			AND j.value NOT IN (SELECT id FROM `+one.table+` WHERE company_id = ? AND archived_at IS NULL AND `+one.covered+`)`,
			append([]any{db.List(one.ids), db.List(one.before), who.CompanyID}, one.args...)...)
		if err != nil {
			return err
		}
		if wrong {
			r.Add(one.field, "Choose from the list.")
		}
	}
	return nil
}

// checkFree looks for somebody else with this email. It is what people sign in with, so the whole app has each of them once.
func checkFree(ctx context.Context, tx *sql.Tx, r *audits.Refusal, id, email string) error {
	taken, err := has(ctx, tx, `SELECT 1 FROM users WHERE email = ? AND id <> ?`, email, id)
	if taken {
		r.Add("email", "Somebody signs in with this email already. Each person needs their own. Look under Disabled too.")
	}
	return err
}

// samePerson says whether a person is already as a form wants them.
func (s *Service) samePerson(ctx context.Context, tx *sql.Tx, now person, in model.SavePerson) (bool, error) {
	if now.Owner {
		now.details.RoleID, now.details.KeepsAudits, now.details.NeedsApproval, now.details.Parts, now.details.SiteIDs, now.details.ChecklistIDs = in.RoleID, in.KeepsAudits, in.NeedsApproval, in.Parts, in.SiteIDs, in.ChecklistIDs
	}
	a, b := now.details, in.PersonDetails
	for _, lists := range [][2]*[]string{{&a.SiteIDs, &b.SiteIDs}, {&a.ChecklistIDs, &b.ChecklistIDs}, {&a.TagIDs, &b.TagIDs}} {
		for _, list := range lists {
			*list = slices.Sorted(slices.Values(*list))
		}
	}
	a.Parts, b.Parts = slices.Sorted(slices.Values(a.Parts)), slices.Sorted(slices.Values(b.Parts))
	if !reflect.DeepEqual(a, b) || in.Password == "" {
		return reflect.DeepEqual(a, b), nil
	}
	var hash string
	if err := tx.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, now.ID).Scan(&hash); err != nil {
		return false, err
	}
	return auth.CheckPassword(ctx, in.Password, hash)
}

func (s *Service) writePerson(ctx context.Context, tx *sql.Tx, who access.Person, id string, in model.SavePerson, before person, hash string) error {
	now, d := s.now(), in.PersonDetails
	uses := func(part model.Part) bool { return before.Owner || slices.Contains(d.Parts, part) }
	_, err := tx.ExecContext(ctx,
		`INSERT INTO users (id, company_id, email, first_name, last_name, job_title, short_name, time_zone, role_id, uses_app, uses_web, uses_results, keeps_audits, needs_approval, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, nullif(?, ''), ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET email = excluded.email, first_name = excluded.first_name, last_name = excluded.last_name, job_title = excluded.job_title, short_name = excluded.short_name,
		   time_zone = excluded.time_zone, role_id = excluded.role_id, uses_app = excluded.uses_app, uses_web = excluded.uses_web, uses_results = excluded.uses_results, keeps_audits = excluded.keeps_audits, needs_approval = excluded.needs_approval,
		   rev = rev + 1, updated_at = excluded.updated_at`,
		id, who.CompanyID, d.Email, d.FirstName, d.LastName, d.JobTitle, d.ShortName, d.TimeZone, d.RoleID, uses(model.PartApp), uses(model.PartWeb), uses(model.PartResults), d.KeepsAudits, d.NeedsApproval, db.Time(now), db.Time(now))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_places WHERE user_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_places (user_id, site_id, checklist_id) SELECT ?1, value, NULL FROM json_each(?2) UNION ALL SELECT ?1, NULL, value FROM json_each(?3)`,
		id, db.List(d.SiteIDs), db.List(d.ChecklistIDs)); err != nil {
		return err
	}
	if err := setTags(ctx, tx, who.CompanyID, model.TagUsePeople, id, d.TagIDs); err != nil {
		return err
	}
	if before.ID != "" && before.details.Email != d.Email {
		// A link went to the email from before.
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_links WHERE user_id = ?`, id); err != nil {
			return err
		}
	}
	if hash != "" {
		if err := auth.SetPassword(ctx, tx, id, hash, true, "", now); err != nil {
			return err
		}
	}
	if before.ID == "" && in.Welcome {
		if err := auth.SendLink(ctx, tx, uuid.Must(uuid.NewV7()).String(), model.LinkKindWelcome, id, d.Email, now); err != nil {
			return err
		}
	}
	return s.personIsFixer(ctx, tx, who, id, d.Email, d.Fixer)
}

// SendPersonLink sends a person a new link to choose a password. mailID comes from the browser, so that asking twice is
// one email.
func (s *Service) SendPersonLink(ctx context.Context, who access.Person, id, mailID string) (model.PersonRow, error) {
	var out person
	err := access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		p, err := theirs(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !audits.ValidID(mailID) {
			return audits.ErrNotFound
		}
		if p.Me {
			return ErrOwnAccess
		}
		if p.Disabled {
			return refuse("email", "This person is disabled. Enable them first.")
		}
		if other, err := has(ctx, tx, `SELECT 1 FROM person_mails WHERE id = ? AND user_id IS NOT ?`, mailID, id); err != nil {
			return err
		} else if other {
			return audits.ErrNotFound
		}
		kind := model.LinkKindForgotten
		if !p.signsIn {
			kind = model.LinkKindWelcome
		}
		if err := auth.SendLink(ctx, tx, mailID, kind, id, p.details.Email, s.now()); err != nil {
			return err
		}
		out, err = onePerson(ctx, tx, who, id)
		return err
	})
	return out.PersonRow, err
}

// OpenWork says what somebody still has, before they are disabled.
func (s *Service) OpenWork(ctx context.Context, who access.Person, id string) (model.OpenWork, error) {
	var out model.OpenWork
	if _, err := theirs(ctx, s.db.Read, who, id); err != nil {
		return out, err
	}
	var err error
	if out.Audits, err = schedule.OnlyFor(ctx, s.db.Read, who, id, s.now()); err != nil {
		return out, err
	}
	covered, args := who.Covered(`a.site_id`, `(SELECT checklist_id FROM checklist_versions WHERE id = a.checklist_version_id)`)
	if err := s.db.Read.QueryRowContext(ctx,
		`SELECT count(*) FROM actions d JOIN audits a ON a.id = d.audit_id WHERE d.company_id = ? AND d.fixer_user_id = ? AND d.status <> 'closed' AND d.given_at IS NOT NULL AND d.archived_at IS NULL AND `+covered,
		append([]any{who.CompanyID, id}, args...)...).Scan(&out.Actions); err != nil {
		return out, err
	}
	sites, places := who.Covered(`s.id`, ``)
	out.Sites, err = some(ctx, s.db.Read, `s.name FROM sites s JOIN fixers f ON f.id = s.usual_fixer_id WHERE s.company_id = ? AND f.user_id = ? AND s.archived_at IS NULL AND `+sites+` ORDER BY s.name_key`,
		append([]any{who.CompanyID, id}, places...)...)
	return out, err
}

// DisablePerson ends all access of a person, or gives it back. What they did stays, and so do their actions.
func (s *Service) DisablePerson(ctx context.Context, who access.Person, id string, in model.DisablePerson) (model.PersonRow, error) {
	var out person
	err := access.Tx(ctx, s.db, who, managing, func(tx *sql.Tx, who access.Person) error {
		before, err := theirs(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if before.Me {
			return ErrOwnAccess
		}
		out = before
		if again, err := changes(before.Rev, in.Rev, func() (bool, error) { return before.Disabled == in.Disabled, nil }); again || err != nil {
			return err
		}
		if err := s.changeAccess(ctx, tx, who, "roleId", `u.id = ?`, []any{id}, func() error {
			now := db.Time(s.now())
			if _, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = iif(?, coalesce(disabled_at, ?), NULL), rev = rev + 1, updated_at = ? WHERE id = ?`, in.Disabled, now, now, id); err != nil {
				return err
			}
			return auth.EndAccess(ctx, tx, id, "")
		}); err != nil {
			return err
		}
		out, err = onePerson(ctx, tx, who, id)
		return err
	})
	return out.PersonRow, err
}

// HandOver makes another person the owner. Whoever was it until now gets the first role for admins. Their password was
// checked before this: hash is the one it fits, and token that of their session.
func (s *Service) HandOver(ctx context.Context, who access.Person, id, hash, token string) error {
	return access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		if err := auth.StillIn(ctx, tx, who.ID, hash, token); err != nil {
			return err
		}
		if !who.IsOwner() {
			return ErrOwner
		}
		next, err := onePerson(ctx, tx, who, id)
		if err != nil {
			return err
		}
		switch {
		case next.Me:
			return refuse("personId", "You are the owner already.")
		case next.Disabled || !next.signsIn:
			return refuse("personId", "This person cannot sign in yet. They have to choose their own password first.")
		}
		var role string
		err = tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE company_id = ? AND type = 'admin' AND archived_at IS NULL ORDER BY id LIMIT 1`, who.CompanyID).Scan(&role)
		if errors.Is(err, sql.ErrNoRows) {
			return refuse("personId", "You get a role of the type Admin with this, and there is none. Add one under Roles first.")
		}
		if err != nil {
			return err
		}
		_, err = access.Change(ctx, tx, s.now(), `u.id IN (?, ?)`, []any{who.ID, id}, func() error {
			now := db.Time(s.now())
			if _, err := tx.ExecContext(ctx, `DELETE FROM user_places WHERE user_id IN (?, ?)`, who.ID, id); err != nil {
				return err
			}
			for _, one := range []struct {
				id, role string
				owner    bool
			}{{who.ID, role, false}, {id, "", true}} {
				if _, err := tx.ExecContext(ctx, `UPDATE users SET is_owner = ?, role_id = nullif(?, ''), uses_app = 1, uses_web = 1, uses_results = 1, keeps_audits = 0, needs_approval = 0, rev = rev + 1, updated_at = ? WHERE id = ?`,
					one.owner, one.role, now, one.id); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM password_links WHERE user_id IN (?, ?)`, who.ID, id)
			return err
		})
		if err != nil {
			return err
		}
		return s.accessChanged(ctx, tx, who.CompanyID)
	})
}

// Sentence writes an error for a person to read as a sentence.
func Sentence(err error) string {
	text := err.Error()
	first, size := utf8.DecodeRuneInString(text)
	return strings.ToUpper(string(first)) + text[size:] + "."
}
