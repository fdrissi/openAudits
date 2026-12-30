package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/mail"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/validation"
)

const (
	maxPostcode = 20
	// sitesPerPage is one page of the list.
	sitesPerPage = 50
)

const (
	noPlace      = "You would have no access to this site. Choose a department that you have access to."
	noRecipients = "Only somebody who may see every report of this site can change who gets them."
)

// SiteFilter says which sites to list, from which page of the list on.
type SiteFilter struct {
	Search   string
	TagID    string
	Archived bool
	Page     int
}

// Sites returns one page of the sites that somebody has access to, by name.
func (s *Service) Sites(ctx context.Context, who access.Person, filter SiteFilter) (model.SiteList, error) {
	var out model.SiteList
	covered, places := who.Covered(`s.id`, ``)
	where, args := `s.company_id = ? AND (s.archived_at IS NOT NULL) = ? AND `+covered, append([]any{who.CompanyID, filter.Archived}, places...)
	for _, word := range strings.Fields(filter.Search) {
		where += ` AND instr(fold(s.name || ' ' || s.code || ' ' || s.address || ' ' || s.postcode), fold(?)) > 0`
		args = append(args, word)
	}
	if filter.TagID != "" {
		where += ` AND EXISTS (SELECT 1 FROM site_tags st WHERE st.site_id = s.id AND st.tag_id = ?)`
		args = append(args, filter.TagID)
	}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sites s WHERE `+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	out.Sites, err = siteRows(ctx, tx, who, `s.id IN (SELECT s.id FROM sites s WHERE `+where+` ORDER BY s.name_key, s.id LIMIT ? OFFSET ?)`,
		append(args, sitesPerPage, max(filter.Page, 0)*sitesPerPage)...)
	return out, err
}

// detailColumns are the site itself, for scanDetails.
const detailColumns = `s.id, s.archived_at IS NOT NULL, s.name, coalesce(s.department_id, ''), s.code, s.address, s.postcode, s.time_zone, s.latitude, s.longitude,
	coalesce(s.usual_fixer_id, ''),
	(SELECT json_group_object(kind, json(emails)) FROM (SELECT kind, json_group_array(email) AS emails FROM site_recipients WHERE site_id = s.id GROUP BY kind)),
	(SELECT json_group_array(tag_id) FROM site_tags WHERE site_id = s.id)`

func scanDetails(rows *sql.Rows, s *model.SiteRow, more ...any) error {
	var recipients, tags string
	if err := rows.Scan(append([]any{&s.ID, &s.Archived, &s.Name, &s.DepartmentID, &s.Code, &s.Address, &s.Postcode, &s.TimeZone, &s.Latitude, &s.Longitude,
		&s.UsualFixerID, &recipients, &tags}, more...)...); err != nil {
		return err
	}
	lists := map[model.RecipientKind][]string{}
	if err := json.Unmarshal([]byte(recipients), &lists); err != nil {
		return err
	}
	s.To, s.Cc, s.Bcc = unique(lists[model.RecipientTo]), unique(lists[model.RecipientCc]), unique(lists[model.RecipientBcc])
	return json.Unmarshal([]byte(tags), &s.TagIDs)
}

// siteRows returns sites with what the audits there say, of those that somebody may see.
func siteRows(ctx context.Context, q db.Queryer, who access.Person, where string, args ...any) ([]model.SiteRow, error) {
	seen, by := audits.Seen(who, `(SELECT checklist_id FROM checklist_versions WHERE id = a.checklist_version_id)`)
	rows, err := q.QueryContext(ctx,
		`SELECT `+detailColumns+`,
		   coalesce((SELECT trim(u.first_name || ' ' || u.last_name) FROM audits a JOIN users u ON u.id = a.auditor_id
		     WHERE a.site_id = s.id AND a.status = 'finished' AND a.archived_at IS NULL AND `+seen+` GROUP BY a.auditor_id ORDER BY count(*) DESC, max(a.audit_date) DESC, u.id LIMIT 1), ''),
		   coalesce(l.audit_date, ''), l.score, coalesce(l.result, 'none')
		 FROM sites s LEFT JOIN audits l
		   ON l.id = (SELECT a.id FROM audits a WHERE a.site_id = s.id AND a.status = 'finished' AND a.archived_at IS NULL AND `+seen+` ORDER BY a.audit_date DESC, a.finished_at DESC, a.id DESC LIMIT 1)
		 WHERE `+where+` ORDER BY s.name_key, s.id`, slices.Concat(by, by, args)...)
	return scanAll(rows, err, func(rows *sql.Rows, s *model.SiteRow) error {
		return scanDetails(rows, s, &s.UsualAuditor, &s.LastDate, &s.LastScore, &s.LastResult)
	})
}

func siteRow(ctx context.Context, tx *sql.Tx, who access.Person, id string) (model.SiteRow, error) {
	rows, err := siteRows(ctx, tx, who, `s.id = ?`, id)
	if err != nil {
		return model.SiteRow{}, err
	}
	if len(rows) == 0 {
		return model.SiteRow{}, audits.ErrNotFound
	}
	return rows[0], nil
}

// SaveSite adds a site or changes it. It has to be one that the person has access to, before and after.
func (s *Service) SaveSite(ctx context.Context, who access.Person, id string, d model.SiteDetails) (model.SiteRow, error) {
	var out model.SiteRow
	err := access.Tx(ctx, s.db, who, one, func(tx *sql.Tx, who access.Person) error {
		isNew, err := free(ctx, tx, who.CompanyID, "sites", id)
		if err != nil {
			return err
		}
		var before model.SiteRow
		if !isNew {
			if before, err = siteRow(ctx, tx, who, id); err != nil {
				return err
			}
			if !who.Covers(access.Thing{Site: id, Department: before.DepartmentID}) {
				return audits.ErrNotFound
			}
		}
		r := &audits.Refusal{}
		checkSite(r, &d)
		if !before.Archived {
			taken, err := nameTaken(ctx, tx, "sites", who.CompanyID, id, d.Name)
			if err != nil {
				return err
			}
			if taken {
				r.Add("name", "Another site has this name.")
			}
		}
		for _, chosen := range []struct{ field, table, id, before, message string }{
			{"departmentId", "departments", d.DepartmentID, before.DepartmentID, "Choose a department from the list."},
			{"usualFixerId", "fixers", d.UsualFixerID, before.UsualFixerID, "Choose a fixer from the list."},
		} {
			if chosen.id == "" {
				continue
			}
			ok, err := usable(ctx, tx, chosen.table, who.CompanyID, chosen.id, chosen.before)
			if err != nil {
				return err
			}
			if !ok {
				r.Add(chosen.field, chosen.message)
			}
		}
		if err := checkTags(ctx, tx, r, who.CompanyID, model.TagUseSites, d.TagIDs, before.TagIDs); err != nil {
			return err
		}
		if !who.Covers(access.Thing{Site: id, Department: d.DepartmentID}) {
			r.Add("departmentId", noPlace)
		}
		if !who.SeesAllOf(access.Thing{Site: id, Department: d.DepartmentID}) {
			for _, list := range []struct {
				field         string
				before, after []string
			}{{"to", before.To, d.To}, {"cc", before.Cc, d.Cc}, {"bcc", before.Bcc, d.Bcc}} {
				if !sameEmails(list.before, list.after) {
					r.Add(list.field, noRecipients)
				}
			}
		}
		if err := result(r); err != nil {
			return err
		}
		if err := writeSite(ctx, tx, who.CompanyID, id, isNew, d, s.now()); err != nil {
			return err
		}
		if err := mail.SetSiteRecipients(ctx, tx, who.CompanyID, id, d.To, d.Cc, d.Bcc); err != nil {
			return err
		}
		if err := setTags(ctx, tx, who.CompanyID, model.TagUseSites, id, d.TagIDs); err != nil {
			return err
		}
		if before.DepartmentID != d.DepartmentID {
			if err := s.askAgain(ctx, tx, who.CompanyID); err != nil {
				return err
			}
		}
		out, err = siteRow(ctx, tx, who, id)
		return err
	})
	return out, err
}

// sameEmails says whether two lists have the same emails, in whatever order.
func sameEmails(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// checkSite tidies the fields of a site and looks for what is wrong with each of them, whatever else there is.
func checkSite(r *audits.Refusal, d *model.SiteDetails) {
	d.Name, d.Code, d.Postcode, d.Address, d.TagIDs = oneLine(d.Name), oneLine(d.Code), oneLine(d.Postcode), oneLine(d.Address), unique(d.TagIDs)
	checkName(r, "name", d.Name)
	checkLength(r, "code", d.Code, companies.MaxCode)
	checkLength(r, "address", d.Address, maxText)
	checkLength(r, "postcode", d.Postcode, maxPostcode)
	// "Local" would be the zone of this server, whichever that is.
	if !validation.ValidTimeZone(d.TimeZone) {
		r.Add("timeZone", "Choose a time zone from the list.")
	}
	switch {
	case d.Latitude == nil && d.Longitude != nil:
		r.Add("latitude", "Type the latitude too.")
	case d.Latitude != nil && d.Longitude == nil:
		r.Add("longitude", "Type the longitude too.")
	}
	// The comparisons are this way round so that a value that is no number fails them.
	if d.Latitude != nil && !(*d.Latitude >= -90 && *d.Latitude <= 90) {
		r.Add("latitude", "Type a number from -90 to 90.")
	}
	if d.Longitude != nil && !(*d.Longitude >= -180 && *d.Longitude <= 180) {
		r.Add("longitude", "Type a number from -180 to 180.")
	}
	mail.CheckLists(r, &d.To, &d.Cc, &d.Bcc)
}

// writeSite writes what the table of the sites itself holds.
func writeSite(ctx context.Context, tx *sql.Tx, companyID, id string, isNew bool, d model.SiteDetails, now time.Time) error {
	if isNew {
		return companies.AddSite(ctx, tx, companyID, model.Site{
			ID: id, Name: d.Name, Code: d.Code, Address: d.Address, Postcode: d.Postcode, TimeZone: d.TimeZone,
			Latitude: d.Latitude, Longitude: d.Longitude, DepartmentID: d.DepartmentID, UsualFixerID: d.UsualFixerID,
		}, now)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO site_departments_before (site_id, department_id, ended_at) SELECT id, department_id, ? FROM sites WHERE id = ? AND department_id IS NOT nullif(?, '')`,
		db.Time(now), id, d.DepartmentID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sites SET name = ?, name_key = fold(?), code = ?, address = ?, postcode = ?, time_zone = ?, latitude = ?, longitude = ?,
		   department_id = nullif(?, ''), usual_fixer_id = nullif(?, ''), updated_at = ? WHERE id = ?`,
		d.Name, d.Name, d.Code, d.Address, d.Postcode, d.TimeZone, d.Latitude, d.Longitude, d.DepartmentID, d.UsualFixerID, db.Time(now), id); err != nil {
		return err
	}
	return schedule.Soon(ctx, tx, now) // its time zone says when an audit is due
}

// ArchiveSite archives a site or brings it back. An audit that is under way there goes on as before.
func (s *Service) ArchiveSite(ctx context.Context, who access.Person, id string, archived bool) (model.SiteRow, error) {
	var out model.SiteRow
	err := access.Tx(ctx, s.db, who, one, func(tx *sql.Tx, who access.Person) error {
		isNew, err := free(ctx, tx, who.CompanyID, "sites", id)
		if err != nil {
			return err
		}
		if isNew {
			return audits.ErrNotFound
		}
		covered, args := who.Covered(`id`, ``)
		if ours, err := has(ctx, tx, `SELECT 1 FROM sites WHERE id = ? AND `+covered, append([]any{id}, args...)...); err != nil {
			return err
		} else if !ours {
			return audits.ErrNotFound
		}
		if !archived {
			if err := checkBack(ctx, tx, "sites", "site", who.CompanyID, id); err != nil {
				return err
			}
		}
		if err := setArchived(ctx, tx, "sites", id, archived, s.now()); err != nil {
			return err
		}
		if err := schedule.Soon(ctx, tx, s.now()); err != nil {
			return err
		}
		if err := messages.Settle(ctx, tx, who.CompanyID, s.now()); err != nil {
			return err
		}
		out, err = siteRow(ctx, tx, who, id)
		return err
	})
	return out, err
}
