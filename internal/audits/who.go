package audits

import (
	"context"
	"time"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// The words are the same for a site that is not there and for one that somebody may not know about.
const (
	noSite      = "You do not have access to this site. Choose another one, or ask the person who manages access in your company."
	noChecklist = "You do not have access to this checklist. Choose another one, or ask the person who manages access in your company."
)

// own says whether an audit a belongs to a person. It takes that person twice.
const own = `(a.created_by = ? OR a.auditor_id = ?)`

// planned says whether an audit a was started from a planned one that a person was to do, whatever became of that. It takes that person twice.
const planned = `EXISTS (SELECT 1 FROM occurrences o WHERE o.id = a.occurrence_id AND o.company_id = a.company_id AND o.site_id = a.site_id
	AND EXISTS (SELECT 1 FROM schedule_versions w WHERE w.schedule_id = o.schedule_id AND w.checklist_id = v.checklist_id)
	AND (o.assigned_to = ? OR EXISTS (SELECT 1 FROM schedule_versions w JOIN schedule_people p ON p.version_id = w.id WHERE w.schedule_id = o.schedule_id AND p.user_id = ?)))`

// Seen is an SQL condition for the audits a that somebody may see: their own ones, the ones that their access covers,
// and where they may approve the ones that somebody had to approve.
func Seen(who access.Person, checklistColumn string) (string, []any) {
	covered, args := who.Filter(model.MaySeeResults, `a.site_id`, checklistColumn)
	if covered == `true` {
		return covered, nil
	}
	seen, args := `(`+own+` OR `+covered, append([]any{who.ID, who.ID}, args...)
	if who.May(model.MayApproveAudits) {
		approves, places := who.Filter(model.MayApproveAudits, `a.site_id`, checklistColumn)
		seen, args = seen+` OR `+approves+` AND EXISTS (SELECT 1 FROM audit_approvals p WHERE p.audit_id = a.id)`, append(args, places...)
	}
	return seen + `)`, args
}

// Sees says whether somebody may see an audit.
func Sees(ctx context.Context, q db.Queryer, who access.Person, id string) (bool, error) {
	seen, args := Seen(who, `v.checklist_id`)
	return has(ctx, q, `SELECT 1 FROM audits a JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ? AND a.company_id = ? AND `+seen, append([]any{id, who.CompanyID}, args...)...)
}

// Writes says why somebody may not add to an audit, or nothing. One of somebody else is as if it was not there.
func Writes(ctx context.Context, q db.Queryer, who access.Person, id string, now time.Time) error {
	mine, err := has(ctx, q, `SELECT 1 FROM audits a WHERE a.id = ? AND a.company_id = ? AND `+own, id, who.CompanyID, who.ID, who.ID)
	if err != nil {
		return err
	}
	if !mine {
		return ErrNotFound
	}
	return allowed(ctx, q, who, id, now)
}

// allowed says why somebody may not do an audit of theirs, or nothing. They may when their access covers it, or did when
// it was started and ended less than 30 days ago. A planned one that is theirs needs no site and checklist of their own.
func allowed(ctx context.Context, q db.Queryer, who access.Person, id string, now time.Time) error {
	var with access.Thing
	var started string
	var theirs bool
	if err := q.QueryRowContext(ctx,
		`SELECT a.site_id, coalesce(s.department_id, ''), v.checklist_id, a.started_at, `+planned+`
		 FROM audits a JOIN sites s ON s.id = a.site_id JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ?`, who.ID, who.ID, id).
		Scan(&with.Site, &with.Department, &with.Checklist, &started, &theirs); err != nil {
		return err
	}
	may := func(a access.Access, with access.Thing) bool {
		return a.May(model.MayDoAudits) && (theirs || a.Covers(with))
	}
	if may(who.Access, with) {
		return nil
	}
	before, was, err := access.Then(ctx, q, who, with, started, now)
	switch {
	case err != nil || may(before, was):
		return err
	case !who.May(model.MayDoAudits):
		return access.ErrNotAllowed
	case who.Covers(access.Thing{Site: with.Site, Department: with.Department}):
		return refuse("checklistVersionId", noChecklist)
	}
	return refuse("siteId", noSite)
}
