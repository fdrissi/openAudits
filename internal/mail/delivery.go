package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
)

// usual is how the reports of a checklist are mailed until somebody changes it.
func usual(checklistID string) model.Delivery {
	return model.Delivery{
		ChecklistID: checklistID, SiteRecipients: true, To: []string{}, Cc: []string{}, Bcc: []string{},
		Subject:   "[checklist], [site], [date]: [score]",
		Message:   "Hello,\nHere is the [checklist] report for [site]. The score is [score].\n[person]",
		AttachPDF: true, Highlights: true, Combined: true,
	}
}

const deliveryColumns = `site_recipients, "to", cc, bcc, subject, message, attach_pdf, highlights, combined`

func deliveryOf(ctx context.Context, q db.Queryer, companyID, checklistID string) (model.Delivery, error) {
	d := usual(checklistID)
	err := scanDelivery(q.QueryRowContext(ctx,
		`SELECT `+deliveryColumns+` FROM report_settings WHERE checklist_id = ? AND company_id = ?`, checklistID, companyID), &d)
	if errors.Is(err, sql.ErrNoRows) {
		return usual(checklistID), nil
	}
	return d, err
}

func scanDelivery(row interface{ Scan(...any) error }, d *model.Delivery) error {
	var to, cc, bcc string
	if err := row.Scan(&d.SiteRecipients, &to, &cc, &bcc, &d.Subject, &d.Message, &d.AttachPDF, &d.Highlights, &d.Combined); err != nil {
		return err
	}
	d.To, d.Cc, d.Bcc = nil, nil, nil
	return errors.Join(json.Unmarshal([]byte(to), &d.To), json.Unmarshal([]byte(cc), &d.Cc), json.Unmarshal([]byte(bcc), &d.Bcc))
}

// Deliveries returns how the reports of each of these checklists are mailed.
func Deliveries(ctx context.Context, q db.Queryer, companyID string, checklists []model.Checklist) ([]model.Delivery, error) {
	list := make([]model.Delivery, len(checklists))
	for i, c := range checklists {
		var err error
		if list[i], err = deliveryOf(ctx, q, companyID, c.ID); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// SaveDelivery changes how the reports of a checklist are mailed from now on. Whoever says where they go could send them
// to themselves, so it takes somebody who may see all of them.
func (s *Service) SaveDelivery(ctx context.Context, who access.Person, checklistID string, d model.Delivery) (model.Delivery, error) {
	d.ChecklistID = checklistID
	d.Subject, d.Message = strings.TrimSpace(oneLine(d.Subject)), lines(d.Message)
	r := &refusal{}
	CheckLists(&r.Refusal, &d.To, &d.Cc, &d.Bcc)
	if problem := validation.SubjectProblem(d.Subject); problem != "" {
		r.add("subject", problem)
	}
	if problem := validation.MessageProblem(d.Message); problem != "" {
		r.add("message", problem)
	}
	return d, access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		if !who.Covers(access.Thing{Checklist: checklistID}) {
			return audits.ErrNotFound
		}
		var known int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM checklists WHERE id = ? AND company_id = ?`, checklistID, who.CompanyID).Scan(&known)
		if errors.Is(err, sql.ErrNoRows) {
			return audits.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !who.SeesAllOf(access.Thing{Checklist: checklistID}) {
			return access.ErrNotAllowed
		}
		if len(r.Fields) > 0 {
			return &r.Refusal
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO report_settings (checklist_id, company_id, `+deliveryColumns+`, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (checklist_id) DO UPDATE SET site_recipients = excluded.site_recipients, "to" = excluded."to", cc = excluded.cc,
			 bcc = excluded.bcc, subject = excluded.subject, message = excluded.message, attach_pdf = excluded.attach_pdf,
			 highlights = excluded.highlights, combined = excluded.combined, updated_at = excluded.updated_at`,
			checklistID, who.CompanyID, d.SiteRecipients, list(d.To), list(d.Cc), list(d.Bcc), d.Subject, d.Message, d.AttachPDF, d.Highlights, d.Combined,
			db.Time(s.now()))
		return err
	})
}

// CheckLists looks for what is wrong with the emails in to, cc and bcc together.
func CheckLists(r *audits.Refusal, to, cc, bcc *[]string) {
	var all []model.Recipient
	for _, list := range []struct {
		field  string
		emails *[]string
	}{{"to", to}, {"cc", cc}, {"bcc", bcc}} {
		if *list.emails == nil {
			*list.emails = []string{}
		}
		for _, address := range *list.emails {
			all = append(all, model.Recipient{Email: address})
		}
		// With the ones before it, so that the field that has an email twice is the one that hears about it.
		if problem := validation.RecipientProblem(all); problem != "" {
			r.Add(list.field, problem)
			break
		}
	}
}

func list(emails []string) string {
	body, _ := json.Marshal(emails) // a list of texts cannot fail
	return string(body)
}

// AddSiteRecipient makes somebody a usual recipient of the reports of a site.
func AddSiteRecipient(ctx context.Context, q db.Queryer, companyID, siteID string, r model.Recipient) error {
	_, err := q.ExecContext(ctx, `INSERT INTO site_recipients (site_id, company_id, kind, email) VALUES (?, ?, ?, ?)`, siteID, companyID, r.Kind, r.Email)
	return err
}

// SetSiteRecipients makes these the usual recipients of the reports of a site, and nobody else.
func SetSiteRecipients(ctx context.Context, q db.Queryer, companyID, siteID string, to, cc, bcc []string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM site_recipients WHERE site_id = ? AND company_id = ?`, siteID, companyID); err != nil {
		return err
	}
	for _, list := range []struct {
		kind   model.RecipientKind
		emails []string
	}{{model.RecipientTo, to}, {model.RecipientCc, cc}, {model.RecipientBcc, bcc}} {
		for _, email := range list.emails {
			if err := AddSiteRecipient(ctx, q, companyID, siteID, model.Recipient{Kind: list.kind, Email: email}); err != nil {
				return err
			}
		}
	}
	return nil
}

// SiteRecipients returns the usual recipients of every site that somebody works with, and of these ones. Those in to
// come first.
func SiteRecipients(ctx context.Context, q db.Queryer, who access.Person, also []string) ([]model.SiteRecipient, error) {
	covered, args := who.Worked(`site_id`, ``)
	rows, err := q.QueryContext(ctx,
		`SELECT site_id, kind, email FROM site_recipients WHERE company_id = ? AND (`+covered+` OR site_id IN (SELECT value FROM json_each(?)))
		 ORDER BY site_id, kind = 'to' DESC, kind = 'cc' DESC, email`, append(append([]any{who.CompanyID}, args...), db.List(also))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.SiteRecipient{}
	for rows.Next() {
		var r model.SiteRecipient
		if err := rows.Scan(&r.SiteID, &r.Kind, &r.Email); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
