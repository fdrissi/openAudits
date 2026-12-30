package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"audit/internal/model"
	"audit/internal/testkit"
)

// What a page of figures is asked with comes from its address, so that anything can stand there.
func TestAskingForResults(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	a.withActions(cookie)
	var month model.Trends
	a.send(cookie, "GET", "/api/results/trends", nil, &month)
	if p := month.Periods; p.Kind != model.PeriodKindMonth || p.This != (model.DayRange{From: "2027-01-01", To: "2027-01-11"}) || p.Before != (model.DayRange{From: "2026-12-01", To: "2026-12-11"}) || !p.Unfinished {
		t.Errorf("without a period it is %+v", p)
	}
	if month.By != model.ComparedBySite || month.Summary.This.Audits != 1 || month.Summary.Change != nil || len(month.Compared) != 1 || month.Counted.Limited {
		t.Errorf("the month is %+v", month)
	}
	for path, want := range map[string]int{
		"trends?period=dates&from=2027-01-04&to=2027-01-11": 200,
		"trends?period=dates&from=2027-01-11&to=2027-01-04": 400,
		"trends?period=dates":                               400,
		"trends?period=dates&from=soon&to=2027-01-04":       400,
		"trends?period=decade":                              400,
		"trends?by=" + testkit.NewID():                      404,
		"trends?audits=0":                                   400,
		"trends?audits=many":                                400,
		"trends?result=good":                                400,
		"trends?questions=10000":                            200,
		"trends?questions=10001":                            400,
		"insights?period=year":                              400,
		"insights?period=week&sites=2":                      200,
		"insights?period=week&sites=-2":                     400,
		"questions/none/none":                               404,
		"sites?page=x":                                      200,
		"repeats?page=900":                                  200,
	} {
		if got := a.send(cookie, "GET", "/api/results/"+path, nil, nil).StatusCode; got != want {
			t.Errorf("%s is %d, want %d", path, got, want)
		}
	}
	// What only makes sense in the list of the reports changes nothing.
	var same model.Trends
	a.send(cookie, "GET", "/api/results/trends?archived=1&status=in_progress&search=nothing&days=1", nil, &same)
	if same.Summary.This.Audits != 1 {
		t.Errorf("with the filters of the list there are %d audits", same.Summary.This.Audits)
	}

	var insights model.Insights
	a.send(cookie, "GET", "/api/results/insights", nil, &insights)
	var actions model.ActionList
	a.send(cookie, "GET", "/api/actions?tab=open", nil, &actions)
	if insights.OpenActions != 2 || insights.OpenActions != actions.Counts.Open || insights.OverdueActions != actions.Counts.Overdue {
		t.Errorf("%d actions are open and %d overdue, want %+v", insights.OpenActions, insights.OverdueActions, actions.Counts)
	}

	r := a.send(cookie, "GET", "/api/results/trends/export?by=question", nil, nil)
	if r.StatusCode != http.StatusOK || !strings.Contains(r.Header.Get("Content-Disposition"), "Trends 2027-01-11.xlsx") {
		t.Fatalf("the export is %d, %s", r.StatusCode, r.Header.Get("Content-Disposition"))
	}
	book, err := excelize.OpenReader(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	if got := book.GetSheetList(); !slices.Equal(got, []string{"Summary", "Comparison", "Questions", "Auditors", "Audits"}) {
		t.Errorf("the export has %v", got)
	}
	if got := a.send(cookie, "GET", "/api/results/trends/export?period=dates", nil, nil); got.StatusCode != 400 || got.Header.Get("Content-Disposition") != "" {
		t.Errorf("an export of no period is %d", got.StatusCode)
	}
}
