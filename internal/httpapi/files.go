package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/files"
	"audit/internal/model"
	"audit/internal/storage"
)

// longestUpload is how long the bytes of one file may take. On a bad line a phone is slow.
const longestUpload = 10 * time.Minute

func slowUpload(w http.ResponseWriter) error {
	err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(longestUpload))
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

func (s *server) saveFile(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.FileDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.ActionID != "" {
		out, err := s.actions.SavePhoto(r.Context(), who(user), r.PathValue("id"), in)
		return answer(w, out, err)
	}
	out, err := s.audits.SaveFile(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) receiveFile(w http.ResponseWriter, r *http.Request, user auth.User) error {
	id := r.PathValue("id")
	actionID, err := s.actions.ActionOf(r.Context(), user.Who.CompanyID, id)
	if err != nil {
		return err
	}
	if actionID != "" {
		if err := s.actions.OwnPhoto(r.Context(), who(user), actionID, id); err != nil {
			return auditError(err)
		}
	}
	return s.receive(w, r, user.Who, id)
}

// receive takes the raw bytes of a file, with their SHA-256 in X-Content-Sha256.
func (s *server) receive(w http.ResponseWriter, r *http.Request, who access.Person, id string) error {
	if err := slowUpload(w); err != nil {
		return err
	}
	body := http.MaxBytesReader(w, r.Body, audits.MaxPhotoSize+1)
	out, err := s.files.Receive(r.Context(), who, id, r.ContentLength, r.Header.Get("X-Content-Sha256"), body)
	// What is left is read too. A browser that is cut off half way does not see the answer.
	io.Copy(io.Discard, body)
	switch {
	case errors.Is(err, files.ErrMismatch):
		return refuse(http.StatusUnprocessableEntity, "mismatch", "The file did not arrive whole. The app sends it again.")
	case errors.Is(err, files.ErrBusy):
		return refuse(http.StatusServiceUnavailable, "busy", "This file is being taken in already.")
	case storageFailed(r, err):
		return refuse(http.StatusInternalServerError, "storage", "The photo storage does not work at the moment. The app sends the file again.")
	}
	return answer(w, out, err)
}

func (s *server) deleteFile(w http.ResponseWriter, r *http.Request, user auth.User) error {
	id := r.PathValue("id")
	actionID, err := s.actions.ActionOf(r.Context(), user.Who.CompanyID, id)
	if err != nil {
		return err
	}
	if actionID != "" {
		return s.removed(w, s.actions.RemovePhoto(r.Context(), who(user), actionID, id))
	}
	return s.removed(w, s.audits.RemoveFile(r.Context(), user.Who, id))
}

func (s *server) removed(w http.ResponseWriter, err error) error {
	if err != nil {
		return auditError(err)
	}
	s.queue.Wake()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) openFile(w http.ResponseWriter, r *http.Request, user auth.User) error {
	id := r.PathValue("id")
	if err := s.actions.SeesFile(r.Context(), who(user), id); err != nil {
		return auditError(err)
	}
	content, err := s.files.Open(r.Context(), user.Who.CompanyID, id, r.PathValue("copy"))
	return send(w, r, content, err)
}

// printingPhoto gives a photo of a report to our own Chrome, which has a token for it instead of a session.
func (s *server) printingPhoto(w http.ResponseWriter, r *http.Request) error {
	content, err := s.reports.PrintingPhoto(r.Context(), r.Header.Get("X-Print-Token"), r.PathValue("id"), r.PathValue("fileId"), r.PathValue("copy"))
	return send(w, r, content, err)
}

// storageFailed says whether a storage did not do what it was asked, and tells the log.
func storageFailed(r *http.Request, err error) bool {
	var problem *storage.Problem
	if !errors.As(err, &problem) && !errors.Is(err, storage.ErrNotFound) {
		return false
	}
	entry(r).fail(err)
	return true
}

func send(w http.ResponseWriter, r *http.Request, content files.Content, err error) error {
	if storageFailed(r, err) {
		return refuse(http.StatusInternalServerError, "storage", "This file cannot be read from the photo storage at the moment. Try again later.")
	}
	if err != nil {
		return auditError(err)
	}
	defer content.Close()
	h := w.Header()
	h.Set("Content-Type", content.Type)
	h.Set("Content-Length", strconv.FormatInt(content.Size, 10))
	// What an id holds never changes.
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	if content.Kind == model.FileKindAttachment {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": content.Name}))
	}
	io.Copy(w, content) // fails only when the person has left
	return nil
}
