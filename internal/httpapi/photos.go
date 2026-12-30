package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"strconv"

	"audit/internal/auth"
	"audit/internal/photos"
)

// photosOf reads what the photos are asked with: the filters of the reports, and failed=1.
func photosOf(r *http.Request) (photos.Asked, error) {
	filter, err := auditFilterOf(r)
	filter.Search, filter.Status, filter.Archived = "", "", false
	return photos.Asked{Filter: filter, Failed: r.URL.Query().Get("failed") == "1"}, err
}

func (s *server) listPhotos(w http.ResponseWriter, r *http.Request, user auth.User) error {
	asked, err := photosOf(r)
	if err != nil {
		return err
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	out, err := s.photos.List(r.Context(), user.Who, asked, min(max(page, 0), maxRows))
	return answer(w, out, err)
}

func (s *server) photoIDs(w http.ResponseWriter, r *http.Request, user auth.User) error {
	asked, err := photosOf(r)
	if err != nil {
		return err
	}
	out, err := s.photos.IDs(r.Context(), user.Who, asked)
	return answer(w, out, err)
}

func (s *server) photoChoices(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.PhotoChoices(r.Context(), user.Who)
	return answer(w, out, err)
}

// openPhoto gives a photo to keep, with what is drawn on it.
func (s *server) openPhoto(w http.ResponseWriter, r *http.Request, user auth.User) error {
	photo, name, err := s.photos.Open(r.Context(), user.Who, r.PathValue("id"))
	if reason := photos.Reason(err); reason != "" {
		entry(r).fail(err)
		code := "photo_failed"
		if errors.Is(err, photos.ErrNoChrome) {
			code = "chrome_missing"
		}
		return refuse(http.StatusServiceUnavailable, code, reason)
	}
	if err != nil {
		return auditError(err)
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Length", strconv.Itoa(len(photo)))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".jpg"}))
	// What is drawn on it can change.
	h.Set("Cache-Control", "no-store")
	w.Write(photo) // fails only when the person has left
	return nil
}
