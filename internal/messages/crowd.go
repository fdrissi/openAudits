package messages

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// reader is somebody who can get a message.
type reader struct {
	id, name string
	access.Access
	// works means that they may do something at all. The places of somebody who may not say nothing.
	works bool
}

type site struct{ id, name, department string }

func (r reader) runs(s site) bool {
	return r.works && r.Covers(access.Thing{Site: s.id, Department: s.department})
}

// crowd is everybody of a company who is not disabled, and its sites that are in use, both by name.
type crowd struct {
	people []reader
	sites  []site
}

func crowdOf(ctx context.Context, q db.Queryer, companyID string) (c crowd, err error) {
	rows, err := q.QueryContext(ctx, `SELECT u.id, trim(u.first_name || ' ' || u.last_name) AS name, `+access.Column+` FROM users u WHERE u.company_id = ? AND u.disabled_at IS NULL ORDER BY fold(name), u.id`, companyID)
	c.people, err = scanAll(rows, err, func(rows *sql.Rows, r *reader) error {
		var column string
		if err := rows.Scan(&r.id, &r.name, &column); err != nil {
			return err
		}
		var err error
		r.Access, err = access.Read(column)
		r.works = slices.ContainsFunc(model.Permissions, r.May)
		return err
	})
	if err != nil {
		return c, err
	}
	rows, err = q.QueryContext(ctx, `SELECT id, name, coalesce(department_id, '') FROM sites WHERE company_id = ? AND archived_at IS NULL ORDER BY name_key, id`, companyID)
	c.sites, err = scanAll(rows, err, func(rows *sql.Rows, s *site) error { return rows.Scan(&s.id, &s.name, &s.department) })
	return c, err
}

// in are the sites of a place.
func (c crowd) in(place string) []site {
	var list []site
	for _, s := range c.sites {
		if place == model.MessageForAll || place != "" && place == s.department || place == model.MessageForNone && s.department == "" {
			list = append(list, s)
		}
	}
	return list
}

// covering are the people who have something to do with one of these sites.
func (c crowd) covering(sites []site) []reader {
	var list []reader
	for _, r := range c.people {
		if slices.ContainsFunc(sites, r.runs) {
			list = append(list, r)
		}
	}
	return list
}

// belong are the people that a message to a place can be for: with the whole company that is everybody.
func (c crowd) belong(place string, sites []site) []reader {
	if place == model.MessageForAll {
		return c.people
	}
	return c.covering(sites)
}

// running returns the people who run these sites, and which of the sites nobody runs. Those are the usual auditor of a
// site, and everybody whose access names it one by one.
func (c crowd) running(ctx context.Context, q db.Queryer, sites []site) (people []reader, nobody []site, err error) {
	ids := make([]string, len(sites))
	for i, s := range sites {
		ids[i] = s.id
	}
	rows, err := q.QueryContext(ctx,
		`SELECT value, coalesce((SELECT a.auditor_id FROM audits a WHERE a.site_id = value AND a.status = 'finished' AND a.archived_at IS NULL GROUP BY a.auditor_id ORDER BY count(*) DESC, max(a.audit_date) DESC, a.auditor_id LIMIT 1), '')
		 FROM json_each(?)`, db.List(ids))
	usual := map[string]string{}
	if _, err := scanAll(rows, err, func(rows *sql.Rows, _ *struct{}) error {
		var site, auditor string
		err := rows.Scan(&site, &auditor)
		usual[site] = auditor
		return err
	}); err != nil {
		return nil, nil, err
	}
	run := map[string]bool{}
	for _, r := range c.people {
		named := r.Sites()
		for _, s := range sites {
			if (usual[s.id] == r.id || slices.Contains(named, s.id)) && r.runs(s) {
				run[s.id] = true
				if len(people) == 0 || people[len(people)-1].id != r.id {
					people = append(people, r)
				}
			}
		}
	}
	for _, s := range sites {
		if !run[s.id] {
			nobody = append(nobody, s)
		}
	}
	return people, nobody, nil
}

// theirs are the sites of a place that somebody has access to.
func (c crowd) theirs(who access.Person, place string) []site {
	return slices.DeleteFunc(c.in(place), func(s site) bool {
		return !who.Covers(access.Thing{Site: s.id, Department: s.department})
	})
}

// places are the parts of the company that somebody can write to.
func (c crowd) places(ctx context.Context, q db.Queryer, who access.Person) ([]model.NameChoice, error) {
	out := []model.NameChoice{}
	everywhere := who.May(model.MayEverywhere)
	if everywhere {
		out = append(out, model.NameChoice{ID: model.MessageForAll, Name: "All companies"})
	}
	rows, err := q.QueryContext(ctx, `SELECT id, name FROM departments WHERE company_id = ? AND archived_at IS NULL ORDER BY name_key, id`, who.CompanyID)
	departments, err := scanAll(rows, err, func(rows *sql.Rows, d *model.NameChoice) error { return rows.Scan(&d.ID, &d.Name) })
	if err != nil {
		return nil, err
	}
	for _, d := range departments {
		if len(c.theirs(who, d.ID)) > 0 {
			out = append(out, d)
		}
	}
	if (len(departments) > 0 || !everywhere) && len(c.theirs(who, model.MessageForNone)) > 0 {
		out = append(out, model.NameChoice{ID: model.MessageForNone, Name: "Sites without a department"})
	}
	return out, nil
}

// has says whether somebody can write to a place.
func (c crowd) has(ctx context.Context, q db.Queryer, who access.Person, place string) (bool, error) {
	places, err := c.places(ctx, q, who)
	return slices.ContainsFunc(places, func(p model.NameChoice) bool { return p.ID == place }), err
}

// goesTo returns who gets a message to these people or sites of a place. ok is false when one of them is not there to
// choose.
func (c crowd) goesTo(ctx context.Context, q db.Queryer, who access.Person, ask model.MessageAsk) (people []reader, nobody []site, ok bool, err error) {
	ask.Chosen = slices.Compact(slices.Sorted(slices.Values(ask.Chosen)))
	sites := c.theirs(who, ask.Place)
	chosen := func(id string) bool { return slices.Contains(ask.Chosen, id) }
	if ask.SendTo == model.MessageToSites {
		sites = slices.DeleteFunc(sites, func(s site) bool { return !chosen(s.id) })
		people, nobody, err = c.running(ctx, q, sites)
		return people, nobody, len(sites) == len(ask.Chosen), err
	}
	for _, r := range c.belong(ask.Place, sites) {
		if chosen(r.id) {
			people = append(people, r)
		}
	}
	return people, nil, len(people) == len(ask.Chosen), nil
}

// Choices returns the parts of the company that somebody can write to.
func (s *Service) Choices(ctx context.Context, who access.Person) (model.MessageChoices, error) {
	c, err := crowdOf(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return model.MessageChoices{}, err
	}
	places, err := c.places(ctx, s.db.Read, who)
	return model.MessageChoices{Places: places}, err
}

// Place returns the people and the sites to choose from in one of them.
func (s *Service) Place(ctx context.Context, who access.Person, place string) (model.MessagePlace, error) {
	out := model.MessagePlace{People: []model.NameChoice{}, Sites: []model.NameChoice{}}
	c, err := crowdOf(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return out, err
	}
	if ok, err := c.has(ctx, s.db.Read, who, place); err != nil || !ok {
		return out, orNotFound(err)
	}
	sites := c.theirs(who, place)
	out.Sites, out.People = append(out.Sites, namesOf(sites)...), append(out.People, names(c.belong(place, sites))...)
	return out, nil
}

// GoesTo says who would get a message to these people or sites, for the form to show before it is published.
func (s *Service) GoesTo(ctx context.Context, who access.Person, ask model.MessageAsk) (model.MessageGoesTo, error) {
	var out model.MessageGoesTo
	c, err := crowdOf(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return out, err
	}
	if ok, err := c.has(ctx, s.db.Read, who, ask.Place); err != nil || !ok {
		return out, orNotFound(err)
	}
	// Somebody who was disabled since the form was opened is only left out here. Saving says so.
	people, nobody, _, err := c.goesTo(ctx, s.db.Read, who, ask)
	out.People, out.Nobody = names(people), namesOf(nobody)
	return out, err
}

func orNotFound(err error) error {
	if err == nil {
		return audits.ErrNotFound
	}
	return err
}

func names(people []reader) []model.NameChoice {
	out := make([]model.NameChoice, len(people))
	for i, r := range people {
		out[i] = model.NameChoice{ID: r.id, Name: r.name}
	}
	return out
}

func namesOf(sites []site) []model.NameChoice {
	out := make([]model.NameChoice, len(sites))
	for i, s := range sites {
		out[i] = model.NameChoice{ID: s.id, Name: s.name}
	}
	return out
}

// settling is one change of who gets a message: they are new, they do not get it any more, or they do again.
type settling struct {
	message, person string
	left            bool
}

// Settle looks again at who gets the messages of a company that have not ended, after a change of what people may do, of
// the sites, or of who usually audits there. A message to people goes to those who were chosen, as long as they have to
// do with its place. One to sites also reaches whoever runs them from now on.
func Settle(ctx context.Context, tx *sql.Tx, companyID string, now time.Time) error {
	changes, err := unsettled(ctx, tx, companyID, now)
	for _, one := range changes {
		if err != nil {
			break
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO message_people (message_id, user_id, added_at, left_at) VALUES (?1, ?2, ?3, iif(?4, ?3, NULL)) ON CONFLICT DO UPDATE SET left_at = excluded.left_at`,
			one.message, one.person, db.Time(now), one.left)
	}
	return err
}

func unsettled(ctx context.Context, q db.Queryer, companyID string, now time.Time) ([]settling, error) {
	// Somewhere it can still be the day before.
	rows, err := q.QueryContext(ctx, `SELECT `+columns+`, (SELECT json_group_object(user_id, json(iif(left_at IS NULL, 'true', 'false'))) FROM message_people WHERE message_id = m.id)`+tables+
		`WHERE m.company_id = ? AND m.published_at IS NOT NULL AND m.stopped_at IS NULL AND m.end_on >= ?`, companyID, now.UTC().AddDate(0, 0, -1).Format(time.DateOnly))
	type running struct {
		message
		gets string
	}
	list, err := scanAll(rows, err, func(rows *sql.Rows, r *running) error { return read(rows, &r.message, &r.gets) })
	if err != nil || len(list) == 0 {
		return nil, err
	}
	c, err := crowdOf(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	var changes []settling
	for _, m := range list {
		sites := c.in(m.Place)
		var stay, reached []reader
		if m.SendTo == model.MessageToSites {
			sites = slices.DeleteFunc(sites, func(s site) bool { return !slices.Contains(m.Chosen, s.id) })
			if reached, _, err = c.running(ctx, q, sites); err != nil {
				return nil, err
			}
			stay = c.covering(sites)
		} else {
			stay = c.belong(m.Place, sites)
		}
		gets, err := readGets(m.gets)
		if err != nil {
			return nil, err
		}
		stays := map[string]bool{}
		for _, r := range stay {
			stays[r.id] = true
		}
		for id, now := range gets {
			if now != stays[id] {
				changes = append(changes, settling{m.id, id, now})
			}
		}
		for _, r := range reached {
			if _, there := gets[r.id]; !there {
				changes = append(changes, settling{m.id, r.id, false})
			}
		}
	}
	return changes, nil
}
