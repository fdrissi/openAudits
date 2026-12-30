package setup

import (
	"context"
	"database/sql"
	"slices"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
)

// Unnamed is what a company is called until somebody gives it its name.
const Unnamed = "My company"

// Start returns what the company has of all that it needs before its first audit, as far as somebody has access to it.
func (s *Service) Start(ctx context.Context, who access.Person) (out model.Start, err error) {
	checklists, which := who.Covered(``, `id`)
	sites, places := who.Covered(`id`, ``)
	// One transaction, so that the parts belong together.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	// A checklist without settings of its own mails to the people of the site.
	err = tx.QueryRowContext(ctx, `SELECT iif(c.name = ?, '', c.name),
		(SELECT count(*) FROM checklists WHERE company_id = c.id AND archived_at IS NULL AND current_version_id IS NULL AND `+checklists+`),
		(SELECT count(*) FROM checklists WHERE company_id = c.id AND archived_at IS NULL AND id IN (SELECT checklist_id FROM report_designs) AND `+checklists+`),
		(SELECT count(*) FROM users WHERE company_id = c.id AND disabled_at IS NULL),
		EXISTS (SELECT 1 FROM connections WHERE company_id = c.id AND kind = 'mail'),
		EXISTS (SELECT 1 FROM checklists l JOIN report_settings r ON r.checklist_id = l.id
			WHERE l.company_id = c.id AND l.archived_at IS NULL AND json_array_length(r."to") + json_array_length(r.cc) + json_array_length(r.bcc) > 0)
		OR EXISTS (SELECT 1 FROM site_recipients p JOIN sites s ON s.id = p.site_id WHERE p.company_id = c.id AND s.archived_at IS NULL)
			AND (SELECT coalesce(max(coalesce(r.site_recipients, 1)), 1) FROM checklists l LEFT JOIN report_settings r ON r.checklist_id = l.id
				WHERE l.company_id = c.id AND l.archived_at IS NULL)
		FROM companies c WHERE c.id = ?`, append(slices.Concat([]any{Unnamed}, which, which), who.CompanyID)...).Scan(&out.Company, &out.Drafts, &out.Designs, &out.People, &out.MailServer, &out.Recipients)
	if err != nil {
		return out, err
	}
	if out.Sites, err = some(ctx, tx, `name FROM sites WHERE company_id = ? AND archived_at IS NULL AND `+sites+` ORDER BY name_key`, append([]any{who.CompanyID}, places...)...); err != nil {
		return out, err
	}
	if out.Checklists, err = some(ctx, tx, `name FROM checklists WHERE company_id = ? AND archived_at IS NULL AND current_version_id IS NOT NULL AND `+checklists+` ORDER BY name_key`, append([]any{who.CompanyID}, which...)...); err != nil {
		return out, err
	}
	out.Fixers, err = some(ctx, tx, `iif(f.user_id IS NULL, f.name, trim(u.first_name || ' ' || u.last_name)) AS shown
		FROM fixers f LEFT JOIN users u ON u.id = f.user_id WHERE f.company_id = ? AND f.archived_at IS NULL ORDER BY fold(shown)`, who.CompanyID)
	return out, err
}

// some returns how many rows there are and the names of the first ones.
func some(ctx context.Context, q db.Queryer, query string, args ...any) (model.Some, error) {
	out := model.Some{Names: []string{}}
	rows, err := q.QueryContext(ctx, `SELECT count(*) OVER (), `+query+` LIMIT 3`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&out.Count, &name); err != nil {
			return out, err
		}
		out.Names = append(out.Names, name)
	}
	return out, rows.Err()
}

// PutStartAway takes the steps out of the menu of one person, or puts them back.
func (s *Service) PutStartAway(ctx context.Context, userID string, away bool) error {
	_, err := s.db.Write.ExecContext(ctx, `UPDATE users SET start_put_away = ?, updated_at = ? WHERE id = ?`, away, db.Time(s.now()), userID)
	return err
}
