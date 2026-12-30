package httpapi

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"audit/internal/actions"
	"audit/internal/auth"
	"audit/internal/companies"
	"audit/internal/model"
	"audit/internal/results"
	"audit/internal/sheets"
)

const (
	// fewRows is how many rows of a table are shown at first.
	fewRows = 10
	maxRows = 10_000
)

func zoneOf(user auth.User) *time.Location { return companies.ZoneOf(user.TimeZone, time.UTC) }

// rowsOf reads how many rows of a table somebody wants to see.
func rowsOf(query url.Values, name string) (int, error) {
	text := query.Get(name)
	if text == "" {
		return fewRows, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || n > maxRows {
		return 0, errNoList
	}
	return n, nil
}

// periodOf reads which days figures are of. It is this month without one.
func periodOf(query url.Values) (model.PeriodKind, model.DayRange) {
	kind := model.PeriodKind(query.Get("period"))
	if kind == "" {
		kind = model.PeriodKindMonth
	}
	return kind, model.DayRange{From: query.Get("from"), To: query.Get("to")}
}

// askedOf reads the period and the filters. The filters are those of the reports, without the ones for what does not
// count here in any case.
func askedOf(r *http.Request) (results.Asked, error) {
	out := results.Asked{}
	out.Kind, out.Dates = periodOf(r.URL.Query())
	filter, err := auditFilterOf(r)
	filter.From, filter.To, filter.Days, filter.Search, filter.Status, filter.Archived = "", "", 0, "", "", false
	out.Filter = filter
	return out, err
}

// trendsOf reads what the page of the trends is asked with. The export has the same address.
func trendsOf(r *http.Request) (results.TrendsAsked, error) {
	query := r.URL.Query()
	asked, err := askedOf(r)
	out := results.TrendsAsked{Asked: asked, By: model.ComparedBy(query.Get("by")), Tag: query.Get("tag"), Search: query.Get("words")}
	if out.By == "" {
		out.By = model.ComparedBySite
	}
	for name, into := range map[string]*int{"compared": &out.ComparedRows, "questions": &out.QuestionRows, "auditors": &out.AuditorRows, "audits": &out.AuditRows} {
		if err == nil {
			*into, err = rowsOf(query, name)
		}
	}
	return out, err
}

func resultsAnswer(w http.ResponseWriter, out any, err error) error {
	return answer(w, out, resultsError(err))
}

func resultsError(err error) error {
	switch {
	case errors.Is(err, results.ErrNoPeriod):
		return errNoList
	case errors.Is(err, results.ErrNotFound):
		return errNotFound
	}
	return err
}

func (s *server) getTrends(w http.ResponseWriter, r *http.Request, user auth.User) error {
	asks, err := trendsOf(r)
	if err != nil {
		return err
	}
	out, err := s.results.Trends(r.Context(), user.Who, asks, zoneOf(user))
	return resultsAnswer(w, out, err)
}

func (s *server) exportTrends(w http.ResponseWriter, r *http.Request, user auth.User) error {
	asks, err := trendsOf(r)
	if err != nil {
		return err
	}
	zone := zoneOf(user)
	var file bytes.Buffer
	err = s.results.Export(r.Context(), user.Who, asks, zone, s.audits, &file)
	return sendSheet(w, "Trends "+s.now().In(zone).Format(time.DateOnly), sheets.Excel, file.Bytes(), resultsError(err))
}

func (s *server) resultChoices(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.results.Choices(r.Context(), user.Who, s.audits)
	return answer(w, out, err)
}

func (s *server) getQuestionResults(w http.ResponseWriter, r *http.Request, user auth.User) error {
	asks, err := askedOf(r)
	sites, sitesErr := rowsOf(r.URL.Query(), "sites")
	failures, failuresErr := rowsOf(r.URL.Query(), "failures")
	if err := errors.Join(err, sitesErr, failuresErr); err != nil {
		return errNoList
	}
	out, err := s.results.Question(r.Context(), user.Who, asks, r.PathValue("checklistId"), r.PathValue("questionId"), sites, failures, zoneOf(user))
	return resultsAnswer(w, out, err)
}

func pageOf(r *http.Request) int {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return min(max(page, 1), maxRows)
}

func (s *server) latestBySite(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.results.Sites(r.Context(), user.Who, pageOf(r), r.URL.Query()["checklist"])
	return answer(w, out, err)
}

func (s *server) exportOverview(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var file bytes.Buffer
	err := s.results.ExportOverview(r.Context(), user.Who, r.URL.Query()["checklist"], &file)
	return sendSheet(w, "Overview "+s.now().In(zoneOf(user)).Format(time.DateOnly), sheets.Excel, file.Bytes(), err)
}

func (s *server) repeatFailures(w http.ResponseWriter, r *http.Request, user auth.User) error {
	size := results.RepeatsPage
	if r.URL.Query().Get("first") == "1" {
		size = fewRows
	}
	out, err := s.results.Repeats(r.Context(), user.Who, pageOf(r), size)
	return answer(w, out, err)
}

func (s *server) getInsights(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, _ := periodOf(r.URL.Query())
	if !slices.Contains([]model.PeriodKind{model.PeriodKindWeek, model.PeriodKindMonth, model.PeriodKindQuarter}, kind) {
		return errNoList
	}
	rows, err := rowsOf(r.URL.Query(), "sites")
	if err != nil {
		return err
	}
	out, err := s.results.Insights(r.Context(), user.Who, kind, rows, zoneOf(user))
	if err != nil {
		return resultsError(err)
	}
	counts, err := s.actions.Counts(r.Context(), who(user), actions.Filter{})
	out.OpenActions, out.OverdueActions = counts.Open, counts.Overdue
	return answer(w, out, err)
}
