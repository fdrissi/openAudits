package messages

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

const (
	maxTitle = 80
	maxText  = 5000
	// longestRun is how many days after its start a message can end.
	longestRun = 366
)

// Save keeps a draft. All it needs is a title.
func (s *Service) Save(ctx context.Context, who access.Person, id string, in model.SaveMessage) (model.MessageDetail, error) {
	return s.write(ctx, who, id, in, false)
}

// Publish sends a message out, whether there was a draft of it or not. The people who get it are written down with it.
func (s *Service) Publish(ctx context.Context, who access.Person, id string, in model.SaveMessage) (model.MessageDetail, error) {
	return s.write(ctx, who, id, in, true)
}

func (s *Service) write(ctx context.Context, who access.Person, id string, in model.SaveMessage, publish bool) (model.MessageDetail, error) {
	d := &in.MessageDetails
	d.Title, d.Text = oneLine(lines(d.Title)), lines(d.Text)
	d.Chosen = slices.Compact(slices.Sorted(slices.Values(d.Chosen)))
	if d.Chosen == nil {
		d.Chosen = []string{}
	}
	var out model.MessageDetail
	err := access.Tx(ctx, s.db, who, writing, func(tx *sql.Tx, who access.Person) error {
		isNew, err := free(ctx, tx, who, id)
		if err != nil {
			return err
		}
		now := s.now()
		if isNew {
			if in.Rev != 1 {
				return audits.ErrNotFound
			}
		} else {
			before, err := one(ctx, tx, who, id)
			if err != nil {
				return err
			}
			published := before.publishedAt != ""
			switch {
			case in.Rev == before.rev && published == publish && same(before.MessageDetails, *d): // sent twice
				out, err = s.detail(ctx, tx, who, before, "")
				return err
			case published:
				return ErrPublished
			case in.Rev != before.rev+1:
				return ErrEdited
			}
		}
		people, err := s.check(ctx, tx, who, d, publish)
		if err != nil {
			return err
		}
		if err := put(ctx, tx, who, id, in, publish, now); err != nil {
			return err
		}
		if publish {
			ids := make([]string, len(people))
			for i, r := range people {
				ids[i] = r.id
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO message_people (message_id, user_id, added_at) SELECT ?, value, ? FROM json_each(?)`, id, db.Time(now), db.List(ids)); err != nil {
				return err
			}
		}
		out, err = s.of(ctx, tx, who, id, "")
		return err
	})
	return out, err
}

// free says whether an id that a browser made is not used yet. It is ErrNotFound when another company has it.
func free(ctx context.Context, tx *sql.Tx, who access.Person, id string) (bool, error) {
	if !audits.ValidID(id) {
		return false, audits.ErrNotFound
	}
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT company_id FROM messages WHERE id = ?`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err == nil && owner != who.CompanyID {
		err = audits.ErrNotFound
	}
	return false, err
}

func same(a, b model.MessageDetails) bool {
	return slices.Equal(a.Chosen, b.Chosen) && a.Place == b.Place && a.SendTo == b.SendTo && a.Title == b.Title && a.Text == b.Text && a.Frequency == b.Frequency &&
		a.StartOn == b.StartOn && a.EndOn == b.EndOn && a.StartTime == b.StartTime && a.MustConfirm == b.MustConfirm
}

// check looks for what is wrong with each field, and returns who a message goes to. A draft can leave out everything but
// its title.
func (s *Service) check(ctx context.Context, tx *sql.Tx, who access.Person, d *model.MessageDetails, publish bool) ([]reader, error) {
	r := &audits.Refusal{}
	zone, err := zone(ctx, tx, who.ID)
	if err != nil {
		return nil, err
	}
	c, err := crowdOf(ctx, tx, who.CompanyID)
	if err != nil {
		return nil, err
	}
	if d.SendTo != model.MessageToPeople && d.SendTo != model.MessageToSites {
		r.Add("sendTo", "Choose from the list.")
	}
	var people []reader
	chosen := map[model.MessageTo]string{model.MessageToPeople: "Pick at least one person.", model.MessageToSites: "Pick at least one site."}
	if d.Place != "" {
		var nobody []site
		ok, err := c.has(ctx, tx, who, d.Place)
		if err != nil {
			return nil, err
		}
		if !ok {
			r.Add("place", "Choose from the list.")
		} else if people, nobody, ok, err = c.goesTo(ctx, tx, who, model.MessageAsk{Place: d.Place, SendTo: d.SendTo, Chosen: d.Chosen}); err != nil {
			return nil, err
		} else if !ok {
			r.Add("chosen", "Somebody or something you picked is not there any more. Choose from the list.")
		} else if publish && len(d.Chosen) > 0 && len(people) == 0 {
			r.Add("chosen", nobodyRuns(nobody)+" Pick another site, or pick people by name.")
		}
	} else if publish {
		r.Add("place", "Choose a company.")
	} else if len(d.Chosen) > 0 {
		r.Add("place", "Choose from the list.")
	}
	if publish && d.Place != "" && len(d.Chosen) == 0 {
		r.Add("chosen", chosen[d.SendTo])
	}
	if d.Title == "" {
		r.Add("title", "Give the message a title.")
	}
	long(r, "title", d.Title, maxTitle)
	if publish && d.Text == "" {
		r.Add("text", "Write the message.")
	}
	long(r, "text", d.Text, maxText)
	if d.Frequency != model.MessageOnce && d.Frequency != model.MessageDaily {
		r.Add("frequency", "Choose from the list.")
	}
	checkDays(r, d, publish, s.now().In(zone).Format(time.DateOnly))
	if len(r.Fields) > 0 {
		return nil, r
	}
	return people, nil
}

func checkDays(r *audits.Refusal, d *model.MessageDetails, publish bool, today string) {
	started := d.StartOn != "" && validation.ValidDate(d.StartOn)
	switch {
	case d.StartOn == "" && publish:
		r.Add("startOn", "Pick a start date.")
	case d.StartOn != "" && !started:
		r.Add("startOn", "Pick a date.")
	case publish && d.StartOn < today:
		r.Add("startOn", "Pick today or a later date.")
	}
	switch {
	case d.StartTime == "" && publish:
		r.Add("startTime", "Pick a start time.")
	case d.StartTime != "" && !validTime(d.StartTime):
		r.Add("startTime", "Type a time such as 07:30.")
	}
	switch {
	case d.EndOn == "" && publish:
		r.Add("endOn", "Pick an end date.")
	case d.EndOn == "":
	case !validation.ValidDate(d.EndOn):
		r.Add("endOn", "Pick a date.")
	case publish && started && d.EndOn < d.StartOn:
		r.Add("endOn", "Pick a day on or after the start date.")
	case publish && started && d.EndOn > lastEnd(d.StartOn):
		r.Add("endOn", "Pick a day within a year of the start date.")
	}
}

func lastEnd(start string) string {
	on, _ := time.Parse(time.DateOnly, start)
	return on.AddDate(0, 0, longestRun).Format(time.DateOnly)
}

func validTime(text string) bool {
	_, err := time.Parse("15:04", text)
	return err == nil && len(text) == 5
}

func long(r *audits.Refusal, field, text string, most int) {
	if utf8.RuneCountInString(text) > most {
		r.Add(field, "Use up to "+strconv.Itoa(most)+" characters.")
	}
}

// nobodyRuns says why a message to sites would reach nobody.
func nobodyRuns(sites []site) string {
	if len(sites) == 1 {
		return "Nobody runs " + sites[0].name + " yet."
	}
	return "Nobody runs these sites yet."
}

// put writes a message with what was chosen for it.
func put(ctx context.Context, tx *sql.Tx, who access.Person, id string, in model.SaveMessage, publish bool, now time.Time) error {
	d, at := in.MessageDetails, db.Time(now)
	place, department := d.Place, any(nil)
	if place != "" && place != model.MessageForAll && place != model.MessageForNone {
		place, department = "department", d.Place
	}
	published := any(nil)
	if publish {
		published = at
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO messages (id, company_id, author_id, rev, place, department_id, send_to, title, text, frequency, start_on, end_on, start_time, must_confirm, published_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (id) DO UPDATE SET rev = excluded.rev, place = excluded.place, department_id = excluded.department_id, send_to = excluded.send_to, title = excluded.title, text = excluded.text,
		   frequency = excluded.frequency, start_on = excluded.start_on, end_on = excluded.end_on, start_time = excluded.start_time, must_confirm = excluded.must_confirm, published_at = excluded.published_at, updated_at = excluded.updated_at`,
		id, who.CompanyID, who.ID, in.Rev, place, department, d.SendTo, d.Title, d.Text, d.Frequency, d.StartOn, d.EndOn, d.StartTime, d.MustConfirm, published, at, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM message_targets WHERE message_id = ?`, id); err != nil {
		return err
	}
	column := "user_id"
	if d.SendTo == model.MessageToSites {
		column = "site_id"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO message_targets (message_id, `+column+`) SELECT ?, value FROM json_each(?)`, id, db.List(d.Chosen))
	return err
}

// Delete takes a draft away. One that is published can only be stopped.
func (s *Service) Delete(ctx context.Context, who access.Person, id string) error {
	return access.Tx(ctx, s.db, who, writing, func(tx *sql.Tx, who access.Person) error {
		m, err := one(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if m.publishedAt != "" {
			return ErrPublished
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, id)
		return err
	})
}

// Stop takes a published message off the phones. It stays in the list, with who read it until then. Stopping one that has
// ended changes nothing.
func (s *Service) Stop(ctx context.Context, who access.Person, id string) (model.MessageDetail, error) {
	var out model.MessageDetail
	err := access.Tx(ctx, s.db, who, writing, func(tx *sql.Tx, who access.Person) error {
		m, err := one(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if m.publishedAt == "" {
			return ErrDraft
		}
		zones, err := zonesOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if state := m.state(zones, s.now()); state == model.MessagePlanned || state == model.MessageRunning {
			now := db.Time(s.now())
			if _, err := tx.ExecContext(ctx, `UPDATE messages SET stopped_at = ?, updated_at = ? WHERE id = ?`, now, now, id); err != nil {
				return err
			}
		}
		out, err = s.of(ctx, tx, who, id, "")
		return err
	})
	return out, err
}
