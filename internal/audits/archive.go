package audits

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

// Archived is told about an audit that was put in the archive or brought back, in the same transaction.
type Archived func(ctx context.Context, tx *sql.Tx, companyID, auditID string, status model.AuditStatus, archived bool) error

// OnArchive names one more who is told about audits that go to the archive or come back.
func (s *Service) OnArchive(told Archived) { s.archived = append(s.archived, told) }

// atOnce is how many audits one transaction puts in the archive, so that others do not wait long.
const atOnce = 100

// Archive puts finished reports in the archive, or brings them back. What cannot be is left out with the reason. One
// that is there already stays as it is.
func (s *Service) Archive(ctx context.Context, who access.Person, in model.ArchiveAudits) (model.ArchivedAudits, error) {
	out := model.ArchivedAudits{Done: []string{}, LeftOut: []model.LeftOut{}}
	for ids := range slices.Chunk(in.IDs, atOnce) {
		done, left := []string{}, []model.LeftOut{}
		err := access.Tx(ctx, s.db, who, access.Needs{model.MayRemoveAudits}, func(tx *sql.Tx, who access.Person) error {
			for _, id := range ids {
				err := s.archive(ctx, tx, who, id, in.Archived)
				if reason := Reason(err); reason != "" {
					name, err := NameFor(ctx, tx, who, id)
					if err != nil {
						return err
					}
					left = append(left, model.LeftOut{ID: id, Name: name, Reason: reason})
					continue
				}
				if err != nil {
					return err
				}
				done = append(done, id)
			}
			if in.Archived {
				return nil
			}
			// Whoever has to approve one that waits is asked again.
			return AskAgain(ctx, tx, who.CompanyID, s.now())
		})
		if err != nil {
			return out, err
		}
		out.Done, out.LeftOut = append(out.Done, done...), append(out.LeftOut, left...)
	}
	return out, nil
}

// Reason says in plain words why something is not done for one audit of several. It is empty for an error that is about
// more than that audit.
func Reason(err error) string {
	switch {
	case errors.Is(err, ErrNotFound):
		return "It is not there any more, or you have no access to it."
	case errors.Is(err, access.ErrNotAllowed):
		return "You may not do this with the audits of this site or checklist."
	case errors.Is(err, ErrOnPhone):
		return "Its auditor still works on it."
	case errors.Is(err, ErrArchived):
		return "It is archived."
	}
	return ""
}

// NameFor names an audit for a list with its checklist, site and date, or gives nothing for one that this person does not see.
func NameFor(ctx context.Context, q db.Queryer, who access.Person, id string) (string, error) {
	seen, err := Sees(ctx, q, who, id)
	if err != nil || !seen {
		return "", err
	}
	var name, date string
	err = q.QueryRowContext(ctx,
		`SELECT c.name || ', ' || s.name, a.audit_date FROM audits a JOIN sites s ON s.id = a.site_id JOIN checklist_versions v ON v.id = a.checklist_version_id JOIN checklists c ON c.id = v.checklist_id WHERE a.id = ?`, id).Scan(&name, &date)
	if err != nil {
		return "", err
	}
	day, err := time.Parse(time.DateOnly, date)
	return name + ", " + day.Format("2 Jan 2006"), err
}

func (s *Service) archive(ctx context.Context, tx *sql.Tx, who access.Person, id string, archived bool) error {
	m, a, err := closedFor(ctx, tx, who, id, model.MayRemoveAudits)
	if err != nil || m.archived == archived {
		return err
	}
	now := s.now()
	if archived {
		_, err = tx.ExecContext(ctx, `UPDATE audits SET archived_at = ?1, archived_by = ?2, updated_at = ?1 WHERE id = ?3`, db.Time(now), who.ID, id)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE audits SET archived_at = NULL, archived_by = NULL, updated_at = ? WHERE id = ?`, db.Time(now), id)
	}
	if err != nil {
		return err
	}
	if a.status == model.AuditStatusWaiting {
		if err := s.pause(ctx, tx, who.CompanyID, id, a.rounds, archived, now); err != nil {
			return err
		}
	}
	for _, told := range s.archived {
		if err := told(ctx, tx, who.CompanyID, id, a.status, archived); err != nil {
			return err
		}
	}
	return nil
}

// pause ends the links and the reminder of an audit that waits for approval, or has whoever is asked reminded again.
// AskAgain does the rest of that.
func (s *Service) pause(ctx context.Context, tx *sql.Tx, companyID, id string, round int, archived bool, now time.Time) error {
	if !archived {
		return jobs.Add(ctx, tx, RemindJob, remindKey(id, round), RemindPayload{companyID, id, round}, now.Add(remindAfter))
	}
	if _, err := jobs.Cancel(ctx, tx, remindKey(id, round)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM approval_links WHERE audit_id = ?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE audit_approvals SET asked_id = NULL WHERE audit_id = ? AND round = ?`, id, round)
	return err
}

// awayFor is a little longer than a phone keeps a finished audit.
const awayFor = 32 * 24 * time.Hour

// Away returns the audits of a person that were archived lately or deleted for good at any time. Their phone may still
// have them, and one that was deleted has no other way off it.
func Away(ctx context.Context, q db.Queryer, who access.Person, now time.Time) ([]string, error) {
	out := []string{}
	rows, err := q.QueryContext(ctx,
		`SELECT a.id FROM audits a WHERE a.company_id = ? AND a.archived_at > ? AND `+own+`
		 UNION SELECT d.id FROM deleted_audits d WHERE d.company_id = ? AND ? IN (SELECT value FROM json_each(d.own)) ORDER BY 1`,
		who.CompanyID, db.Time(now.Add(-awayFor)), who.ID, who.ID, who.CompanyID, who.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
