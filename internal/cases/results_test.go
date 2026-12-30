package cases

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"audit/internal/model"
	"audit/internal/results"
	"audit/internal/testkit"
)

// resultCases have figures that were added up on paper. The words in "says" are for the web client.
func resultCases(t *testing.T, file []byte) {
	type want struct {
		This, Before string
		Change       *int
		Says         string
		// What the figures are compared by.
		Site, Section, Question, Person []string
		Questions, Latest, Repeats      []string
		Wordings                        map[string][]string
		Waiting, SentBack               int
	}
	var all struct {
		Periods []struct {
			Name, Today  string
			Kind         model.PeriodKind
			From, To     string
			This, Before []string
			Unfinished   bool
			Says         []string
		}
		Sites     map[string]string
		Versions  map[string][]testkit.AskedQuestion
		Scenarios []struct {
			Name     string
			Now      time.Time
			Versions []string
			Audits   []testkit.DoneAudit
			Asks     []struct {
				Kind                      model.PeriodKind
				From, To, Zone, Checklist string
				Want                      want
			}
		}
	}
	read(t, file, &all)
	for _, c := range all.Periods {
		got, err := results.PeriodsOf(c.Kind, model.DayRange{From: c.From, To: c.To}, c.Today)
		if c.This == nil {
			if err == nil {
				t.Errorf("%s: got %+v", c.Name, got)
			}
			continue
		}
		wanted := model.Periods{Kind: c.Kind, This: model.DayRange{From: c.This[0], To: c.This[1]}, Before: model.DayRange{From: c.Before[0], To: c.Before[1]}, Unfinished: c.Unfinished}
		if err != nil || got != wanted {
			t.Errorf("%s: %+v, %v, want %+v", c.Name, got, err, wanted)
		}
	}
	for _, s := range all.Scenarios {
		t.Run(s.Name, func(t *testing.T) {
			r := testkit.NewRounds(t, s.Now)
			for name, zone := range all.Sites {
				r.Site(name, zone)
			}
			for _, version := range s.Versions {
				checklist, number, _ := strings.Cut(version, " ")
				r.Publish(checklist, number, all.Versions[version]...)
			}
			for _, a := range s.Audits {
				r.Do(a)
			}
			service, owner := results.New(r.DB, func() time.Time { return s.Now }), r.Who("Amara")
			for n, asked := range s.Asks {
				zone, err := time.LoadLocation(asked.Zone)
				if err != nil {
					t.Fatal(err)
				}
				same := func(what, got, want string) {
					t.Helper()
					if got != want {
						t.Errorf("%d: %s: %s, want %s", n, what, got, want)
					}
				}
				rows := func(what string, got, want []string) {
					t.Helper()
					if want != nil && !slices.Equal(got, want) {
						t.Errorf("%d: %s:\n%s\nwant\n%s", n, what, strings.Join(got, "\n"), strings.Join(want, "\n"))
					}
				}
				asks := results.TrendsAsked{
					Asked:        results.Asked{Kind: asked.Kind, Dates: model.DayRange{From: asked.From, To: asked.To}, Filter: model.AuditFilter{ChecklistID: r.Checklists[asked.Checklist]}},
					ComparedRows: 100, QuestionRows: 100, AuditorRows: 100, AuditRows: 100,
				}
				var last model.Trends
				for by, want := range map[model.ComparedBy][]string{
					model.ComparedBySite: asked.Want.Site, model.ComparedBySection: asked.Want.Section, model.ComparedByQuestion: asked.Want.Question, model.ComparedByPerson: asked.Want.Person,
				} {
					asks.By = by
					if last, err = service.Trends(t.Context(), owner, asks, zone); err != nil {
						t.Fatal(err)
					}
					got := []string{}
					for _, row := range last.Compared {
						got = append(got, comparedRow(row))
					}
					rows("by "+string(by), got, want)
				}
				same("this", figures(last.Summary.This), asked.Want.This)
				if asked.Want.Before != "" {
					same("before", figures(last.Summary.Before), asked.Want.Before)
				}
				same("change", percent(last.Summary.Change), percent(asked.Want.Change))
				same("left out", fmt.Sprint(last.Counted), fmt.Sprint(model.Counted{Waiting: asked.Want.Waiting, SentBack: asked.Want.SentBack}))

				got := []string{}
				for _, q := range last.Questions {
					share := percent(q.ShareFailed)
					if q.ShareFailed != nil {
						share += "%"
					}
					got = append(got, fmt.Sprintf("%s %d P, %d F, %d N, %s", q.Text, q.Passed, q.Failed, q.NotApplicable, share))
				}
				rows("questions", got, asked.Want.Questions)

				if asked.Want.Latest != nil {
					page, err := service.Sites(t.Context(), owner, 1, nil)
					if err != nil {
						t.Fatal(err)
					}
					got = []string{}
					for _, site := range page.Sites {
						var cells []string
						for i, c := range page.Checklists {
							cell := "-"
							if site.Latest[i] != nil {
								cell = percent(site.Latest[i].Score)
							}
							cells = append(cells, c.Name+" "+cell)
						}
						got = append(got, fmt.Sprintf("%s: %s, average %s", site.Name, strings.Join(cells, ", "), percent(site.Average)))
					}
					rows("latest", got, asked.Want.Latest)
				}
				if asked.Want.Repeats != nil {
					page, err := service.Repeats(t.Context(), owner, 1, 10)
					if err != nil {
						t.Fatal(err)
					}
					got = []string{}
					for _, f := range page.Failures {
						said := f.Text + " at " + f.SiteName + ":"
						for _, one := range f.Last {
							said += " " + map[model.AnswerHow]string{model.AnswerHowPassed: "P", model.AnswerHowFailed: "F", model.AnswerHowNotApplicable: "N", model.AnswerHowNone: "-"}[one.How]
						}
						got = append(got, said)
						if n := strings.Count(said[strings.Index(said, ":"):], "F"); n != f.Failed {
							t.Errorf("%s: it says %d failed", said, f.Failed)
						}
					}
					rows("repeats", got, asked.Want.Repeats)
				}
				for question, want := range asked.Want.Wordings {
					page, err := service.Question(t.Context(), owner, asks.Asked, r.Checklists["Opening"], question, 10, 10, zone)
					if err != nil {
						t.Fatal(err)
					}
					got = []string{}
					for _, w := range page.Wordings {
						got = append(got, fmt.Sprintf("%s from %d to %d", w.Text, w.FirstVersion, w.LastVersion))
					}
					rows("wordings", got, want)
				}
			}
		})
	}
}

func percent(n *int) string {
	if n == nil {
		return "none"
	}
	return strconv.Itoa(*n)
}

func figures(f model.Figures) string {
	said := []string{fmt.Sprintf("%d audits", f.Audits)}
	if f.Audits == 1 {
		said[0] = "1 audit"
	}
	if f.WithoutScore > 0 {
		said = append(said, fmt.Sprintf("%d without a score", f.WithoutScore))
	}
	score := "no score"
	if f.Score != nil {
		score = percent(f.Score) + "%"
	}
	return strings.Join(append(said, score, fmt.Sprintf("%d P, %d F, %d N, %d critical", f.Passed, f.Failed, f.NotApplicable, f.Critical)), ", ")
}

func comparedRow(r model.ComparedRow) string {
	said := fmt.Sprintf("%s %s of %d, before %s of %d", r.Name, percent(r.This), r.Of, percent(r.Before), r.OfBefore)
	if r.Change != nil {
		said += ", change " + percent(r.Change)
	}
	return said
}
