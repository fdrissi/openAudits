package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/downloads"
	"audit/internal/mail"
	"audit/internal/model"
	"audit/internal/sheets"
)

func (s *server) getEditing(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.Editing(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) editAudit(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.EditAudit
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.audits.Edit(r.Context(), user.Who, r.PathValue("id"), in)
	s.queue.Wake()
	return answer(w, out, err)
}

func (s *server) archiveAudits(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ArchiveAudits
	if err := readJSONUpTo(w, r, manyIDs, &in); err != nil {
		return err
	}
	out, err := s.audits.Archive(r.Context(), user.Who, in)
	s.queue.Wake()
	return answer(w, out, err)
}

func (s *server) getDeletion(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.Deletion(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) deleteForGood(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.DeleteAudit
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.audits.DeleteForGood(r.Context(), user.Who, r.PathValue("id"), in); err != nil {
		return auditError(err)
	}
	s.queue.Wake() // for the files it had
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// askEmails says what would go out if these reports were emailed again.
func (s *server) askEmails(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ReportIDs
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.mail.UsualEmails(r.Context(), user.Who, in.IDs)
	return emailsAnswer(w, out, err)
}

func (s *server) emailAgain(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.EmailAgain
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.mail.EmailAgain(r.Context(), user.Who, in.Emails)
	s.queue.Wake()
	return emailsAnswer(w, out, err)
}

func emailsAnswer(w http.ResponseWriter, out model.ReportEmails, err error) error {
	if errors.Is(err, mail.ErrTooMany) {
		return refuse(http.StatusUnprocessableEntity, "too_many", "Up to "+strconv.Itoa(audits.MaxTogether)+" reports can be emailed at once. Select fewer.")
	}
	return answer(w, out, err)
}

func checkWhat(what model.ExportWhat) error {
	if !slices.Contains([]model.ExportWhat{model.ExportWhatSummary, model.ExportWhatAnswers}, what) {
		return errNotFound
	}
	return nil
}

// exportSize says how many rows the export of a filter has, before somebody asks for it.
func (s *server) exportSize(w http.ResponseWriter, r *http.Request, user auth.User) error {
	filter, err := auditFilterOf(r)
	if err != nil {
		return err
	}
	out, err := s.audits.ExportSize(r.Context(), user.Who, filter)
	return answer(w, out, err)
}

// exportAudits sends an export that is short enough to wait for.
func (s *server) exportAudits(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, err := sheetKind(r)
	if err != nil {
		return err
	}
	what := model.ExportWhat(r.URL.Query().Get("what"))
	if err := checkWhat(what); err != nil {
		return err
	}
	filter, err := auditFilterOf(r)
	if err != nil {
		return err
	}
	size, err := s.audits.ExportSize(r.Context(), user.Who, filter)
	if err != nil {
		return err
	}
	if downloads.Rows(size, what) > downloads.AtOnce {
		return refuse(http.StatusConflict, "export_large", "There are more reports by now, so this export takes a moment. Ask for it again.")
	}
	name := "Reports "
	if what == model.ExportWhatAnswers {
		name = "Answers "
	}
	sheetHeaders(w, name+s.now().In(zoneOf(user)).Format(time.DateOnly), kind)
	return s.audits.Export(r.Context(), user.Who, filter, what, kind, w, func(int, int) error { return nil })
}

func (s *server) askDownload(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.DownloadRequest
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	switch in.Kind {
	case model.DownloadKindPDFs, model.DownloadKindPhotos:
		if in.Kind == model.DownloadKindPhotos && !(access.Needs{model.MaySeeResults}).Met(user.Who.Access) {
			return errNotAllowed
		}
		in.Filter, in.What, in.Type = nil, "", ""
	case model.DownloadKindExport:
		in.IDs = nil
		if in.Filter == nil || !slices.Contains([]sheets.Kind{sheets.Excel, sheets.CSV}, sheets.Kind(in.Type)) {
			return errNotFound
		}
		if err := errors.Join(checkWhat(in.What), checkFilter(*in.Filter)); err != nil {
			return err
		}
	default:
		return errNotFound
	}
	out, err := s.downloads.Ask(r.Context(), user.Who, r.PathValue("id"), in)
	if errors.Is(err, downloads.ErrTooMany) && in.Kind == model.DownloadKindPhotos {
		return refuse(http.StatusUnprocessableEntity, "too_many", "One file has up to "+strconv.Itoa(audits.MaxTogether)+" photos. Select fewer.")
	}
	if err != nil {
		return downloadError(err)
	}
	s.queue.Wake()
	return answer(w, out, nil)
}

func (s *server) listDownloads(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.downloads.List(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) openDownload(w http.ResponseWriter, r *http.Request, user auth.User) error {
	file, name, err := s.downloads.Open(r.Context(), user.Who, r.PathValue("id"))
	if err != nil {
		return downloadError(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, "", info.ModTime(), file)
	return nil
}

func (s *server) removeDownload(w http.ResponseWriter, r *http.Request, user auth.User) error {
	if err := s.downloads.Remove(r.Context(), user.Who, r.PathValue("id")); err != nil {
		return err
	}
	s.queue.Wake()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func downloadError(err error) error {
	switch {
	case errors.Is(err, downloads.ErrNotFound):
		return refuse(http.StatusNotFound, "not_found", "This file is not there any more. Make it again.")
	case errors.Is(err, downloads.ErrBusy):
		return refuse(http.StatusConflict, "download_busy", "Your last file of this kind is still being made. Wait for it, or stop it.")
	case errors.Is(err, downloads.ErrLessAccess):
		return refuse(http.StatusForbidden, "download_access", downloads.LessAccess)
	case errors.Is(err, downloads.ErrTooMany):
		return refuse(http.StatusUnprocessableEntity, "too_many", "One file has up to "+strconv.Itoa(audits.MaxTogether)+" PDFs. Select fewer reports.")
	case errors.Is(err, downloads.ErrTooLong):
		return refuse(http.StatusUnprocessableEntity, "too_long", "This is more than fits on one sheet. Use the filters to export less at once.")
	case errors.Is(err, downloads.ErrNothing):
		return refuse(http.StatusUnprocessableEntity, "nothing", "There is nothing to put in the file.")
	}
	return err
}
