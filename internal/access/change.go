package access

import (
	"context"
	"database/sql"
	"time"

	"audit/internal/db"
	"audit/internal/model"
)

// Changed is what somebody had before a change and what they have after it. Somebody new had nothing.
type Changed struct {
	ID            string
	Before, After Access
}

// Change does work that can change what some people may do. What they had before is kept for the audits that their
// phones started with it. which is a condition for the users u, before and after the work.
func Change(ctx context.Context, tx *sql.Tx, now time.Time, which string, args []any, work func() error) ([]Changed, error) {
	had, _, err := columns(ctx, tx, which, args)
	if err != nil {
		return nil, err
	}
	if err := work(); err != nil {
		return nil, err
	}
	have, order, err := columns(ctx, tx, which, args)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM access_before WHERE ended_at < ?`, db.Time(now.Add(-Keeps))); err != nil {
		return nil, err
	}
	all := make([]Changed, len(order))
	for i, id := range order {
		all[i].ID = id
		if all[i].After, err = Read(have[id]); err != nil {
			return nil, err
		}
		before, known := had[id]
		if !known {
			continue
		}
		if all[i].Before, err = Read(before); err != nil {
			return nil, err
		}
		if before == have[id] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO access_before (user_id, access, ended_at) VALUES (?, ?, ?)`, id, before, db.Time(now)); err != nil {
			return nil, err
		}
	}
	return all, nil
}

func columns(ctx context.Context, q db.Queryer, which string, args []any) (map[string]string, []string, error) {
	rows, err := q.QueryContext(ctx, `SELECT u.id, `+Column+` FROM users u WHERE `+which+` ORDER BY u.id`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	all, order := map[string]string{}, []string{}
	for rows.Next() {
		var id, column string
		if err := rows.Scan(&id, &column); err != nil {
			return nil, nil, err
		}
		all[id], order = column, append(order, id)
	}
	return all, order, rows.Err()
}

// OfRule is what a rule gives to somebody who uses every part of the app.
func OfRule(r model.AccessRule) Access { return OfRole([]model.AccessRule{r}) }

// OfRole is the same for the rules of a role.
func OfRole(rules []model.AccessRule) Access {
	return Of(model.Access{Parts: []model.Part{model.PartApp, model.PartWeb, model.PartResults}, Rules: rules})
}

// Wherever is a with the sites and checklists of b.
func (a Access) Wherever(b Access) Access {
	a.places, a.sites, a.checklists = b.places, b.sites, b.checklists
	return a
}

// AllWithin says for each of these whether it is Within what somebody has.
func AllWithin(ctx context.Context, q db.Queryer, by Access, these []Access) ([]bool, error) {
	out := make([]bool, len(these))
	var sites []string
	if !by.owner {
		sites = by.Sites()
		for _, a := range these {
			sites = append(sites, a.Sites()...)
		}
	}
	departments, err := departmentsOf(ctx, q, sites)
	for i, a := range these {
		out[i] = err == nil && a.Within(by, departments)
	}
	return out, err
}

func departmentsOf(ctx context.Context, q db.Queryer, sites []string) (map[string]string, error) {
	departments := map[string]string{}
	if len(sites) == 0 {
		return departments, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT id, department_id FROM sites WHERE id IN (SELECT value FROM json_each(?)) AND department_id IS NOT NULL`, db.List(sites))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var site, department string
		if err := rows.Scan(&site, &department); err != nil {
			return nil, err
		}
		departments[site] = department
	}
	return departments, rows.Err()
}
