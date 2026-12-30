package httpapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/checklists"
	"audit/internal/companies"
	"audit/internal/mail"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/schedule"
)

func (s *server) bootstrap(w http.ResponseWriter, r *http.Request, user auth.User) error {
	ctx := r.Context()
	// One transaction, so that the parts belong together.
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var out model.Bootstrap
	if out.Company, err = companies.Get(ctx, tx, user.Who.CompanyID); err != nil {
		return err
	}
	// Somebody can do a planned audit at a site, or with a checklist, that they have no access to otherwise.
	if out.Occurrences, err = schedule.Mine(ctx, tx, user.Who, s.now()); err != nil {
		return err
	}
	var sites, lists []string
	for _, o := range out.Occurrences {
		sites, lists = append(sites, o.SiteID), append(lists, o.ChecklistID)
	}
	if out.Sites, err = companies.Sites(ctx, tx, user.Who, sites); err != nil {
		return err
	}
	if out.People, err = companies.People(ctx, tx, user.Who.CompanyID); err != nil {
		return err
	}
	if out.Departments, err = companies.Departments(ctx, tx, user.Who, sites); err != nil {
		return err
	}
	if out.Fixers, err = companies.Fixers(ctx, tx, user.Who.CompanyID); err != nil {
		return err
	}
	if out.Priorities, err = companies.Priorities(ctx, tx, user.Who, lists); err != nil {
		return err
	}
	if out.ExtraFields, err = companies.ExtraFields(ctx, tx, user.Who, lists); err != nil {
		return err
	}
	if out.Checklists, err = checklists.Current(ctx, tx, user.Who, lists); err != nil {
		return err
	}
	if out.SiteRecipients, err = mail.SiteRecipients(ctx, tx, user.Who, sites); err != nil {
		return err
	}
	if out.Deliveries, err = mail.Deliveries(ctx, tx, user.Who.CompanyID, out.Checklists); err != nil {
		return err
	}
	if out.Designs, err = audits.Designs(ctx, tx, out.Checklists); err != nil {
		return err
	}
	if out.Approvals, err = audits.OwnApprovals(ctx, tx, user.Who); err != nil {
		return err
	}
	if out.Away, err = audits.Away(ctx, tx, user.Who, s.now()); err != nil {
		return err
	}
	if out.Messages, err = messages.Mine(ctx, tx, user.Who, s.now()); err != nil {
		return err
	}
	return writeTagged(w, r, out)
}

// writeTagged answers with a value that a client asks for again and again, and with nothing when it has it already.
func writeTagged(w http.ResponseWriter, r *http.Request, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	// A weak tag: it is the same for the compressed answer and the plain one.
	tag := `W/"` + hex.EncodeToString(sum[:16]) + `"`
	// The browser keeps a copy but asks every time whether it is still right.
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "Cookie")
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.Header().Add("Vary", "Accept-Encoding") // as on the answer itself
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	writeBody(w, http.StatusOK, body)
	return nil
}
