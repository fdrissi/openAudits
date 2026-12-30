package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"audit/internal/model"
)

const (
	maxBody = 1 << 20
	// maxDraft is how large a whole checklist can be.
	maxDraft = 2 << 20
	// maxWithFile is room for a file of 5 MB in base64, and one that is a little larger, so that the answer says why.
	maxWithFile = 8 << 20
)

// apiError is a refusal the person can read. Any other error is logged and answered without its detail.
type apiError struct {
	status int
	model.ErrorDetail
}

func (e *apiError) Error() string { return e.Code }

func refuse(status int, code, message string) *apiError {
	return &apiError{status, model.ErrorDetail{Code: code, Message: message, Fields: map[string]string{}}}
}

func refuseFields(fields map[string]string) *apiError {
	e := refuse(http.StatusUnprocessableEntity, "invalid_fields", "Check the fields marked below.")
	e.Fields = fields
	return e
}

var (
	errNotFound    = refuse(http.StatusNotFound, "not_found", "There is nothing at this address.")
	errNotSignedIn = refuse(http.StatusUnauthorized, "not_signed_in", "Sign in to carry on.")
	errNotAllowed  = refuse(http.StatusForbidden, "not_allowed", "You do not have access to this. Ask the person who manages access in your company.")
	errNewPassword = refuse(http.StatusForbidden, "new_password", "Choose a new password first.")
	errOwnerOnly   = refuse(http.StatusForbidden, "owner_only", "Only the owner of the company can see and change this.")
	errUnexpected  = refuse(http.StatusInternalServerError, "unexpected", "Something went wrong on our side. Try again.")
)

// handle runs a handler that returns its error, and answers every error in the one shape.
func (s *server) handle(h func(http.ResponseWriter, *http.Request) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := h(w, r); err != nil {
			s.fail(w, r, err)
		}
	})
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	if begun(w) {
		if r.Context().Err() == nil {
			entry(r).fail(err)
		}
		panic(http.ErrAbortHandler)
	}
	w.Header().Del("Content-Disposition") // that of a file which does not come
	var refusal *apiError
	if !errors.As(err, &refusal) {
		if errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			return // the person left before the answer was ready
		}
		entry(r).fail(err)
		refusal = errUnexpected
	}
	if err := writeJSON(w, refusal.status, model.ErrorResponse{Error: refusal.ErrorDetail}); err != nil {
		entry(r).fail(err)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	writeBody(w, status, body)
	return nil
}

func writeBody(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body) // fails only when the person has left
}

// readJSON reads one JSON value and refuses unknown fields and large bodies.
func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	return readJSONUpTo(w, r, maxBody, into)
}

func readJSONUpTo(w http.ResponseWriter, r *http.Request, most int64, into any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, most))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(into)
	if err == nil {
		if _, err = decoder.Token(); err == io.EOF {
			return nil
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return refuse(http.StatusRequestEntityTooLarge, "too_large", "That is too large to send.")
	}
	return refuse(http.StatusBadRequest, "bad_request", "The app sent something the server could not read. Reload and try again.")
}
