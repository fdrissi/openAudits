package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/checklists"
	"audit/internal/files"
	"audit/internal/model"
	"audit/internal/setup"
)

func (s *server) listChecklists(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.checklists.List(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) makeChecklist(w http.ResponseWriter, r *http.Request, user auth.User) error {
	if err := slowUpload(w); err != nil {
		return err
	}
	var in model.NewChecklist
	if err := readJSONUpTo(w, r, maxWithFile, &in); err != nil {
		return err
	}
	if in.CopyOf != "" && in.Starter != "" || in.File != nil && in.CopyOf+in.Starter != "" {
		return refuse(http.StatusBadRequest, "bad_request", "A checklist can be made from one thing only.")
	}
	if in.File != nil && !setup.Whole(in.File.Content, in.File.SHA256) {
		return setUpError(setup.ErrMismatch)
	}
	out, err := s.checklists.Make(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, draftError(err))
}

func (s *server) listStarters(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.checklists.Starters(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) checklistTemplate(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, err := sheetKind(r)
	if err != nil {
		return err
	}
	file, err := checklists.Template(kind)
	return sendSheet(w, "Checklist template", kind, file, err)
}

func (s *server) exportChecklist(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, err := sheetKind(r)
	if err != nil {
		return err
	}
	name, file, err := s.checklists.Export(r.Context(), user.Who, r.PathValue("id"), kind)
	return sendSheet(w, name, kind, file, err)
}

// lookAtFile takes a whole file, with its SHA-256 in X-Content-Sha256 and its name in X-File-Name. Nothing of it is
// kept: the request that makes the checklist brings it again.
func (s *server) lookAtFile(w http.ResponseWriter, r *http.Request, user auth.User) error {
	if err := slowUpload(w); err != nil {
		return err
	}
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	out, err := s.checklists.LookAt(r.Context(), user.Who, fileName(r), r.URL.Query().Get("answers"), data)
	return answer(w, out, err)
}

func (s *server) renameChecklist(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ChecklistName
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.checklists.Rename(r.Context(), user.Who, r.PathValue("id"), in.Name)
	return answer(w, out, draftError(err))
}

func (s *server) archiveChecklist(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ArchiveChecklist
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.checklists.Archive(r.Context(), user.Who, r.PathValue("id"), in)
	if err == nil {
		s.queue.Wake() // for the schedule
	}
	return answer(w, out, err)
}

func (s *server) getDraft(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.checklists.Draft(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, draftError(err))
}

func (s *server) saveDraft(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveDraft
	if err := readJSONUpTo(w, r, maxDraft, &in); err != nil {
		return err
	}
	out, err := s.checklists.SaveDraft(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, draftError(err))
}

func (s *server) publishChecklist(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Publish
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.checklists.Publish(r.Context(), user.Who, r.PathValue("id"), in.Rev)
	return answer(w, out, draftError(err))
}

func draftError(err error) error {
	var notReady *checklists.NotReadyError
	switch {
	case errors.Is(err, checklists.ErrChanged):
		return refuse(http.StatusConflict, "changed", "This checklist was changed somewhere else.")
	case errors.Is(err, checklists.ErrArchived):
		return refuse(http.StatusNotFound, "archived", "This checklist is archived. Bring it back in the list of checklists to change it.")
	case errors.As(err, &notReady):
		e := refuse(http.StatusUnprocessableEntity, "not_ready", "The checklist cannot be published yet.")
		e.Faults = notReady.Faults
		return e
	}
	return err
}

// receivePicture takes the raw bytes of an example picture, with their SHA-256 in X-Content-Sha256 and the name of
// the file in X-File-Name, written as in an address.
func (s *server) receivePicture(w http.ResponseWriter, r *http.Request, user auth.User) error {
	if err := slowUpload(w); err != nil {
		return err
	}
	data, err := readBytes(w, r, audits.MaxPhotoSize)
	if err != nil {
		return err
	}
	if len(data) > audits.MaxPhotoSize {
		return refuse(http.StatusRequestEntityTooLarge, "too_large", "This picture is larger than 25 MB. Pick a smaller one.")
	}
	err = s.files.SavePicture(r.Context(), user.Who.CompanyID, user.ID, r.PathValue("id"), fileName(r), r.Header.Get("X-Content-Sha256"), data)
	switch {
	case errors.Is(err, files.ErrMismatch):
		return refuse(http.StatusUnprocessableEntity, "mismatch", "The picture did not arrive whole. Try again.")
	case errors.Is(err, files.ErrBusy):
		return refuse(http.StatusServiceUnavailable, "busy", "This picture is being taken in already. Try again in a moment.")
	case storageFailed(r, err):
		return refuse(http.StatusInternalServerError, "storage", "The photo storage does not work at the moment. Try again later.")
	case err != nil:
		return auditError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// fileName is the name that a file has at the person's own place. One that cannot be read is left out.
func fileName(r *http.Request) string {
	name, err := url.PathUnescape(r.Header.Get("X-File-Name"))
	if err != nil {
		return ""
	}
	return name
}
