// Package messages holds what is told to people in the app: who writes it, who gets it and on which days, and who read
// and confirmed it.
package messages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
)

var (
	// ErrEdited is for somebody who saw a draft as it was before another person changed it.
	ErrEdited = errors.New("somebody changed this message meanwhile")
	// ErrPublished is for a change of the words that people have confirmed already.
	ErrPublished = errors.New("this message is published")
	// ErrDraft is for something that only a published message has.
	ErrDraft = errors.New("this message is not published")
)

var writing = access.Needs{model.MayManagePeople}

type Service struct {
	db  *db.DB
	now func() time.Time
}

func New(database *db.DB, now func() time.Time) *Service {
	return &Service{db: database, now: now}
}

// message is a row of the table with what was chosen for it.
type message struct {
	id, authorID, author, authorZone string
	rev                              int
	model.MessageDetails
	placeName                         string
	publishedAt, stoppedAt, updatedAt string
}

const columns = `m.id, m.author_id, trim(a.first_name || ' ' || a.last_name), a.time_zone, m.rev, iif(m.place = 'department', m.department_id, m.place), coalesce(d.name, ''), m.send_to, m.title, m.text, m.frequency,
	m.start_on, m.end_on, m.start_time, m.must_confirm, coalesce(m.published_at, ''), coalesce(m.stopped_at, ''), m.updated_at,
	(SELECT json_group_array(id) FROM (SELECT coalesce(user_id, site_id) AS id FROM message_targets WHERE message_id = m.id ORDER BY id))`

const tables = ` FROM messages m JOIN users a ON a.id = m.author_id LEFT JOIN departments d ON d.id = m.department_id `

func read(rows *sql.Rows, m *message, more ...any) error {
	var chosen string
	if err := rows.Scan(append([]any{&m.id, &m.authorID, &m.author, &m.authorZone, &m.rev, &m.Place, &m.placeName, &m.SendTo, &m.Title, &m.Text, &m.Frequency,
		&m.StartOn, &m.EndOn, &m.StartTime, &m.MustConfirm, &m.publishedAt, &m.stoppedAt, &m.updatedAt, &chosen}, more...)...); err != nil {
		return err
	}
	return json.Unmarshal([]byte(chosen), &m.Chosen)
}

// Visible is an SQL condition for the messages that somebody sees who manages people: those to a part of the company that is
// theirs, and their own ones to a part that they still have something to do with.
func Visible(who access.Person) (string, []any) {
	if who.May(model.MayEverywhere) {
		return `true`, nil
	}
	department, args := who.CoveredDepartment(`m.department_id`)
	covered, sites := who.Covered(`s.id`, ``)
	return `(m.place = 'department' AND ` + department + ` OR m.author_id = ? AND (m.place = '' OR m.place <> 'all' AND
		EXISTS (SELECT 1 FROM sites s WHERE s.company_id = m.company_id AND s.department_id IS m.department_id AND s.archived_at IS NULL AND ` + covered + `)))`,
		slices.Concat(args, []any{who.ID}, sites)
}

// one returns a message that somebody sees. It is ErrNotFound for every other one.
func one(ctx context.Context, q db.Queryer, who access.Person, id string) (message, error) {
	seen, args := Visible(who)
	rows, err := q.QueryContext(ctx, `SELECT `+columns+tables+`WHERE m.id = ? AND m.company_id = ? AND `+seen, slices.Concat([]any{id, who.CompanyID}, args)...)
	list, err := scanAll(rows, err, func(rows *sql.Rows, m *message) error { return read(rows, m) })
	if err == nil && len(list) == 0 {
		err = audits.ErrNotFound
	}
	if err != nil {
		return message{}, err
	}
	return list[0], nil
}

// DayOf is the day of a message that shows at a moment on the clocks of whoever reads it, or empty when none does. One
// that is shown once always has its first day. It is the same function as dayOf in web/src/store/messages.ts, with the
// cases in testdata/messages.
func DayOf(m model.MessageDetails, zone *time.Location, now time.Time) string {
	day := now.In(zone).Format(time.DateOnly)
	if day < m.StartOn || day > m.EndOn {
		return ""
	}
	if m.Frequency == model.MessageOnce {
		day = m.StartOn
	}
	if now.Before(schedule.At(day, m.StartTime, zone)) {
		return ""
	}
	return day
}

// state says how far a message is for the people in these time zones.
func (m message) state(zones []*time.Location, now time.Time) model.MessageState {
	switch {
	case m.publishedAt == "":
		return model.MessageDraft
	case m.stoppedAt != "":
		return model.MessageStopped
	}
	if len(zones) == 0 { // nobody is left, so it is on the clocks of whoever wrote it
		zones = []*time.Location{zoneOf(m.authorZone)}
	}
	if !slices.ContainsFunc(zones, func(zone *time.Location) bool { return !now.Before(schedule.At(m.StartOn, m.StartTime, zone)) }) {
		return model.MessagePlanned
	}
	if slices.ContainsFunc(zones, func(zone *time.Location) bool { return now.In(zone).Format(time.DateOnly) <= m.EndOn }) {
		return model.MessageRunning
	}
	return model.MessageEnded
}

// countedOn is the day that the counts of a message are about for somebody who looks at it from a time zone: today, or
// the nearest day that it has.
func (m message) countedOn(zone *time.Location, now time.Time) string {
	if m.Frequency == model.MessageOnce {
		return m.StartOn
	}
	return max(m.StartOn, min(m.EndOn, now.In(zone).Format(time.DateOnly)))
}

func zoneOf(name string) *time.Location {
	zone, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return zone
}

// zone is that of a person.
func zone(ctx context.Context, q db.Queryer, userID string) (*time.Location, error) {
	var name string
	err := q.QueryRowContext(ctx, `SELECT time_zone FROM users WHERE id = ?`, userID).Scan(&name)
	return zoneOf(name), err
}

func orNull(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// oneLine takes the spaces and line ends off a text that has one line.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// lines takes out of a text what is no letter, apart from its lines.
func lines(text string) string {
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)))
}

// scanAll reads every row with a function that says where its columns go.
func scanAll[T any](rows *sql.Rows, err error, scan func(rows *sql.Rows, into *T) error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := []T{}
	for rows.Next() {
		var one T
		if err := scan(rows, &one); err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	return all, rows.Err()
}
