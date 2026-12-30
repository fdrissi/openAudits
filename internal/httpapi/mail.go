package httpapi

import (
	"errors"
	"net/http"

	"audit/internal/auth"
	"audit/internal/mail"
	"audit/internal/model"
)

func (s *server) saveSend(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveSend
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	send, err := s.mail.Save(r.Context(), user.Who, r.PathValue("id"), r.PathValue("sendId"), in)
	if errors.Is(err, mail.ErrNotFinished) {
		return refuse(http.StatusConflict, "audit_in_progress", "This audit is not finished yet, so there is no report to send.")
	}
	s.queue.Wake()
	return answer(w, send, err)
}

func (s *server) listSends(w http.ResponseWriter, r *http.Request, user auth.User) error {
	list, err := s.mail.List(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, list, err)
}

func (s *server) saveDelivery(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Delivery
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	saved, err := s.mail.SaveDelivery(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, saved, err)
}

func (s *server) connection(w http.ResponseWriter, r *http.Request, user auth.User) error {
	saved, err := s.mail.Connection(r.Context(), user.Who.CompanyID)
	return answer(w, saved, err)
}

func (s *server) saveConnection(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveMailServer
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	saved, err := s.mail.SaveConnection(r.Context(), user.Who.CompanyID, in)
	return answer(w, saved, err)
}

func (s *server) removeConnection(w http.ResponseWriter, r *http.Request, user auth.User) error {
	saved, err := s.mail.RemoveConnection(r.Context(), user.Who.CompanyID)
	return answer(w, saved, err)
}

func (s *server) testMail(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.TestMail
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	result, err := s.mail.Test(r.Context(), user.Who.CompanyID, in.Email)
	return answer(w, result, err)
}
