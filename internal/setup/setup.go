// Package setup holds what a company is set up with: its people and what they may do, departments, fixers, tags, priorities, sites and branding. Nothing here
// is ever deleted, only archived, because audits and reports point to it.
package setup

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/schedule"
)

const (
	maxName  = 200
	maxShort = 20
	maxText  = 500
)

var (
	// one is for what belongs to one site or checklist: it has to be one that the person has access to as well.
	one = access.Needs{model.MaySetUp}
	// forAll is for what the whole company uses.
	forAll = access.Needs{model.MaySetUp, model.MayEverywhere}
)

type Service struct {
	db    *db.DB
	now   func() time.Time
	plans *schedule.Service
	// reading lets one file be read at a time, because a file can fill a lot of memory once it is unpacked.
	reading chan struct{}
}

func New(database *db.DB, now func() time.Time) *Service {
	return &Service{db: database, now: now, plans: schedule.New(database, now), reading: make(chan struct{}, 1)}
}

// All returns the departments, the fixers, the tags and the rules of a company, as far as somebody has to do with them.
func (s *Service) All(ctx context.Context, who access.Person) (model.SetUp, error) {
	// One transaction, so that the parts belong together.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return model.SetUp{}, err
	}
	defer tx.Rollback()
	return all(ctx, tx, who)
}

func all(ctx context.Context, q db.Queryer, who access.Person) (out model.SetUp, err error) {
	if out.Departments, err = departments(ctx, q, who); err != nil {
		return out, err
	}
	if out.Fixers, err = fixers(ctx, q, who); err != nil {
		return out, err
	}
	if out.TagCategories, err = tagCategories(ctx, q, who.CompanyID); err != nil {
		return out, err
	}
	if out.Priorities, err = priorities(ctx, q, who); err != nil {
		return out, err
	}
	if out.ExtraFields, err = extraFields(ctx, q, who); err != nil {
		return out, err
	}
	if out.ReportTags, err = reportTags(ctx, q, who); err != nil {
		return out, err
	}
	if out.Checklists, err = checklistChoices(ctx, q, who); err != nil {
		return out, err
	}
	out.Weekly, err = weekly(ctx, q, who.CompanyID)
	return out, err
}

// change changes one row of a table and returns everything as it is after that.
func (s *Service) change(ctx context.Context, who access.Person, needs access.Needs, table, id string, work func(tx *sql.Tx, who access.Person, isNew bool) error) (model.SetUp, error) {
	var out model.SetUp
	err := access.Tx(ctx, s.db, who, needs, func(tx *sql.Tx, who access.Person) error {
		isNew, err := free(ctx, tx, who.CompanyID, table, id)
		if err != nil {
			return err
		}
		if err := work(tx, who, isNew); err != nil {
			return err
		}
		out, err = all(ctx, tx, who)
		return err
	})
	return out, err
}

// free says whether an id that a browser made is not used yet. It is ErrNotFound when another company has it.
func free(ctx context.Context, tx *sql.Tx, companyID, table, id string) (bool, error) {
	if !audits.ValidID(id) {
		return false, audits.ErrNotFound
	}
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT company_id FROM `+table+` WHERE id = ?`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err == nil && owner != companyID {
		err = audits.ErrNotFound
	}
	return false, err
}

func has(ctx context.Context, q db.Queryer, query string, args ...any) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (`+query+`)`, args...).Scan(&found)
	return found, err
}

// nameTaken says whether something else in use has this name.
func nameTaken(ctx context.Context, q db.Queryer, table, companyID, id, name string) (bool, error) {
	return has(ctx, q, `SELECT 1 FROM `+table+` WHERE company_id = ? AND name_key = fold(?) AND id <> ? AND archived_at IS NULL`, companyID, name, id)
}

// usable says whether a row can be chosen: it is one of this company, and in use unless it was chosen before.
func usable(ctx context.Context, q db.Queryer, table, companyID, id, before string) (bool, error) {
	return has(ctx, q, `SELECT 1 FROM `+table+` WHERE company_id = ? AND id = ? AND (archived_at IS NULL OR id = ?)`, companyID, id, before)
}

func setArchived(ctx context.Context, tx *sql.Tx, table, id string, archived bool, now time.Time) error {
	at := any(nil)
	if archived {
		at = db.Time(now)
	}
	_, err := tx.ExecContext(ctx, `UPDATE `+table+` SET archived_at = iif(?, coalesce(archived_at, ?), NULL), updated_at = ? WHERE id = ?`, archived, at, db.Time(now), id)
	return err
}

// oneLine takes the spaces and line ends off a text that has one line.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func checkName(r *audits.Refusal, field, name string) {
	if name == "" {
		r.Add(field, "Type a name.")
	}
	checkLength(r, field, name, maxName)
}

func checkLength(r *audits.Refusal, field, text string, most int) {
	if utf8.RuneCountInString(text) > most {
		r.Add(field, "Use up to "+strconv.Itoa(most)+" characters.")
	}
}

// result is the refusal as an error, or nil when nothing is wrong.
func result(r *audits.Refusal) error {
	if len(r.Fields) == 0 {
		return nil
	}
	return r
}

func refuse(field, message string) error {
	r := &audits.Refusal{}
	r.Add(field, message)
	return r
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

// unique leaves out what is there twice. It never returns nil, which would be null in JSON.
func unique[T comparable](ids []T) []T {
	out := []T{}
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
