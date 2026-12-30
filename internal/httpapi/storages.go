package httpapi

import (
	"net/http"

	"audit/internal/auth"
	"audit/internal/model"
)

func (s *server) listStorages(w http.ResponseWriter, r *http.Request, user auth.User) error {
	list, err := s.storages.List(r.Context(), user.Who.CompanyID)
	return answer(w, list, err)
}

// saveStorage tries the storage out first, and keeps it only when that works.
func (s *server) saveStorage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveStorage
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	list, err := s.storages.Save(r.Context(), user.Who.CompanyID, r.PathValue("id"), in)
	return answer(w, list, err)
}

func (s *server) testStorage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.SaveStorage
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.storages.Test(r.Context(), user.Who.CompanyID, r.PathValue("id"), in); err != nil {
		return auditError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) useStorage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	list, err := s.storages.Use(r.Context(), user.Who.CompanyID, r.PathValue("id"))
	return answer(w, list, err)
}

func (s *server) removeStorage(w http.ResponseWriter, r *http.Request, user auth.User) error {
	list, err := s.storages.Remove(r.Context(), user.Who.CompanyID, r.PathValue("id"))
	return answer(w, list, err)
}

func (s *server) startMove(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.StartMove
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	list, err := s.storages.StartMove(r.Context(), user.Who.CompanyID, in.FromID)
	return answer(w, list, err)
}

func (s *server) stopMove(w http.ResponseWriter, r *http.Request, user auth.User) error {
	list, err := s.storages.StopMove(r.Context(), user.Who.CompanyID)
	return answer(w, list, err)
}
