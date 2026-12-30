package setup

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
)

const (
	maxTag  = 60
	maxTags = 1000 // of one category
)

func tagCategories(ctx context.Context, q db.Queryer, companyID string) ([]model.TagCategoryRow, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, name, description, shown_on, archived_at IS NULL FROM tag_categories WHERE company_id = ? ORDER BY name_key, id`, companyID)
	list, err := scanAll(rows, err, func(rows *sql.Rows, c *model.TagCategoryRow) error {
		return rows.Scan(&c.ID, &c.Name, &c.Description, &c.ShownOn, &c.Active)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		rows, err := q.QueryContext(ctx, `SELECT id, name, archived_at IS NOT NULL FROM tags WHERE category_id = ? ORDER BY name_key, id`, list[i].ID)
		if list[i].Tags, err = scanAll(rows, err, func(rows *sql.Rows, t *model.Tag) error { return rows.Scan(&t.ID, &t.Name, &t.Archived) }); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// SaveTagCategory adds a category or changes it, together with its tags. A tag that is not in the list stays as it is.
// The problems of a tag are under its id.
func (s *Service) SaveTagCategory(ctx context.Context, who access.Person, id string, c model.TagCategoryDetails) (model.SetUp, error) {
	return s.change(ctx, who, forAll, "tag_categories", id, func(tx *sql.Tx, who access.Person, _ bool) error {
		c.Name = oneLine(c.Name)
		r := &audits.Refusal{}
		checkName(r, "name", c.Name)
		if c.Active {
			taken, err := nameTaken(ctx, tx, "tag_categories", who.CompanyID, id, c.Name)
			if err != nil {
				return err
			}
			if taken {
				r.Add("name", "Another category has this name.")
			}
		}
		checkLength(r, "description", c.Description, maxText)
		if !slices.Contains([]model.TagUse{model.TagUseSites, model.TagUsePeople, model.TagUseReports}, c.ShownOn) {
			r.Add("shownOn", "Choose what the tags are for.")
		}
		if len(c.Tags) > maxTags {
			r.Add("tags", "A category can have up to 1,000 tags.")
		}
		if err := result(r); err != nil {
			return err
		}

		now := db.Time(s.now())
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tag_categories (id, company_id, name, name_key, description, shown_on, archived_at, created_at, updated_at) VALUES (?, ?, ?, fold(?), ?, ?, iif(?, NULL, ?), ?, ?)
			 ON CONFLICT (id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key, description = excluded.description, shown_on = excluded.shown_on,
			   archived_at = iif(excluded.archived_at IS NULL, NULL, coalesce(archived_at, excluded.archived_at)), updated_at = excluded.updated_at`,
			id, who.CompanyID, c.Name, c.Name, c.Description, c.ShownOn, c.Active, now, now, now); err != nil {
			return err
		}
		// Two tags can swap their names, so none of them has one while they are written.
		for _, tag := range c.Tags {
			if _, err := tx.ExecContext(ctx, `UPDATE tags SET name_key = id WHERE id = ? AND category_id = ?`, tag.ID, id); err != nil {
				return err
			}
		}
		for _, tag := range c.Tags {
			if err := saveTag(ctx, tx, r, who.CompanyID, id, tag, now); err != nil {
				return err
			}
		}
		return result(r)
	})
}

func saveTag(ctx context.Context, tx *sql.Tx, r *audits.Refusal, companyID, categoryID string, tag model.Tag, now string) error {
	isNew, err := free(ctx, tx, companyID, "tags", tag.ID)
	if err != nil {
		return err
	}
	if !isNew {
		if ours, err := has(ctx, tx, `SELECT 1 FROM tags WHERE id = ? AND category_id = ?`, tag.ID, categoryID); err != nil {
			return err
		} else if !ours {
			return audits.ErrNotFound
		}
	}
	tag.Name = oneLine(tag.Name)
	if tag.Name == "" {
		r.Add(tag.ID, "Type a name.")
	}
	checkLength(r, tag.ID, tag.Name, maxTag)
	if !tag.Archived {
		var category string
		err := tx.QueryRowContext(ctx,
			`SELECT c.name FROM tags t JOIN tag_categories c ON c.id = t.category_id WHERE t.company_id = ? AND t.name_key = fold(?) AND t.id <> ? AND t.archived_at IS NULL`,
			companyID, tag.Name, tag.ID).Scan(&category)
		if err == nil {
			r.Add(tag.ID, "There is a tag with this name in "+category+".")
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if r.Fields[tag.ID] != "" {
		return nil
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO tags (id, company_id, category_id, name, name_key, archived_at, created_at, updated_at) VALUES (?, ?, ?, ?, fold(?), iif(?, ?, NULL), ?, ?)
		 ON CONFLICT (id) DO UPDATE SET name = excluded.name, name_key = excluded.name_key,
		   archived_at = iif(excluded.archived_at IS NULL, NULL, coalesce(archived_at, excluded.archived_at)), updated_at = excluded.updated_at`,
		tag.ID, companyID, categoryID, tag.Name, tag.Name, tag.Archived, now, now, now)
	return err
}

// usableTags are the tags that a site or a person can be given, with what they are for and the company as ? and ?.
const usableTags = `SELECT t.id FROM tags t JOIN tag_categories c ON c.id = t.category_id WHERE t.archived_at IS NULL AND c.archived_at IS NULL AND c.shown_on = ? AND t.company_id = ?`

// checkTags looks for tags that a site or a person cannot be given. The ones that they had before can stay.
func checkTags(ctx context.Context, tx *sql.Tx, r *audits.Refusal, companyID string, use model.TagUse, ids, before []string) error {
	wrong, err := has(ctx, tx, `SELECT 1 FROM json_each(?) j WHERE j.value NOT IN (SELECT value FROM json_each(?)) AND j.value NOT IN (`+usableTags+`)`,
		db.List(ids), db.List(before), use, companyID)
	if wrong {
		r.Add("tagIds", "Choose the tags from the list.")
	}
	return err
}

// setTags gives a site or a person these tags. One that they have and that nobody can choose now stays, for when it is
// brought back.
func setTags(ctx context.Context, tx *sql.Tx, companyID string, use model.TagUse, id string, tags []string) error {
	table, column := "site_tags", "site_id"
	if use == model.TagUsePeople {
		table, column = "user_tags", "user_id"
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+column+` = ? AND tag_id IN (`+usableTags+`)`, id, use, companyID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO `+table+` (`+column+`, tag_id) SELECT ?, value FROM json_each(?) WHERE true ON CONFLICT DO NOTHING`, id, db.List(tags))
	return err
}
