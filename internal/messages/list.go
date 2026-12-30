package messages

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/validation"
)

// PageSize is how many messages the list shows at a time.
const PageSize = 50

// Filter says which messages a list has. State is "published", "drafts" or empty for both.
type Filter struct {
	Search, State string
	Page          int
}

// gets are the people who get a message at present.
const gets = `SELECT user_id FROM message_people WHERE message_id = m.id AND left_at IS NULL`

// counted are how many people get a message, who of them read and confirmed it on a day, and their time zones. Its
// argument is the day of today, for a daily one.
const counted = `, (SELECT count(*) FROM message_people WHERE message_id = m.id AND left_at IS NULL),
	(SELECT json_array(count(*), count(confirmed_at)) FROM message_reads WHERE message_id = m.id AND day = iif(m.frequency = 'once', m.start_on, max(m.start_on, min(m.end_on, ?))) AND user_id IN (` + gets + `)),
	(SELECT json_group_array(DISTINCT time_zone) FROM users WHERE id IN (` + gets + `))`

// List returns one page of the messages that match, the one that was changed last first.
func (s *Service) List(ctx context.Context, who access.Person, f Filter) (model.MessageList, error) {
	var out model.MessageList
	seen, args := Visible(who)
	where := `WHERE m.company_id = ? AND ` + seen
	args = append([]any{who.CompanyID}, args...)
	switch f.State {
	case "published":
		where += ` AND m.published_at IS NOT NULL`
	case "drafts":
		where += ` AND m.published_at IS NULL`
	}
	for _, word := range strings.Fields(f.Search) {
		where += ` AND instr(fold(m.title || char(10) || trim(a.first_name || ' ' || a.last_name)), fold(?)) > 0`
		args = append(args, word)
	}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT count(*)`+tables+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	zone, err := zone(ctx, tx, who.ID)
	if err != nil {
		return out, err
	}
	now := s.now()
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+counted+tables+where+` ORDER BY m.updated_at DESC, m.id LIMIT ? OFFSET ?`,
		slices.Concat([]any{now.In(zone).Format(time.DateOnly)}, args, []any{PageSize, max(f.Page, 0) * PageSize})...)
	out.Messages, err = scanAll(rows, err, func(rows *sql.Rows, r *model.MessageRow) error {
		var m message
		zones, err := readCounted(rows, &m, r)
		m.into(r, zones, now)
		return err
	})
	return out, err
}

func readCounted(rows *sql.Rows, m *message, r *model.MessageRow) ([]*time.Location, error) {
	var counts, zones string
	if err := read(rows, m, &r.People, &counts, &zones); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(counts), &[]any{&r.Read, &r.Confirmed}); err != nil {
		return nil, err
	}
	return readZones(zones)
}

func readZones(column string) ([]*time.Location, error) {
	var names []string
	err := json.Unmarshal([]byte(column), &names)
	zones := make([]*time.Location, len(names))
	for i, name := range names {
		zones[i] = zoneOf(name)
	}
	return zones, err
}

// zonesOf are the time zones of the people who get a message.
func zonesOf(ctx context.Context, q db.Queryer, id string) ([]*time.Location, error) {
	var column string
	if err := q.QueryRowContext(ctx, `SELECT json_group_array(DISTINCT u.time_zone) FROM message_people p JOIN users u ON u.id = p.user_id WHERE p.message_id = ? AND p.left_at IS NULL`, id).Scan(&column); err != nil {
		return nil, err
	}
	return readZones(column)
}

// into fills in what the list says of a message.
func (m message) into(r *model.MessageRow, zones []*time.Location, now time.Time) {
	r.ID, r.Title, r.Author, r.State, r.Frequency = m.id, m.Title, m.author, m.state(zones, now), m.Frequency
	r.StartOn, r.EndOn, r.StartTime, r.MustConfirm = m.StartOn, m.EndOn, m.StartTime, m.MustConfirm
}

// Get returns a message with who read it on one of its days. Without a day it is the one that the list counts.
func (s *Service) Get(ctx context.Context, who access.Person, id, day string) (model.MessageDetail, error) {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.MessageDetail{}, err
	}
	defer tx.Rollback()
	return s.of(ctx, tx, who, id, day)
}

func (s *Service) of(ctx context.Context, q db.Queryer, who access.Person, id, day string) (model.MessageDetail, error) {
	m, err := one(ctx, q, who, id)
	if err != nil {
		return model.MessageDetail{}, err
	}
	return s.detail(ctx, q, who, m, day)
}

// getter is somebody who gets a message, or did until they left.
type getter struct {
	model.MessagePerson
	email string
	zone  *time.Location
	// shows is the day of the message that they see at present, or empty.
	shows string
}

func (s *Service) detail(ctx context.Context, q db.Queryer, who access.Person, m message, day string) (model.MessageDetail, error) {
	out := model.MessageDetail{Details: m.MessageDetails, Rev: m.rev, PublishedAt: orNull(m.publishedAt), StoppedAt: orNull(m.stoppedAt), PlaceName: m.placeName,
		To: []model.NameChoice{}, Readers: []model.MessagePerson{}, Reminder: model.MessageReminder{People: []model.NameChoice{}}}
	zone, err := zone(ctx, q, who.ID)
	if err != nil {
		return out, err
	}
	now := s.now()
	if m.publishedAt == "" {
		m.into(&out.MessageRow, nil, now)
		out.Details.Chosen, err = s.stillThere(ctx, q, who, m)
		return out, err
	}
	if m.SendTo == model.MessageToSites {
		rows, err := q.QueryContext(ctx, `SELECT id, name FROM sites WHERE id IN (SELECT value FROM json_each(?)) ORDER BY name_key, id`, db.List(m.Chosen))
		if out.To, err = scanAll(rows, err, func(rows *sql.Rows, s *model.NameChoice) error { return rows.Scan(&s.ID, &s.Name) }); err != nil {
			return out, err
		}
	}
	out.Day = m.countedOn(zone, now)
	out.LastDay = out.Day
	if day != "" && day != out.Day {
		if m.Frequency == model.MessageOnce || !validation.ValidDate(day) || day < m.StartOn || day > m.EndOn {
			return out, audits.ErrNotFound
		}
		out.Day = day
	}
	people, err := s.getters(ctx, q, m, out.Day)
	if err != nil {
		return out, err
	}
	var zones []*time.Location
	for _, p := range people {
		if p.Left {
			if p.ReadAt != nil {
				out.Readers = append(out.Readers, p.MessagePerson)
			}
			continue
		}
		zones = append(zones, p.zone)
		if m.Frequency == model.MessageDaily && p.shows > out.LastDay {
			out.LastDay = p.shows
		}
		out.People++
		if p.ReadAt != nil {
			out.Read++
		}
		if p.ConfirmedAt != nil {
			out.Confirmed++
		}
		out.Readers = append(out.Readers, p.MessagePerson)
	}
	m.into(&out.MessageRow, zones, now)
	if m.stoppedAt == "" {
		out.Reminder, err = s.reminder(ctx, q, m)
	}
	return out, err
}

// stillThere leaves out of a draft whoever and whatever nobody can choose any more.
func (s *Service) stillThere(ctx context.Context, q db.Queryer, who access.Person, m message) ([]string, error) {
	c, err := crowdOf(ctx, q, who.CompanyID)
	if err != nil {
		return nil, err
	}
	sites := c.theirs(who, m.Place)
	known := names(c.belong(m.Place, sites))
	if m.SendTo == model.MessageToSites {
		known = namesOf(sites)
	}
	return slices.DeleteFunc(m.Chosen, func(id string) bool {
		return !slices.ContainsFunc(known, func(one model.NameChoice) bool { return one.ID == id })
	}), nil
}

// getters returns everybody that a message was written down for, by name, with what they did on one of its days.
func (s *Service) getters(ctx context.Context, q db.Queryer, m message, day string) ([]getter, error) {
	now := s.now()
	rows, err := q.QueryContext(ctx,
		`SELECT u.id, trim(u.first_name || ' ' || u.last_name) AS name, u.email, u.time_zone, p.left_at IS NOT NULL, r.read_at, r.confirmed_at FROM message_people p JOIN users u ON u.id = p.user_id
		 LEFT JOIN message_reads r ON r.message_id = p.message_id AND r.day = ? AND r.user_id = p.user_id WHERE p.message_id = ? ORDER BY fold(name), u.id`, day, m.id)
	return scanAll(rows, err, func(rows *sql.Rows, p *getter) error {
		var name string
		if err := rows.Scan(&p.ID, &p.Name, &p.email, &name, &p.Left, &p.ReadAt, &p.ConfirmedAt); err != nil {
			return err
		}
		p.zone = zoneOf(name)
		p.shows = DayOf(m.MessageDetails, p.zone, now)
		p.Begun = !now.Before(schedule.At(day, m.StartTime, p.zone))
		return nil
	})
}
