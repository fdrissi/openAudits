package httpapi

import (
	"database/sql"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/companies"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/pdf"
	"audit/internal/schedule"
	"audit/internal/scoring"
	"audit/internal/setup"
	"audit/internal/validation"
)

// auditError turns what the audits say into an answer the person can read.
func auditError(err error) error {
	var refusal *audits.Refusal
	var missing *audits.MissingError
	var changed *actions.ConflictError
	var decided *audits.DecidedError
	var edited *audits.EditedError
	var deleted *audits.DeletedError
	var late *messages.TooLateError
	switch {
	case errors.Is(err, audits.ErrNotFound), errors.Is(err, companies.ErrNotFound):
		return errNotFound
	case errors.Is(err, access.ErrDisabled), errors.Is(err, auth.ErrNotSignedIn):
		return errNotSignedIn
	case errors.Is(err, access.ErrNotAllowed):
		return errNotAllowed
	case errors.Is(err, setup.ErrOwner):
		return errOwnerOnly
	case errors.Is(err, setup.ErrOwnAccess):
		return refuse(http.StatusForbidden, "not_allowed", "You cannot change what you may do yourself. Ask somebody else who manages people.")
	case errors.Is(err, setup.ErrMore):
		return refuse(http.StatusForbidden, "not_allowed", "This gives more than you may do yourself, so you cannot change it. Ask somebody who has all of it.")
	case errors.Is(err, setup.ErrEdited), errors.Is(err, messages.ErrEdited):
		return refuse(http.StatusConflict, "changed", "Somebody changed this in the meantime. Open it again and make your change there.")
	case errors.Is(err, companies.ErrNoNewSite):
		return refuse(http.StatusForbidden, "not_allowed", "You cannot add a site any more, because your access has changed. Ask the person who manages access in your company.")
	case errors.Is(err, audits.ErrFinished):
		return refuse(http.StatusConflict, "audit_finished", "This audit is finished, so it cannot change any more.")
	case errors.Is(err, audits.ErrOnPhone):
		return refuse(http.StatusConflict, "audit_open", "This audit is not finished, so its auditor still works on it. Try again after that.")
	case errors.Is(err, audits.ErrChanged):
		return refuse(http.StatusConflict, "audit_changed", "This audit was changed on another phone. Check it and sign it again.")
	case errors.Is(err, audits.ErrOwnAudit):
		return refuse(http.StatusForbidden, "own_audit", "This is your own audit, so somebody else has to decide about it.")
	case errors.Is(err, audits.ErrArchived):
		return refuse(http.StatusConflict, "audit_archived", "This report is archived. Bring it back first.")
	case errors.Is(err, audits.ErrNotArchived):
		return refuse(http.StatusConflict, "audit_not_archived", "This report is not archived any more. Archive it before you delete it.")
	case errors.Is(err, messages.ErrPublished):
		return refuse(http.StatusConflict, "message_published", "This message is published, so its words cannot change any more. Stop it and copy it to a new message.")
	case errors.Is(err, messages.ErrDraft):
		return refuse(http.StatusConflict, "message_draft", "This message is not published yet.")
	case errors.As(err, &late):
		return refuse(http.StatusConflict, "message_over", late.Message)
	case errors.As(err, &deleted):
		return refuse(http.StatusGone, "audit_deleted", deleted.ByName+" deleted this audit for good, so nothing of it can be sent any more.")
	case errors.As(err, &edited):
		e := refuse(http.StatusConflict, "audit_edited", "Somebody corrected this audit in the meantime. Look at it as it is now, and then change what is still needed.")
		e.Editing = &edited.Now
		return e
	case errors.As(err, &decided):
		e := refuse(http.StatusConflict, "decided", "Somebody decided about this audit already.")
		e.Decided = &decided.Approval
		return e
	case errors.Is(err, schedule.ErrChanged):
		return refuse(http.StatusConflict, "schedule_changed", "Somebody changed this schedule in the meantime. Open it again and make your change there.")
	case errors.Is(err, schedule.ErrOtherNow):
		return refuse(http.StatusConflict, "changed", "Something changed since you checked this file. Check it again before you add the schedules.")
	case errors.Is(err, schedule.ErrStopped):
		return refuse(http.StatusConflict, "schedule_stopped", "This schedule is stopped. Copy it to use it again.")
	case errors.Is(err, schedule.ErrOtherSites):
		return refuse(http.StatusForbidden, "not_allowed", "This schedule also has sites that you have no access to. Ask somebody with access to all of them to change it.")
	case errors.Is(err, schedule.ErrMoved):
		return refuse(http.StatusConflict, "occurrence_changed", "Somebody changed this audit in the meantime. Look at it as it is now, and then do what is still needed.")
	case errors.Is(err, schedule.ErrGone):
		return refuse(http.StatusConflict, "occurrence_gone", "The schedule has no audit at this site on this day any more, so nothing was changed.")
	case errors.Is(err, schedule.ErrOver):
		return refuse(http.StatusConflict, "occurrence_over", "The time for this audit has passed, so nothing about it can change any more.")
	case errors.Is(err, schedule.ErrArchived):
		return refuse(http.StatusConflict, "occurrence_archived", "The site or the checklist is archived. Bring it back first.")
	case errors.Is(err, schedule.ErrNotAllowed):
		return refuse(http.StatusForbidden, "not_allowed", "You cannot do this with this audit. Ask the person who set up the schedule.")
	case errors.Is(err, actions.ErrNotAllowed):
		return refuse(http.StatusForbidden, "not_allowed", "You cannot do this with this action. Ask the person who gave it.")
	case errors.As(err, &changed):
		e := refuse(http.StatusConflict, "action_changed", "Somebody changed this action in the meantime. Look at it as it is now, and then do what is still needed.")
		e.Action = &changed.Now
		return e
	case errors.As(err, &missing):
		e := refuse(http.StatusConflict, "missing", "Some answers or photos have not arrived yet. The app sends them again.")
		e.Missing = &missing.Missing
		return e
	case errors.As(err, &refusal):
		e := refuseFields(refusal.Fields)
		e.Message = refusal.First
		return e
	}
	return err
}

// answer writes the value, or the error when there is one.
func answer(w http.ResponseWriter, value any, err error) error {
	if err != nil {
		return auditError(err)
	}
	return writeJSON(w, http.StatusOK, value)
}

func (s *server) saveAudit(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.AuditDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	saved, err := s.audits.Save(r.Context(), user.Who, id, in)
	if err != nil {
		return auditError(err)
	}
	out := model.AuditSaved{AuditDetails: saved}
	out.Plan, err = s.schedule.Of(r.Context(), user.Who.CompanyID, id)
	return answer(w, out, err)
}

func (s *server) saveAnswer(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.AnswerChange
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.audits.SaveAnswer(r.Context(), user.Who, r.PathValue("id"), r.PathValue("questionId"), in)
	return answer(w, out, err)
}

func (s *server) saveAction(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ActionDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.audits.SaveAction(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) finishAudit(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Finish
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.audits.Finish(r.Context(), user.Who, r.PathValue("id"), in)
	if err == nil {
		s.queue.Wake()
		out.Plan, err = s.schedule.Of(r.Context(), user.Who.CompanyID, out.ID)
	}
	return answer(w, out, err)
}

func (s *server) rebuildReport(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.Rebuild(r.Context(), user.Who, r.PathValue("id"))
	s.queue.Wake()
	return answer(w, out, err)
}

func (s *server) deleteAudit(w http.ResponseWriter, r *http.Request, user auth.User) error {
	if err := s.audits.Delete(r.Context(), user.Who, r.PathValue("id")); err != nil {
		return auditError(err)
	}
	s.queue.Wake() // for the files it had
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) listAudits(w http.ResponseWriter, r *http.Request, user auth.User) error {
	filter, err := auditFilterOf(r)
	if err != nil {
		return err
	}
	out, err := s.audits.List(r.Context(), user.Who, filter, r.URL.Query().Get("after"))
	if errors.Is(err, audits.ErrNoPage) {
		return errNoList
	}
	return answer(w, out, err)
}

// maxFieldFilters is how many extra fields a list can be filtered by at once.
const maxFieldFilters = 20

// auditFilterOf reads which audits a request is about. The list, "select all" and the export all use it.
func auditFilterOf(r *http.Request) (model.AuditFilter, error) {
	query := r.URL.Query()
	f := model.AuditFilter{
		Search: query.Get("search"), From: query.Get("from"), To: query.Get("to"),
		DepartmentID: query.Get("department"), SiteID: query.Get("site"), ChecklistID: query.Get("checklist"), AuditorID: query.Get("auditor"),
		Status: model.AuditStatus(query.Get("status")), Result: model.AuditResult(query.Get("result")), Archived: query.Get("archived") == "1",
	}
	for name := range query {
		if id, is := strings.CutPrefix(name, "f."); is && query.Get(name) != "" {
			if f.Fields == nil {
				f.Fields = map[string]string{}
			}
			f.Fields[id] = query.Get(name)
		}
	}
	if days := query.Get("days"); days != "" {
		var err error
		if f.Days, err = strconv.Atoi(days); err != nil || f.Days < 1 {
			return f, errNoList
		}
	}
	return f, checkFilter(f)
}

func checkFilter(f model.AuditFilter) error {
	if f.Days < 0 || f.Days > audits.MaxDays {
		return errNoList
	}
	if len(f.Fields) > maxFieldFilters {
		return errNoList
	}
	for id, says := range f.Fields {
		if !audits.ValidID(id) || utf8.RuneCountInString(says) > validation.MaxFieldValue {
			return errNoList
		}
	}
	for _, day := range []string{f.From, f.To} {
		if day != "" && !validation.ValidDate(day) {
			return errNoList
		}
	}
	if !slices.Contains([]model.AuditStatus{"", model.AuditStatusInProgress, model.AuditStatusWaiting, model.AuditStatusSentBack, model.AuditStatusFinished}, f.Status) ||
		!slices.Contains([]model.AuditResult{"", model.AuditResultFailed, model.AuditResultNotFailed}, f.Result) {
		return errNoList
	}
	return nil
}

// auditIDs are the ids behind "Select all".
func (s *server) auditIDs(w http.ResponseWriter, r *http.Request, user auth.User) error {
	filter, err := auditFilterOf(r)
	if err != nil {
		return err
	}
	out, err := s.audits.IDs(r.Context(), user.Who, filter)
	return answer(w, out, err)
}

func (s *server) auditChoices(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.Choices(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) report(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.Report(r.Context(), user.Who, r.PathValue("id"))
	if err == nil {
		out.Fixed, err = s.actions.Fixed(r.Context(), who(user), out.ID)
	}
	if err == nil {
		out.Plan, err = s.schedule.Of(r.Context(), user.Who.CompanyID, out.ID)
	}
	return answer(w, out, err)
}

func (s *server) reportPDF(w http.ResponseWriter, r *http.Request, user auth.User) error {
	file, name, err := s.reports.Open(r.Context(), user.Who, r.PathValue("id"))
	switch {
	case errors.Is(err, pdf.ErrNotReady):
		w.Header().Set("Retry-After", "2")
		return writeJSON(w, http.StatusAccepted, map[string]string{"status": "making"})
	case errors.Is(err, pdf.ErrInProgress):
		return refuse(http.StatusConflict, "audit_in_progress", "Finish the audit first. The PDF is made after that.")
	case errors.Is(err, pdf.ErrFailed):
		return refuse(http.StatusServiceUnavailable, "pdf_failed", "The PDF could not be made. The app keeps trying, so come back later.")
	case errors.Is(err, pdf.ErrNoChrome):
		return refuse(http.StatusServiceUnavailable, "chrome_missing", "Google Chrome makes the PDF, and it is not on the server. Install it, or put its place in CHROME_PATH.")
	case err != nil:
		return auditError(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, "", info.ModTime(), file)
	return nil
}

// printing gives a report to our own Chrome, which has a token for it instead of a session.
func (s *server) printing(w http.ResponseWriter, r *http.Request) error {
	out, photos, err := s.reports.Printing(r.Context(), r.Header.Get("X-Print-Token"), r.PathValue("id"))
	if err == nil {
		w.Header().Set("X-Print-Token", photos)
	}
	return answer(w, out, err)
}

func (s *server) saveSite(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.NewSite
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	id := r.PathValue("id")
	if !audits.ValidID(id) {
		return errNotFound
	}
	site := model.Site{ID: id, Name: strings.TrimSpace(in.Name), Code: strings.TrimSpace(in.Code), Address: strings.TrimSpace(in.Address), TimeZone: user.TimeZone}
	fields := map[string]string{}
	for _, f := range []struct {
		field, value, empty string
		most                int
	}{
		{"name", site.Name, "Enter the name of the site.", 200},
		{"code", site.Code, "Enter a short code.", companies.MaxCode},
		{"address", site.Address, "Enter the address.", 500},
	} {
		if scoring.Blank(f.value) {
			fields[f.field] = f.empty
		} else if utf8.RuneCountInString(f.value) > f.most {
			fields[f.field] = "Use up to " + strconv.Itoa(f.most) + " characters."
		}
	}
	if len(fields) > 0 {
		return refuseFields(fields)
	}
	err := access.Tx(r.Context(), s.db, user.Who, nil, func(tx *sql.Tx, who access.Person) (err error) {
		site, err = companies.SaveSite(r.Context(), tx, who, site, s.now())
		return err
	})
	return answer(w, site, err)
}
