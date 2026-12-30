package httpapi

import (
	"net/http"
	"strconv"

	"audit/internal/auth"
	"audit/internal/messages"
	"audit/internal/model"
)

func (s *server) listMessages(w http.ResponseWriter, r *http.Request, user auth.User) error {
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	out, err := s.messages.List(r.Context(), user.Who, messages.Filter{Search: query.Get("search"), State: query.Get("state"), Page: min(max(page, 0), maxRows)})
	return answer(w, out, err)
}

func (s *server) messagePlaces(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.messages.Choices(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) messagePlace(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.messages.Place(r.Context(), user.Who, r.PathValue("place"))
	return answer(w, out, err)
}

func (s *server) messageGoesTo(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.MessageAsk
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.messages.GoesTo(r.Context(), user.Who, in)
	return answer(w, out, err)
}

func (s *server) getMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.messages.Get(r.Context(), user.Who, r.PathValue("id"), r.URL.Query().Get("day"))
	return answer(w, out, err)
}

func (s *server) saveMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveMessage
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.messages.Save(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) publishMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveMessage
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.messages.Publish(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) deleteMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	if err := s.messages.Delete(r.Context(), user.Who, r.PathValue("id")); err != nil {
		return auditError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) stopMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.messages.Stop(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) remindOfMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.RemindOf
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.messages.Remind(r.Context(), user.Who, r.PathValue("id"), r.PathValue("reminderId"), in)
	return s.changed(w, out, err)
}

func (s *server) seenMessage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveSeen
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.messages.Seen(r.Context(), user.Who, r.PathValue("id"), r.PathValue("day"), in)
	return answer(w, out, err)
}

func (s *server) failedEmails(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.mail.Undelivered(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) emailsAgain(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.EmailsAgain
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.mail.SendAgain(r.Context(), user.Who, in.Emails)
	return s.changed(w, out, err)
}
