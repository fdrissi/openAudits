// Package results works out every figure about more than one audit. What a figure means is said once, here:
//
// An audit counts when it is finished, which one that has to be approved is only after that, is not in the archive, and
// is at a site and of a checklist whose results the person may see. It belongs to the day it was done, in the time zone
// of its site.
//
// The average score is the plain average of the scores of the audits, which are whole percents. One in which nothing was
// scored is left out of it, and counted apart.
//
// The share that failed is of the answers that passed or failed. N/A is in neither.
//
// A question failed again when it failed more than once in the last four audits of its checklist at a site.
//
// Every percent is rounded once, at the end, to the nearest one with a half going up. A change is the difference of the
// two percents that are shown, in points. Without one of them there is none.
package results

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

// ErrNotFound is for a question or a grouping that is not there for this person.
var ErrNotFound = errors.New("there are no such results")

type Service struct {
	db  *db.DB
	now func() time.Time
}

func New(database *db.DB, now func() time.Time) *Service {
	return &Service{db: database, now: now}
}

// Asked says which audits figures are of.
type Asked struct {
	Kind   model.PeriodKind
	Dates  model.DayRange
	Filter model.AuditFilter
}

// at is one moment of the database, so that all figures of a page fit together, for one person and one filter.
type at struct {
	context.Context
	*sql.Tx
	who access.Person
	// fits is a condition for the audits a of a version v at a site s that the person may see and that the filter means.
	// Their status is not in it.
	fits string
	args []any
}

// look runs work in one moment of the database.
func (s *Service) look(ctx context.Context, who access.Person, filter model.AuditFilter, work func(at) error) error {
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	a := at{Context: ctx, Tx: tx, who: who}
	a.fits, a.args = scope(who, filter)
	return work(a)
}

// scope is the condition of at.fits.
func scope(who access.Person, filter model.AuditFilter) (string, []any) {
	covered, args := who.Filter(model.MaySeeResults, `a.site_id`, `v.checklist_id`)
	narrow, more := audits.Narrow(filter)
	return `a.company_id = ? AND a.archived_at IS NULL AND ` + covered + narrow, slices.Concat([]any{who.CompanyID}, args, more)
}

// from has the tables that at.fits needs.
const from = ` FROM audits a
	JOIN checklist_versions v ON v.id = a.checklist_version_id
	JOIN sites s ON s.id = a.site_id`

const counts = ` WHERE a.status = 'finished' AND `

// periods works out the days for the day that it is now in a time zone.
func (s *Service) periods(asked Asked, zone *time.Location) (model.Periods, error) {
	return PeriodsOf(asked.Kind, asked.Dates, s.now().In(zone).Format(time.DateOnly))
}

// counted says what is left out of the figures. Without days it is of all time.
func (a at) counted(days *model.DayRange) (model.Counted, error) {
	out := model.Counted{Limited: !a.who.SeesAllOf(access.Thing{})}
	where, args := ` WHERE a.status IN ('waiting', 'sent_back') AND `+a.fits, a.args
	if days != nil {
		where, args = where+` AND a.audit_date BETWEEN ? AND ?`, slices.Concat(args, []any{days.From, days.To})
	}
	err := a.QueryRowContext(a, `SELECT count(*) FILTER (WHERE a.status = 'waiting'), count(*) FILTER (WHERE a.status = 'sent_back')`+from+where, args...).Scan(&out.Waiting, &out.SentBack)
	return out, err
}

// audit is one that counts, with what the figures need of it. group is what an extra field says in it.
type audit struct {
	model.ResultRow
	checklistID, siteID, auditorID, group string
	passed                                int
}

const newestFirst = ` ORDER BY a.audit_date DESC, a.started_at DESC, a.id DESC`

// audits are the ones that count, newest first. more is another condition, and field an extra field to group them by.
func (a at) audits(field, more string, args ...any) ([]audit, error) {
	rows, err := a.QueryContext(a,
		`SELECT a.id, v.checklist_id, c.name, a.site_id, s.name, a.auditor_id, trim(u.first_name || ' ' || u.last_name), a.audit_date, a.score, a.result, a.passed, a.failed, a.not_applicable,
		   json_array_length(a.critical), iif(? = '', '', coalesce((SELECT value FROM audit_fields WHERE audit_id = a.id AND field_id = ?), ''))`+
			from+` JOIN checklists c ON c.id = v.checklist_id JOIN users u ON u.id = a.auditor_id`+counts+a.fits+more+newestFirst, slices.Concat([]any{field, field}, a.args, args)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []audit
	for rows.Next() {
		var r audit
		if err := rows.Scan(&r.ID, &r.checklistID, &r.ChecklistName, &r.siteID, &r.SiteName, &r.auditorID, &r.AuditorName, &r.Date, &r.Score, &r.Result, &r.passed, &r.Failed, &r.NotApplicable,
			&r.Critical, &r.group); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// both are the audits of a period and of the one before.
func (a at) both(periods model.Periods, field string) (this, before []audit, err error) {
	const during = ` AND a.audit_date BETWEEN ? AND ?`
	if this, err = a.audits(field, during, periods.This.From, periods.This.To); err == nil {
		before, err = a.audits(field, during, periods.Before.From, periods.Before.To)
	}
	return this, before, err
}

// average is that of whole percents.
func average(scores ...*int) *int {
	sum, n := 0, 0
	for _, score := range scores {
		if score != nil {
			sum, n = sum+*score, n+1
		}
	}
	if n == 0 {
		return nil
	}
	return new((2*sum + n) / (2 * n))
}

// share is how many of 100 are part when there are so many in all.
func share(part, all int) *int {
	if all == 0 {
		return nil
	}
	return new((200*part + all) / (2 * all))
}

func change(this, before *int) *int {
	if this == nil || before == nil {
		return nil
	}
	return new(*this - *before)
}

func figures(of []audit) model.Figures {
	out := model.Figures{Audits: len(of)}
	scores := make([]*int, 0, len(of))
	for _, a := range of {
		if a.Score == nil {
			out.WithoutScore++
		}
		scores = append(scores, a.Score)
		out.Passed += a.passed
		out.Failed += a.Failed
		out.NotApplicable += a.NotApplicable
		out.Critical += a.Critical
	}
	out.Score = average(scores...)
	return out
}

func compared(this, before []audit) model.Compared {
	out := model.Compared{This: figures(this), Before: figures(before)}
	out.Change = change(out.This.Score, out.Before.Score)
	return out
}

// group is a part of the audits that have one thing in common.
type group struct {
	id, name     string
	this, before []audit
}

// grouped splits the audits by what key returns, by name.
func grouped(this, before []audit, key func(audit) (id, name string)) []group {
	found := map[string]*group{}
	of := func(a audit) *group {
		id, name := key(a)
		if found[id] == nil {
			found[id] = &group{id: id, name: name}
		}
		return found[id]
	}
	for _, a := range this {
		g := of(a)
		g.this = append(g.this, a)
	}
	for _, a := range before {
		g := of(a)
		g.before = append(g.before, a)
	}
	out := make([]group, 0, len(found))
	for _, g := range found {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b group) int { return byName(a.name, b.name, a.id, b.id) })
	return out
}

func byName(a, b, idA, idB string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(idA, idB))
}

func bySite(a audit) (string, string) { return a.siteID, a.SiteName }

// scores compares the average scores of groups.
func scores(groups []group) []model.ComparedRow {
	out := make([]model.ComparedRow, 0, len(groups))
	for _, g := range groups {
		c := compared(g.this, g.before)
		out = append(out, model.ComparedRow{ID: g.id, Name: g.name, This: c.This.Score, Before: c.Before.Score, Change: c.Change, Of: c.This.Audits - c.This.WithoutScore, OfBefore: c.Before.Audits - c.Before.WithoutScore})
	}
	return lowestFirst(out)
}

// lowestFirst sorts what is by name already. The ones with nothing in this period come last.
func lowestFirst(rows []model.ComparedRow) []model.ComparedRow {
	slices.SortStableFunc(rows, func(a, b model.ComparedRow) int {
		if a.This == nil || b.This == nil {
			return cmp.Compare(none(a.This), none(b.This))
		}
		return cmp.Compare(*a.This, *b.This)
	})
	return rows
}

func none(percent *int) int {
	if percent == nil {
		return 1
	}
	return 0
}

// first returns the first ones of a list, and never nil.
func first[T any](list []T, count int) []T {
	return append([]T{}, list[:min(len(list), max(count, 0))]...)
}

func resultRows(of []audit) []model.ResultRow {
	out := []model.ResultRow{}
	for _, a := range of {
		out = append(out, a.ResultRow)
	}
	return out
}
