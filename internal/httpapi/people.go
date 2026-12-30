package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"audit/internal/auth"
	"audit/internal/model"
	"audit/internal/setup"
)

func (s *server) listPeople(w http.ResponseWriter, r *http.Request, user auth.User) error {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	out, err := s.setup.People(r.Context(), user.Who, setup.PeopleFilter{Search: q.Get("search"), Disabled: q.Get("disabled") == "true", Page: page})
	return answer(w, out, err)
}

func (s *server) getPeopleSetUp(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.setup.PeopleSetUp(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) savePerson(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SavePerson
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SavePerson(r.Context(), user.Who, r.PathValue("id"), in)
	return s.changed(w, out, err)
}

func (s *server) openWork(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.setup.OpenWork(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) disablePerson(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.DisablePerson
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.DisablePerson(r.Context(), user.Who, r.PathValue("id"), in)
	return s.changed(w, out, err)
}

func (s *server) sendPersonLink(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.setup.SendPersonLink(r.Context(), user.Who, r.PathValue("id"), r.PathValue("mailId"))
	return s.changed(w, out, err)
}

func (s *server) saveRole(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveRole
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveRole(r.Context(), user.Who, r.PathValue("id"), in)
	return s.changed(w, out, err)
}

func (s *server) archiveRole(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ArchiveRev
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveRole(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) saveRule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveRule
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.SaveRule(r.Context(), user.Who, r.PathValue("id"), in)
	return s.changed(w, out, err)
}

func (s *server) archiveRule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ArchiveRev
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.setup.ArchiveRule(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

// changed answers after a change that can have an email sent or the schedule planned again.
func (s *server) changed(w http.ResponseWriter, value any, err error) error {
	if err == nil {
		s.queue.Wake()
	}
	return answer(w, value, err)
}

func (s *server) handOver(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.HandOver
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	address, err := addressOf(r)
	if err != nil {
		return err
	}
	hash, err := s.auth.CheckOwn(r.Context(), user, in.Password, address)
	if err != nil {
		return passwordError(w, "password", err)
	}
	return s.changed(w, struct{}{}, s.setup.HandOver(r.Context(), user.Who, in.PersonID, hash, sessionToken(r)))
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ChangePassword
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	address, err := addressOf(r)
	if err != nil {
		return err
	}
	if err := s.auth.ChangePassword(r.Context(), user, in.Old, in.Password, sessionToken(r), address); err != nil {
		return passwordError(w, "old", err)
	}
	return writeJSON(w, http.StatusOK, struct{}{})
}

// passwordHelp says whether asking for a link helps. It is the same for everybody.
func (s *server) passwordHelp(w http.ResponseWriter, r *http.Request) error {
	out, err := s.auth.Help(r.Context())
	return answer(w, out, err)
}

func (s *server) askPassword(w http.ResponseWriter, r *http.Request) error {
	var in model.AskPassword
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if auth.CheckEmail(in.Email) != nil {
		return refuseFields(map[string]string{"email": "Enter your email address"})
	}
	address, err := addressOf(r)
	if err != nil {
		return err
	}
	err = s.auth.AskPassword(r.Context(), in.Email, address)
	var locked auth.LockedError
	if errors.As(err, &locked) {
		return waitFor(w, locked, "You have asked for too many emails from here. Try again in ")
	}
	return s.changed(w, struct{}{}, err)
}

func (s *server) openPasswordLink(w http.ResponseWriter, r *http.Request) error {
	var in model.PasswordToken
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.auth.OpenLink(r.Context(), in.Token)
	if err != nil {
		return passwordError(w, "", err)
	}
	return writeJSON(w, http.StatusOK, out)
}

func (s *server) usePasswordLink(w http.ResponseWriter, r *http.Request) error {
	var in model.NewPassword
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.auth.UseLink(r.Context(), in.Token, in.Password)
	if err != nil {
		return passwordError(w, "", err)
	}
	return writeJSON(w, http.StatusOK, out)
}

// passwordError says what is wrong with a password. asked is the field of the one that the person has now.
func passwordError(w http.ResponseWriter, asked string, err error) error {
	var weak auth.WeakError
	var locked auth.LockedError
	switch {
	case errors.As(err, &weak):
		return refuseFields(map[string]string{"password": setup.Sentence(weak)})
	case errors.Is(err, auth.ErrWrong):
		return refuseFields(map[string]string{asked: "This is not your password. Check it and try again."})
	case errors.As(err, &locked):
		return tooManyTries(w, locked)
	case errors.Is(err, auth.ErrNotSignedIn):
		return errNotSignedIn
	case errors.Is(err, auth.ErrNoLink):
		return refuse(http.StatusNotFound, "no_link", "This link does not work any more. It was used already, it is too old, or there is a newer one.")
	}
	return err
}
