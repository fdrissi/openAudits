package schedule

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

var (
	// ErrMoved is for somebody who saw a planned audit as it was before another person changed it.
	ErrMoved = errors.New("somebody changed the planned audit meanwhile")
	// ErrGone is for a day that the schedule does not have there any more.
	ErrGone = errors.New("the schedule has no audit at this site on this day any more")
	// ErrOver is for one that nothing can be done with any more, or not while its site or checklist is archived.
	ErrOver       = errors.New("the time for the planned audit has passed")
	ErrArchived   = errors.New("the site or the checklist of the planned audit is archived")
	ErrNotAllowed = errors.New("this person may not do that with the planned audit")
)

// Open returns one planned audit with what a person can do with it. Somebody of the schedule can look at one that was
// given to another person, to learn who has it.
func (s *Service) Open(ctx context.Context, who access.Person, id string) (model.OccurrenceView, error) {
	return s.open(ctx, s.db.Read, who, id)
}

func (s *Service) open(ctx context.Context, q db.Queryer, who access.Person, id string) (model.OccurrenceView, error) {
	var v model.OccurrenceView
	var to model.NamedChoice
	var by, people, zone string
	var own, manages, readable bool
	now := s.now()
	covered, places := sets(who)
	sees, seer := openTo(who)
	args := slices.Concat(places, seer, []any{db.Time(now), who.ID, who.ID, who.CompanyID, id, who.CompanyID}, places, []any{who.ID, who.ID, who.ID, who.ID, who.ID})
	err := into(q.QueryRowContext(ctx,
		`SELECT `+columns+`, o.rev, o.schedule_id, `+covered+`, a.id IS NOT NULL AND `+sees+`, coalesce(a.first_finished_at, ''), coalesce(o.late, o.state <> 'skipped' AND coalesce(a.first_finished_at, ?) > o.due_at), o.reason, i.time_zone, `+theirs+`,
		   iif(a.status IN ('waiting', 'sent_back') AND a.archived_at IS NULL, a.status, ''),
		   iif(a.status = 'waiting' AND a.archived_at IS NULL, coalesce((SELECT trim(w.first_name || ' ' || w.last_name) FROM audit_approvals p JOIN users w ON w.id = p.asked_id WHERE p.audit_id = a.id AND p.round = a.rounds), ''), ''),
		   coalesce(o.assigned_to, ''), coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = o.assigned_to), ''),
		   coalesce(o.assigned_by, ''), coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = o.assigned_by), ''),
		   coalesce((SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = o.skipped_by), ''),
		   (SELECT json_group_array(json_object('id', p.id, 'name', trim(p.first_name || ' ' || p.last_name)) ORDER BY fold(p.first_name || ' ' || p.last_name), p.id)
		    FROM schedule_people x JOIN users p ON p.id = x.user_id WHERE x.version_id = o.version_id AND p.id IN (`+able+`))`+tables+`
		 WHERE o.id = ? AND o.company_id = ? AND o.state <> 'dropped' AND (`+covered+` OR `+seen+` OR EXISTS (SELECT 1 FROM schedule_people WHERE version_id = o.version_id AND user_id = ?))`, args...),
		&v.Occurrence, &v.Rev, &v.ScheduleID, &manages, &readable, &v.FinishedAt, &v.Late, &v.Reason, &zone, &own, &v.Approval, &v.AskedName, &to.ID, &to.Name, &by, &v.AssignedBy, &v.SkippedBy, &people)
	if errors.Is(err, sql.ErrNoRows) {
		return v, audits.ErrNotFound
	}
	if err != nil {
		return v, err
	}
	if to.ID != "" {
		v.AssignedTo = &to
	}
	if !manages {
		v.ScheduleID = ""
	}
	if !readable {
		v.AuditID = ""
	}
	does := who.May(model.MayDoAudits)
	v.May = []model.OccurrenceMay{}
	can := func(may model.OccurrenceMay, when bool) {
		if when {
			v.May = append(v.May, may)
		}
	}
	if err := json.Unmarshal([]byte(people), &v.People); err != nil {
		return v, err
	}
	if v.State == model.OccurrenceSkipped {
		can(model.OccurrenceMayUndo, manages && v.Day >= now.In(zoneOf(zone)).Format(time.DateOnly))
	}
	if !isOpen(v) {
		return v, nil
	}
	usable := v.Problem == ""
	can(model.OccurrenceMayStart, usable && does && (own || manages) && db.Time(now) >= v.OpensAt)
	can(model.OccurrenceMayHand, usable && own && !manages && v.Swaps && slices.ContainsFunc(v.People, func(p model.NamedChoice) bool { return p.ID != who.ID }))
	can(model.OccurrenceMayTakeBack, usable && does && !own && by == who.ID)
	can(model.OccurrenceMayCover, usable && manages)
	can(model.OccurrenceMayFree, manages && to.ID != "")
	can(model.OccurrenceMaySkip, manages)
	return v, nil
}

// isOpen says whether one can still be done.
func isOpen(v model.OccurrenceView) bool {
	return v.State == model.OccurrencePlanned && !(v.Late && v.Locks)
}

// Hand gives one planned audit to a person, for that day only, or without a person back to everybody of the schedule.
func (s *Service) Hand(ctx context.Context, who access.Person, id string, in model.OccurrencePerson) (model.OccurrenceView, error) {
	sent := func(v model.OccurrenceView) bool {
		has := ""
		if v.AssignedTo != nil {
			has = v.AssignedTo.ID
		}
		return v.State == model.OccurrencePlanned && has == in.PersonID
	}
	return s.move(ctx, who, id, in.Rev, sent, func(tx *sql.Tx, v model.OccurrenceView) error {
		if v.State != model.OccurrencePlanned {
			return ErrMoved
		}
		if in.PersonID == "" {
			if err := may(v, model.OccurrenceMayFree); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE occurrences SET assigned_to = NULL, assigned_by = NULL WHERE id = ?`, id); err != nil {
				return err
			}
			return s.replan(ctx, tx, id)
		}
		if err := may(v, model.OccurrenceMayCover, model.OccurrenceMayHand, model.OccurrenceMayTakeBack); err != nil {
			return err
		}
		var ok bool
		switch {
		case slices.Contains(v.May, model.OccurrenceMayCover):
			if err := tx.QueryRowContext(ctx, `SELECT ? IN (`+able+`)`, in.PersonID, who.CompanyID).Scan(&ok); err != nil {
				return err
			}
		case slices.Contains(v.May, model.OccurrenceMayHand):
			ok = slices.ContainsFunc(v.People, func(p model.NamedChoice) bool { return p.ID == in.PersonID })
		default:
			ok = in.PersonID == who.ID
		}
		if !ok {
			r := &audits.Refusal{}
			r.Add("personId", "Pick a person from the list.")
			return r
		}
		if _, err := tx.ExecContext(ctx, `UPDATE occurrences SET assigned_to = ?, assigned_by = ? WHERE id = ?`, in.PersonID, who.ID, id); err != nil || in.PersonID == who.ID {
			return err
		}
		return s.tellHanded(ctx, tx, id)
	})
}

// Skip leaves out one planned audit, with a reason, or takes that back while its day is not over.
func (s *Service) Skip(ctx context.Context, who access.Person, id string, in model.OccurrenceSkip) (model.OccurrenceView, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	sent := func(v model.OccurrenceView) bool {
		if in.Skipped {
			return v.State == model.OccurrenceSkipped && v.Reason == in.Reason
		}
		return v.State == model.OccurrencePlanned
	}
	return s.move(ctx, who, id, in.Rev, sent, func(tx *sql.Tx, v model.OccurrenceView) error {
		if !in.Skipped {
			if v.State != model.OccurrenceSkipped {
				return ErrMoved
			}
			if err := may(v, model.OccurrenceMayUndo); err != nil {
				return err
			}
			return s.replan(ctx, tx, id)
		}
		if v.State != model.OccurrencePlanned {
			return ErrMoved
		}
		if err := may(v, model.OccurrenceMaySkip); err != nil {
			return err
		}
		if message := wrongReason(in.Reason); message != "" {
			r := &audits.Refusal{}
			r.Add("reason", message)
			return r
		}
		_, err := tx.ExecContext(ctx, `UPDATE occurrences SET state = 'skipped', state_at = ?, reason = ?, skipped_by = ? WHERE id = ?`, db.Time(s.now()), in.Reason, who.ID, id)
		return err
	})
}

func wrongReason(reason string) string {
	switch {
	case reason == "":
		return "Type why it is skipped."
	case len([]rune(reason)) > maxText:
		return "Use up to 500 characters."
	}
	return ""
}

// may says why nothing of this can be done, or nil when one of it can.
func may(v model.OccurrenceView, any ...model.OccurrenceMay) error {
	switch {
	case slices.ContainsFunc(any, func(one model.OccurrenceMay) bool { return slices.Contains(v.May, one) }):
		return nil
	case !isOpen(v) && v.State == model.OccurrencePlanned:
		return ErrOver
	case v.Problem != "" && v.State == model.OccurrencePlanned:
		return ErrArchived
	}
	return ErrNotAllowed
}

// move does one change of a planned audit. sent says whether it is already as the change wants it.
func (s *Service) move(ctx context.Context, who access.Person, id string, rev int, sent func(model.OccurrenceView) bool, work func(*sql.Tx, model.OccurrenceView) error) (model.OccurrenceView, error) {
	var out model.OccurrenceView
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		before, err := s.open(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if (before.Rev == rev || before.Rev == rev-1) && sent(before) {
			out = before
			return nil
		}
		if before.Rev != rev-1 {
			return ErrMoved
		}
		if err := work(tx, before); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE occurrences SET rev = ? WHERE id = ?`, rev, id); err != nil {
			return err
		}
		out, err = s.open(ctx, tx, who, id)
		return err
	})
	return out, err
}

// GiveBack gives the planned audits of people who cannot do them any more back to everybody of the schedule, and has the
// plan made again. It belongs to every change of what somebody may do.
func (s *Service) GiveBack(ctx context.Context, tx *sql.Tx, companyID string) error {
	now := s.now()
	rows, err := tx.QueryContext(ctx,
		`SELECT o.id FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id
		 WHERE o.company_id = ? AND o.state = 'planned' AND o.assigned_to IS NOT NULL AND (o.due_at > ? OR NOT v.locks) AND o.assigned_to NOT IN (`+able+`) ORDER BY o.id`,
		companyID, db.Time(now), companyID)
	ids, err := scanAll(rows, err, func(rows *sql.Rows, id *string) error { return rows.Scan(id) })
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE occurrences SET assigned_to = NULL, assigned_by = NULL, rev = rev + 1 WHERE id = ?`, id); err != nil {
			return err
		}
		err := s.replan(ctx, tx, id)
		if errors.Is(err, ErrGone) {
			_, err = tx.ExecContext(ctx, `UPDATE occurrences SET state = 'dropped', state_at = ? WHERE id = ?`, db.Time(now), id)
		}
		if err != nil {
			return err
		}
	}
	return Soon(ctx, tx, now)
}

// OnlyFor counts the planned audits that nobody but one person can do, of those that whoever asks has access to.
func OnlyFor(ctx context.Context, q db.Queryer, who access.Person, userID string, now time.Time) (int, error) {
	covered, args := who.Covered(`o.site_id`, `v.checklist_id`)
	var count int
	err := q.QueryRowContext(ctx,
		`SELECT count(*) FROM occurrences o JOIN schedule_versions v ON v.id = o.version_id
		 WHERE o.company_id = ? AND o.state = 'planned' AND (o.due_at > ? OR NOT v.locks) AND `+theirs+` AND `+covered+`
		   AND NOT EXISTS (SELECT 1 FROM schedule_people p WHERE p.version_id = v.id AND p.user_id <> ? AND p.user_id IN (`+able+`))`,
		append(append([]any{who.CompanyID, db.Time(now), userID, userID}, args...), userID, who.CompanyID)...).Scan(&count)
	return count, err
}
