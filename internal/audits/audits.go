// Package audits holds audits with their answers and actions, from the first tap to the finished report.
package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

var (
	// ErrNotFound is also the answer for an id that another company has, so that nobody learns that it exists.
	ErrNotFound = errors.New("there is no such audit or action")
	ErrFinished = errors.New("the audit is finished")
)

// Refusal says what is wrong with each field, or with each question, by id. First is what to say when there is
// room for one thing only.
type Refusal struct {
	First  string
	Fields map[string]string
}

func (e *Refusal) Error() string { return "refused: " + e.First }

// Add marks a field, unless it is marked already.
func (e *Refusal) Add(field, message string) {
	if len(e.Fields) == 0 {
		e.First, e.Fields = message, map[string]string{}
	}
	if e.Fields[field] == "" {
		e.Fields[field] = message
	}
}

func refuse(field, message string) *Refusal {
	return &Refusal{First: message, Fields: map[string]string{field: message}}
}

type Service struct {
	db       *db.DB
	log      *slog.Logger
	now      func() time.Time
	begun    []Begun
	finished []Finished
	released []Released
	removed  []Removed
	deleted  []Removed
	archived []Archived
}

// Finished is told about an audit whose auditor finished it, in the same transaction, whether it has to be approved or
// not. again says that it was finished before and sent back.
type Finished func(ctx context.Context, tx *sql.Tx, companyID string, report model.AuditReport, again bool) error

// Released is told about an audit that waited, once nobody has to approve it any more, in the same transaction.
type Released func(ctx context.Context, tx *sql.Tx, companyID string, report model.AuditReport) error

// Begun is told about an audit that is new, in the same transaction, with the time of the start as the phone said it.
type Begun func(ctx context.Context, tx *sql.Tx, who access.Person, auditID string, d model.AuditDetails) error

// Removed is told about an audit just before it is taken away, in the same transaction.
type Removed func(ctx context.Context, tx *sql.Tx, companyID, auditID string) error

func New(database *db.DB, log *slog.Logger, now func() time.Time) *Service {
	return &Service{db: database, log: log, now: now}
}

// OnBegin names one more who is told about audits that are new.
func (s *Service) OnBegin(told Begun) { s.begun = append(s.begun, told) }

// OnFinish names one more who is told, after the ones before. Call it before the first audit is finished.
func (s *Service) OnFinish(told Finished) { s.finished = append(s.finished, told) }

// OnRelease names one more who is told about audits that do not wait any more.
func (s *Service) OnRelease(told Released) { s.released = append(s.released, told) }

// OnRemove names one more who is told about audits that are taken away.
func (s *Service) OnRemove(told Removed) { s.removed = append(s.removed, told) }

// audit is what every change needs to know first.
type audit struct {
	versionID string
	status    model.AuditStatus
	rev       int
	// rounds is how often it was finished.
	rounds int
}

// closed says that its auditor finished it, so that nothing in it changes for now.
func (a audit) closed() bool {
	return a.status == model.AuditStatusWaiting || a.status == model.AuditStatusFinished
}

// find returns an audit that this person can write to, or ErrNotFound. That is one they started or are the auditor of.
func find(ctx context.Context, tx *sql.Tx, who access.Person, id string) (audit, error) {
	var a audit
	err := tx.QueryRowContext(ctx, `SELECT checklist_version_id, status, rev, rounds FROM audits a WHERE id = ? AND company_id = ? AND (`+own+` OR ? = '')`, id, who.CompanyID, who.ID, who.ID, who.ID).
		Scan(&a.versionID, &a.status, &a.rev, &a.rounds)
	if errors.Is(err, sql.ErrNoRows) {
		return a, deleted(ctx, tx, who, id)
	}
	return a, err
}

// ContentOf returns the sections and questions of a version of a checklist.
func ContentOf(ctx context.Context, q db.Queryer, versionID string) (model.Content, error) {
	var body string
	var content model.Content
	if err := q.QueryRowContext(ctx, `SELECT content FROM checklist_versions WHERE id = ?`, versionID).Scan(&body); err != nil {
		return content, err
	}
	return content, json.Unmarshal([]byte(body), &content)
}

// has says whether a query for one row finds it.
func has(ctx context.Context, q db.Queryer, query string, args ...any) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (`+query+`)`, args...).Scan(&found)
	return found, err
}

// ValidID says whether an id made on a phone has the form of ours.
func ValidID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id && parsed.Version() == 7
}

// Save adds an audit or changes its details, and returns what is stored after it.
func (s *Service) Save(ctx context.Context, who access.Person, id string, d model.AuditDetails) (model.AuditDetails, error) {
	if !ValidID(id) {
		return d, ErrNotFound
	}
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		stored, err := find(ctx, tx, who, id)
		isNew := errors.Is(err, ErrNotFound)
		if err != nil && !isNew {
			return err
		}
		if isNew {
			gone, err := has(ctx, tx, `SELECT 1 FROM audits WHERE id = ? UNION ALL SELECT 1 FROM deleted_audits WHERE id = ? UNION ALL SELECT 1 FROM removed_audits WHERE company_id = ? AND id = ?`, id, id, who.CompanyID, id)
			if err != nil {
				return err
			}
			if gone {
				return ErrNotFound
			}
		} else if stored.rev >= d.Rev {
			d, err = details(ctx, tx, id)
			return err
		} else if stored.closed() {
			return ErrFinished
		} else if err := allowed(ctx, tx, who, id, s.now()); err != nil {
			return err
		}
		said := d
		clockOff := s.clockOff(&d)
		if err := s.checkDetails(ctx, tx, who.CompanyID, d); err != nil {
			return err
		}
		now := db.Time(s.now())
		if !isNew {
			if d.ChecklistVersionID != stored.versionID {
				return refuse("checklistVersionId", "The checklist of an audit cannot change after it is started.")
			}
			if _, err := tx.ExecContext(ctx, `UPDATE audits SET site_id = ?, auditor_id = ?, audit_date = ?, rev = ?, updated_at = ? WHERE id = ?`,
				d.SiteID, d.AuditorID, d.Date, d.Rev, now, id); err != nil {
				return err
			}
			if err := s.keepFields(ctx, tx, who.CompanyID, id, d.Fields); err != nil {
				return err
			}
			if err := allowed(ctx, tx, who, id, s.now()); err != nil {
				return err
			}
			d, err = details(ctx, tx, id)
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO audits (id, company_id, checklist_version_id, site_id, auditor_id, created_by, audit_date, started_at, rev,
			   result, passed, failed, not_applicable, unanswered, critical, sections, clock_off, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, nullif(?, ''), ?, ?, ?, 'none', 0, 0, 0, 0, '[]', '[]', ?, ?, ?)`,
			id, who.CompanyID, d.ChecklistVersionID, d.SiteID, d.AuditorID, who.ID, d.Date, d.StartedAt, d.Rev, clockOff, now, now); err != nil {
			return err
		}
		if err := s.keepFields(ctx, tx, who.CompanyID, id, d.Fields); err != nil {
			return err
		}
		if d.Fields, err = valuesOf(ctx, tx, id); err != nil {
			return err
		}
		content, err := ContentOf(ctx, tx, d.ChecklistVersionID)
		if err != nil {
			return err
		}
		if _, err := scoreAndStore(ctx, tx, id, content); err != nil {
			return err
		}
		for _, told := range s.begun {
			if err := told(ctx, tx, who, id, said); err != nil {
				return err
			}
		}
		// Only now is it known whether it is a planned one of theirs.
		return allowed(ctx, tx, who, id, s.now())
	})
	d.SentAt = ""
	return d, err
}

// clockOff says by how many minutes the clock of the phone is ahead, or 0 when that is 10 or less. An audit that only
// such a clock puts in the future gets the day and the start it really had, so that it is not refused.
func (s *Service) clockOff(d *model.AuditDetails) int {
	sent, err := db.ParseTime(d.SentAt)
	if err != nil {
		return 0
	}
	now := s.now()
	off := sent.Sub(now).Round(time.Minute)
	if off.Abs() <= 10*time.Minute {
		return 0
	}
	if on, err := time.Parse(time.DateOnly, d.Date); err == nil && off > 0 && d.Date > lastDay(now) {
		if started, err := db.ParseTime(d.StartedAt); err == nil {
			real := started.Add(-off)
			// The day at the site can be another one than in UTC, and stays so.
			d.Date = on.Add(real.Truncate(24 * time.Hour).Sub(started.Truncate(24 * time.Hour))).Format(time.DateOnly)
			d.StartedAt = db.Time(real)
		}
	}
	return int(off / time.Minute)
}

// lastDay is the last one an audit can have. It is a day ahead, since the site can be in a time zone where it is
// already tomorrow.
func lastDay(now time.Time) string { return now.UTC().AddDate(0, 0, 1).Format(time.DateOnly) }

func details(ctx context.Context, q db.Queryer, id string) (model.AuditDetails, error) {
	var d model.AuditDetails
	err := q.QueryRowContext(ctx, `SELECT checklist_version_id, site_id, auditor_id, audit_date, started_at, rev, coalesce(occurrence_id, '') FROM audits WHERE id = ?`, id).
		Scan(&d.ChecklistVersionID, &d.SiteID, &d.AuditorID, &d.Date, &d.StartedAt, &d.Rev, &d.OccurrenceID)
	if err != nil {
		return d, err
	}
	d.Fields, err = valuesOf(ctx, q, id)
	return d, err
}

func (s *Service) checkDetails(ctx context.Context, tx *sql.Tx, companyID string, d model.AuditDetails) error {
	fields := map[string]string{}
	for _, ref := range []struct{ field, query, id, message string }{
		{"checklistVersionId", `SELECT 1 FROM checklist_versions v JOIN checklists c ON c.id = v.checklist_id WHERE v.id = ? AND c.company_id = ?`, d.ChecklistVersionID, noChecklist},
		{"siteId", `SELECT 1 FROM sites WHERE id = ? AND company_id = ?`, d.SiteID, noSite},
		{"auditorId", `SELECT 1 FROM users WHERE id = ? AND company_id = ?`, d.AuditorID, "Choose an auditor from the list."},
	} {
		found, err := has(ctx, tx, ref.query, ref.id, companyID)
		if err != nil {
			return err
		}
		if !found {
			fields[ref.field] = ref.message
		}
	}
	if !validation.ValidDate(d.Date) {
		fields["date"] = "Choose the date of the audit."
	} else if d.Date > lastDay(s.now()) {
		fields["date"] = "The date of the audit is in the future."
	}
	if _, err := db.ParseTime(d.StartedAt); err != nil {
		fields["startedAt"] = "The start time cannot be read."
	}
	if d.Rev < 1 {
		fields["rev"] = "The change has no number."
	}
	if len(fields) == 0 {
		return nil
	}
	return &Refusal{First: first(fields, "checklistVersionId", "siteId", "auditorId", "date", "startedAt", "rev"), Fields: fields}
}

// first returns the message of the first field that has one.
func first(fields map[string]string, order ...string) string {
	for _, field := range order {
		if message := fields[field]; message != "" {
			return message
		}
	}
	return ""
}

// scoreAndStore works out the result from the answers that are stored, and keeps it with the audit.
func scoreAndStore(ctx context.Context, tx *sql.Tx, id string, content model.Content) (model.Outcome, error) {
	answers, err := answersOf(ctx, tx, id)
	if err != nil {
		return model.Outcome{}, err
	}
	values := model.Answers{}
	for _, a := range answers {
		values[a.QuestionID] = a.Value
	}
	outcome := scoring.Score(content, values)
	critical, err := json.Marshal(outcome.Critical)
	if err != nil {
		return outcome, err
	}
	sections, err := json.Marshal(outcome.Sections)
	if err != nil {
		return outcome, err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE audits SET score = ?, result = ?, passed = ?, failed = ?, not_applicable = ?, unanswered = ?, critical = ?, sections = ? WHERE id = ?`,
		outcome.Score, outcome.Result, outcome.Passed, outcome.Failed, outcome.NotApplicable, outcome.Unanswered, string(critical), string(sections), id)
	return outcome, err
}

// Delete takes away an audit in progress with its answers, actions and files, and keeps it away. One that was ever
// finished stays.
// One that is not there is ErrNotFound, but it is kept away too: the phone may have sent it before this.
func (s *Service) Delete(ctx context.Context, who access.Person, id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	found := true
	err := access.Tx(ctx, s.db, who, access.Needs{model.MayRemoveAudits}, func(tx *sql.Tx, who access.Person) error {
		stored, err := find(ctx, tx, who, id)
		if errors.As(err, new(*DeletedError)) {
			return nil
		}
		if errors.Is(err, ErrNotFound) {
			found = false
			if others, err := has(ctx, tx, `SELECT 1 FROM audits WHERE id = ?`, id); err != nil || others {
				return err
			}
		} else if err != nil {
			return err
		}
		if stored.rounds > 0 {
			return ErrFinished
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO removed_audits (company_id, id, removed_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
			who.CompanyID, id, db.Time(s.now())); err != nil || !found {
			return err
		}
		for _, told := range s.removed {
			if err := told(ctx, tx, who.CompanyID, id); err != nil {
				return err
			}
		}
		files, err := filesOf(ctx, tx, id)
		if err != nil {
			return err
		}
		var ids []string
		for _, file := range files {
			ids = append(ids, file.ID)
		}
		if err := DropFiles(ctx, tx, who.CompanyID, ids, s.now()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM actions WHERE audit_id = ?`, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM audits WHERE id = ?`, id) // its answers go with it
		return err
	})
	if err == nil && !found {
		return ErrNotFound
	}
	return err
}
