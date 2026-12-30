package httpapi

import (
	"net/http"
	"strconv"

	"audit/internal/auth"
	"audit/internal/model"
	"audit/internal/schedule"
)

func (s *server) scheduleWeek(w http.ResponseWriter, r *http.Request, user auth.User) error {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	out, err := s.schedule.Week(r.Context(), user.Who,
		schedule.Asked{Day: q.Get("from"), Search: q.Get("search"), PersonID: q.Get("person"), State: model.WeekState(q.Get("state")), Page: page})
	return answer(w, out, err)
}

// nextPlanned is the few that are due next.
func (s *server) nextPlanned(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.schedule.Next(r.Context(), user.Who, 5)
	return answer(w, out, err)
}

func (s *server) openOccurrence(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.schedule.Open(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) handOccurrence(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.OccurrencePerson
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.schedule.Hand(r.Context(), user.Who, r.PathValue("id"), in)
	if err == nil {
		s.queue.Wake()
	}
	return answer(w, out, err)
}

func (s *server) skipOccurrence(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.OccurrenceSkip
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.schedule.Skip(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) listSchedules(w http.ResponseWriter, r *http.Request, user auth.User) error {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	out, err := s.schedule.List(r.Context(), user.Who, q.Get("search"), q.Get("stopped") == "true", page)
	return answer(w, out, err)
}

func (s *server) scheduleChoices(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.schedule.Choices(r.Context(), user.Who)
	return answer(w, out, err)
}

func (s *server) getSchedule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.schedule.Get(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) saveSchedule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ScheduleChange
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.schedule.Save(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) stopSchedule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ScheduleStop
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.schedule.Stop(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) lookAtSchedule(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ScheduleChange
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.schedule.Look(r.Context(), user.Who, r.PathValue("id"), in)
	return answer(w, out, err)
}

func (s *server) scheduleTemplate(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, err := sheetKind(r)
	if err != nil {
		return err
	}
	file, err := schedule.Template(kind)
	return sendSheet(w, "Schedules template", kind, file, err)
}

// checkSchedules, importSchedules and wrongSchedules take the whole file each time, as the ones for sites do.
func (s *server) checkSchedules(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	out, err := s.schedule.CheckImport(r.Context(), user.Who, data)
	return answer(w, out, err)
}

func (s *server) importSchedules(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	out, err := s.schedule.Import(r.Context(), user.Who, r.URL.Query().Get("plan"), data)
	if err == nil {
		s.queue.Wake()
	}
	return answer(w, out, err)
}

func (s *server) wrongSchedules(w http.ResponseWriter, r *http.Request, user auth.User) error {
	data, err := readSheet(w, r)
	if err != nil {
		return err
	}
	file, kind, err := s.schedule.WrongRows(r.Context(), user.Who, data)
	return sendSheet(w, "Schedules to correct", kind, file, err)
}
