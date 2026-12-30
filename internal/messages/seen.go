package messages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/validation"
)

// wrongClock is how much the clock of a phone can be off before its times are corrected.
const wrongClock = 10 * time.Minute

// The clocks that are furthest from each other: a day begins on the first one and ends on the last one.
var firstClock, lastClock = time.FixedZone("", 14*3600), time.FixedZone("", -12*3600)

// TooLateError is for somebody who read or confirmed a message when it was not for them any more. Its text says so to them.
type TooLateError struct{ Message string }

func (e *TooLateError) Error() string { return "too late for this message" }

// Mine are the messages that somebody gets, also those that start later, without the ones that were stopped or are over.
func Mine(ctx context.Context, q db.Queryer, who access.Person, now time.Time) ([]model.PhoneMessage, error) {
	zone, err := zone(ctx, q, who.ID)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx,
		`SELECT m.id, m.title, m.text, trim(a.first_name || ' ' || a.last_name), m.frequency, m.start_on, m.end_on, m.start_time, m.must_confirm,
		   (SELECT json_group_array(json_object('day', day, 'readAt', read_at, 'confirmedAt', confirmed_at)) FROM (SELECT * FROM message_reads WHERE message_id = m.id AND user_id = p.user_id AND (m.frequency = 'once' OR day >= ?) ORDER BY day))
		 FROM message_people p JOIN messages m ON m.id = p.message_id JOIN users a ON a.id = m.author_id
		 WHERE p.user_id = ? AND p.left_at IS NULL AND m.stopped_at IS NULL AND m.end_on >= ? ORDER BY m.start_on DESC, m.start_time DESC, m.id`,
		now.In(zone).AddDate(0, 0, -2).Format(time.DateOnly), who.ID, now.In(zone).Format(time.DateOnly))
	return scanAll(rows, err, func(rows *sql.Rows, m *model.PhoneMessage) error {
		var seen string
		if err := rows.Scan(&m.ID, &m.Title, &m.Text, &m.Author, &m.Frequency, &m.StartOn, &m.EndOn, &m.StartTime, &m.MustConfirm, &seen); err != nil {
			return err
		}
		return json.Unmarshal([]byte(seen), &m.Seen)
	})
}

// Seen writes down when somebody read a message and confirmed it. The first times count, so it can be sent twice and from
// two phones.
func (s *Service) Seen(ctx context.Context, who access.Person, id, day string, in model.SaveSeen) (model.MessageSeen, error) {
	var out model.MessageSeen
	var late error
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		var m message
		var added, left string
		var before struct{ ReadAt, ConfirmedAt *string }
		err := tx.QueryRowContext(ctx,
			`SELECT m.title, m.frequency, m.start_on, m.end_on, m.start_time, m.must_confirm, m.published_at, coalesce(m.stopped_at, ''), p.added_at, coalesce(p.left_at, ''), r.read_at, r.confirmed_at
			 FROM message_people p JOIN messages m ON m.id = p.message_id LEFT JOIN message_reads r ON r.message_id = m.id AND r.user_id = p.user_id AND r.day = ?
			 WHERE m.id = ? AND p.user_id = ? AND m.company_id = ?`, day, id, who.ID, who.CompanyID).
			Scan(&m.Title, &m.Frequency, &m.StartOn, &m.EndOn, &m.StartTime, &m.MustConfirm, &m.publishedAt, &m.stoppedAt, &added, &left, &before.ReadAt, &before.ConfirmedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return audits.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !m.has(day) {
			return audits.ErrNotFound
		}
		ends, err := m.ends(day, left)
		if err != nil {
			return err
		}
		from, err := db.ParseTime(added)
		if err != nil {
			return err
		}
		now := s.now()
		if begins := schedule.At(day, m.StartTime, firstClock); begins.After(from) {
			from = begins
		}
		if now.Before(from) {
			return audits.ErrNotFound
		}
		read, confirmed, err := timesOf(in, from, now)
		if err != nil {
			return err
		}
		if !m.MustConfirm {
			confirmed = nil
		}
		// What was in time before, on this phone or another one, is not too late now.
		if read, err = earlier(before.ReadAt, read); err != nil {
			return err
		}
		if confirmed != nil {
			if *confirmed, err = earlier(before.ConfirmedAt, *confirmed); err != nil {
				return err
			}
		}
		if why := ends.why(read, m.Title, "read"); why != nil {
			return why
		}
		if confirmed != nil {
			if why := ends.why(*confirmed, m.Title, "confirmed"); why != nil {
				late, confirmed = why, nil
			}
		}
		var confirmedAt any
		if confirmed != nil {
			confirmedAt = db.Time(*confirmed)
		}
		return tx.QueryRowContext(ctx,
			`INSERT INTO message_reads (message_id, day, user_id, read_at, confirmed_at) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT DO UPDATE SET read_at = excluded.read_at, confirmed_at = coalesce(excluded.confirmed_at, confirmed_at)
			 RETURNING day, read_at, confirmed_at`, id, day, who.ID, db.Time(read), confirmedAt).Scan(&out.Day, &out.ReadAt, &out.ConfirmedAt)
	})
	if err == nil {
		err = late // after what still counted is written down
	}
	return out, err
}

// earlier returns the first of two times, of which the one that is written down can be missing.
func earlier(before *string, at time.Time) (time.Time, error) {
	if before == nil {
		return at, nil
	}
	first, err := db.ParseTime(*before)
	if first.Before(at) {
		at = first
	}
	return at, err
}

// has says whether a day is one that this message shows on.
func (m message) has(day string) bool {
	return validation.ValidDate(day) && (day == m.StartOn || m.Frequency == model.MessageDaily && day > m.StartOn && day <= m.EndOn)
}

// timesOf are the times that a phone sent, by the clock of the server, and never before the message was there or later
// than now.
func timesOf(in model.SaveSeen, from, now time.Time) (time.Time, *time.Time, error) {
	refusal := &audits.Refusal{}
	parse := func(field, text string) time.Time {
		at, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			refusal.Add(field, "This is not a time.")
		}
		return at
	}
	sent, read := parse("sentAt", in.SentAt), parse("readAt", in.ReadAt)
	confirmed := read
	if in.ConfirmedAt != nil {
		confirmed = parse("confirmedAt", *in.ConfirmedAt)
	}
	if len(refusal.Fields) > 0 {
		return read, nil, refusal
	}
	off := now.Sub(sent)
	if off.Abs() <= wrongClock {
		off = 0
	}
	right := func(at time.Time) time.Time {
		at = at.Add(off)
		if at.Before(from) {
			at = from
		}
		if at.After(now) {
			at = now
		}
		return at
	}
	read, confirmed = right(read), right(confirmed)
	if in.ConfirmedAt == nil {
		return read, nil, nil
	}
	if confirmed.Before(read) {
		read = confirmed
	}
	return read, &confirmed, nil
}

// ends are the times after which nobody can read a message any more on one of its days.
type ends struct {
	stopped, left *time.Time
	// over is when the day is over on every clock.
	over time.Time
}

func (m message) ends(day, left string) (ends, error) {
	last := m.EndOn
	if m.Frequency == model.MessageDaily {
		last = day
	}
	on, err := time.ParseInLocation(time.DateOnly, last, lastClock)
	if err != nil {
		return ends{}, err
	}
	e := ends{over: on.AddDate(0, 0, 1)}
	for _, one := range []struct {
		text string
		into **time.Time
	}{{m.stoppedAt, &e.stopped}, {left, &e.left}} {
		if one.text == "" {
			continue
		}
		at, err := db.ParseTime(one.text)
		if err != nil {
			return e, err
		}
		*one.into = &at
	}
	return e, nil
}

// why says why it was too late to read or confirm a message at a time, or nil when it was not.
func (e ends) why(at time.Time, title, did string) error {
	switch {
	case e.stopped != nil && at.After(*e.stopped):
		return &TooLateError{"The message \"" + title + "\" was stopped before you " + did + " it, so there is nothing left to do."}
	case e.left != nil && at.After(*e.left):
		return &TooLateError{"The message \"" + title + "\" is not for you any more, so there is nothing left to do."}
	case !at.Before(e.over):
		return &TooLateError{"The time for the message \"" + title + "\" was over before you " + did + " it, so there is nothing left to do."}
	}
	return nil
}
