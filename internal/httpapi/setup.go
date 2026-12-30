package httpapi

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/companies"
	"audit/internal/model"
	"audit/internal/setup"
	"audit/internal/sheets"
)

func (s *server) getSetUp(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.setup.All(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) getStart(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.setup.Start(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) putStartAway(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.PutAway
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return answer(w, in, s.setup.PutStartAway(r.Context(), user.ID, in.Away))
}

func (s *server) saveDepartment(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.DepartmentDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveDepartment(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) archiveDepartment(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Archive
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveDepartment(r.Context(), user.Who, r.PathValue("id"), in.Archived)
	return answer(w, out, err)
}

func (s *server) saveFixer(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.FixerDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveFixer(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) archiveFixer(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Archive
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveFixer(r.Context(), user.Who, r.PathValue("id"), in.Archived)
	return answer(w, out, err)
}

func (s *server) saveTagCategory(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.TagCategoryDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveTagCategory(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) saveDesign(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ReportDesign
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveDesign(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) savePriority(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.PriorityDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SavePriority(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) archivePriority(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Archive
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchivePriority(r.Context(), user.Who, r.PathValue("id"), in.Archived)
	return answer(w, out, err)
}

func (s *server) saveField(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ExtraFieldDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveField(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) archiveField(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Archive
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveField(r.Context(), user.Who, r.PathValue("id"), in.Archived)
	return answer(w, out, err)
}

func (s *server) saveReportTag(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ReportTagDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveReportTag(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) archiveReportTag(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Archive
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveReportTag(r.Context(), user.Who, r.PathValue("id"), in.Archived)
	return answer(w, out, err)
}

func (s *server) switchWeekly(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.WeeklySwitch
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SwitchWeekly(r.Context(), user.Who, in.On)
	return answer(w, out, err)
}

func (s *server) getApprovalSetUp(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.setup.ApprovalSetUp(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) saveApprovalRule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveApprovalRule
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveApprovalRule(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) archiveApprovalRule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ArchiveRev
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveApprovalRule(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) checkApprovalRule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ApprovalRule
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.CheckApprovalRule(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) listSetUpSites(w http.ResponseWriter, r *http.Request, user auth.User) error {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	out, err := s.setup.Sites(r.Context(), user.Who, setup.SiteFilter{
		Search: q.Get("search"), TagID: q.Get("tag"), Archived: q.Get("archived") == "true", Page: page,
	})
	return answer(w, out, err)
}

func (s *server) saveSetUpSite(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SiteDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveSite(r.Context(), user.Who, r.PathValue("id"), in)
	if err == nil {
		s.queue.Wake() // for the schedule
	}
	return answer(w, out, err)
}

func (s *server) archiveSite(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Archive
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveSite(r.Context(), user.Who, r.PathValue("id"), in.Archived)
	if err == nil {
		s.queue.Wake() // for the schedule
	}
	return answer(w, out, err)
}

func (s *server) saveBranding(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Branding
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveBranding(r.Context(), user.Who, in)
	return answer(w, out, err)
}

// receiveLogo takes the raw bytes of a picture, with their SHA-256 in X-Content-Sha256.
func (s *server) receiveLogo(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readBytes(w, r, setup.MaxLogoSize)
	if err != nil {
		return err
	}
	out, err := s.setup.SaveLogo(r.Context(), user.Who, r.PathValue("id"), r.Header.Get("X-Content-Sha256"), data)
	return answer(w, out, setUpError(err))
}

func (s *server) openLogo(w http.ResponseWriter, r *http.Request, user auth.User) error {
	seen, args := audits.Seen(user.Who, `v.checklist_id`)
	sees, err := companies.SeesLogo(r.Context(), s.db.Read, user.Who, r.PathValue("id"), seen, args)
	if err != nil {
		return err
	}
	if !sees {
		return errNotFound
	}
	kind, logo, err := companies.Logo(r.Context(), s.db.Read, user.Who.CompanyID, r.PathValue("id"))
	return sendLogo(w, kind, logo, err)
}

// printingLogo gives a logo of a report to our own Chrome.
func (s *server) printingLogo(w http.ResponseWriter, r *http.Request) error {
	kind, logo, err := s.reports.PrintingLogo(r.Context(), r.Header.Get("X-Print-Token"), r.PathValue("id"), r.PathValue("logoId"))
	return sendLogo(w, kind, logo, err)
}

func sendLogo(w http.ResponseWriter, kind string, logo []byte, err error) error {
	if err != nil {
		return auditError(err)
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Length", strconv.Itoa(len(logo)))
	// What an id holds never changes.
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(logo) // fails only when the person has left
	return nil
}

func (s *server) importTemplate(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, err := sheetKind(r)
	if err != nil {
		return err
	}
	file, err := setup.Template(kind)
	return sendSheet(w, "Sites template", kind, file, err)
}

func sheetKind(r *http.Request) (sheets.Kind, error) {
	kind := sheets.Kind(r.URL.Query().Get("type"))
	if kind != sheets.Excel && kind != sheets.CSV {
		return "", errNotFound
	}
	return kind, nil
}

// checkImport, importSites and wrongRows each take the whole file, with its SHA-256 in X-Content-Sha256. Nothing of
// it is kept in between.
func (s *server) checkImport(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	out, err := s.setup.CheckImport(r.Context(), user.Who, user.TimeZone, data)
	return answer(w, out, err)
}

func (s *server) importSites(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	out, err := s.setup.Import(r.Context(), user.Who, user.TimeZone, r.URL.Query().Get("plan"), data)
	if err == nil {
		s.queue.Wake() // for the schedule
	}
	return answer(w, out, setUpError(err))
}

func (s *server) wrongRows(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	file, kind, err := s.setup.WrongRows(r.Context(), user.Who, user.TimeZone, data)
	return sendSheet(w, "Sites to correct", kind, file, err)
}

func readSheet(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	data, err := readBytes(w, r, sheets.MaxSize)
	if err == nil && len(data) <= sheets.MaxSize && !setup.Whole(data, r.Header.Get("X-Content-Sha256")) {
		err = setUpError(setup.ErrMismatch)
	}
	return data, err
}

// readBytes returns the bytes that were sent, and at most one more than there may be.
func readBytes(w http.ResponseWriter, r *http.Request, most int64) ([]byte, error) {
	var data bytes.Buffer
	body := http.MaxBytesReader(w, r.Body, 10*most)
	_, err := data.ReadFrom(io.LimitReader(body, most+1))
	if err != nil {
		return nil, setUpError(setup.ErrMismatch)
	}
	// What is left is read too. A browser that is cut off half way does not see the answer.
	io.Copy(io.Discard, body)
	return data.Bytes(), nil
}

func sendSheet(w http.ResponseWriter, name string, kind sheets.Kind, file []byte, err error) error {
	if err != nil {
		return auditError(err)
	}
	sheetHeaders(w, name, kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(file)))
	w.Write(file) // fails only when the person has left
	return nil
}

func sheetHeaders(w http.ResponseWriter, name string, kind sheets.Kind) {
	contentType := "text/csv; charset=utf-8"
	if kind == sheets.Excel {
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + "." + string(kind)}))
}

func setUpError(err error) error {
	switch {
	case errors.Is(err, setup.ErrMismatch):
		return refuse(http.StatusUnprocessableEntity, "mismatch", "The file did not arrive whole. Try again.")
	case errors.Is(err, setup.ErrChanged):
		return refuse(http.StatusConflict, "changed", "Something changed since you checked this file. Check it again before you add the sites.")
	}
	return err
}
