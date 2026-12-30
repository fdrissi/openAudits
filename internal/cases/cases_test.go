// Package cases runs the cases in testdata that the web client must pass too. web/src/cases.test.ts is the
// other half. Each folder has one runner here and one there: a file with no runner fails both.
package cases

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/actions"
	"audit/internal/checklists"
	"audit/internal/messages"
	"audit/internal/model"
	"audit/internal/schedule"
	"audit/internal/scoring"
	"audit/internal/validation"
)

var runners = map[string]func(t *testing.T, file []byte){
	"access":       accessCases,
	"actions":      actionCases,
	"addresses":    addressCases,
	"answers":      answerCases,
	"checklists":   checklistCases,
	"colours":      colourCases,
	"designs":      designCases,
	"fields":       fieldCases,
	"messages":     messageCases,
	"placeholders": placeholderCases,
	"recipients":   recipientCases,
	"results":      resultCases,
	"schedule":     scheduleCases,
	"scoring":      scoringCases,
	"sends":        sendCases,
	"storages":     storageCases,
	"validation":   validationCases,
}

func TestSharedCases(t *testing.T) {
	root, files := os.DirFS("../../testdata"), 0
	err := fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files++
		t.Run(name, func(t *testing.T) {
			run := runners[path.Dir(name)]
			if run == nil {
				t.Fatalf("no runner reads this file: add one here and in web/src/cases.test.ts")
			}
			body, err := fs.ReadFile(root, name)
			if err != nil {
				t.Fatal(err)
			}
			run(t, body)
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("testdata has no case files")
	}
}

// read refuses unknown names, so that a misspelt field in a case cannot pass unseen.
func read(t *testing.T, file []byte, into any) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(file))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		t.Fatal(err)
	}
}

// messageCases change some things of the message at the top of the file.
func messageCases(t *testing.T, file []byte) {
	var all struct {
		Message map[string]any `json:"message"`
		Days    []struct {
			Name     string         `json:"name"`
			Message  map[string]any `json:"message"`
			TimeZone string         `json:"timeZone"`
			Now      time.Time      `json:"now"`
			Want     string         `json:"want"`
		} `json:"days"`
	}
	read(t, file, &all)
	if len(all.Days) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range all.Days {
		fields := maps.Clone(all.Message)
		maps.Copy(fields, c.Message)
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		var m model.MessageDetails
		read(t, body, &m)
		zone, err := time.LoadLocation(c.TimeZone)
		if err != nil {
			t.Fatal(err)
		}
		if got := messages.DayOf(m, zone, c.Now); got != c.Want {
			t.Errorf("%s: got %q, want %q", c.Name, got, c.Want)
		}
	}
}

// designCases change some things of the design at the top of the file. letters are how many a text has: each takes two of
// what JavaScript counts.
func designCases(t *testing.T, file []byte) {
	var all struct {
		Design map[string]any `json:"design"`
		Cases  []struct {
			Name    string            `json:"name"`
			Change  map[string]any    `json:"change"`
			Letters map[string]int    `json:"letters"`
			Want    map[string]string `json:"want"`
		} `json:"cases"`
	}
	read(t, file, &all)
	for _, c := range all.Cases {
		d := maps.Clone(all.Design)
		maps.Copy(d, c.Change)
		for field, n := range c.Letters {
			d[field] = strings.Repeat("🙂", n)
		}
		body, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var design model.ReportDesign
		read(t, body, &design)
		if got := validation.DesignProblems(design); !maps.Equal(got, c.Want) {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
	}
}

// answerCases hold what the builder offers for a question. The ids are written as 0 for the question and then 1, 2, 3.
func actionCases(t *testing.T, file []byte) {
	var cases []struct {
		Step     model.ActionStep   `json:"step"`
		From     model.ActionStatus `json:"from"`
		Approval bool               `json:"approval"`
		// Want is empty when the step cannot be taken.
		Want model.ActionStatus `json:"want"`
	}
	read(t, file, &cases)
	for _, c := range cases {
		if got, fits := actions.Leads(c.Step, c.From, c.Approval); fits != (c.Want != "") || fits && got != c.Want {
			t.Errorf("%+v: %s, %v", c, got, fits)
		}
	}
}

func answerCases(t *testing.T, file []byte) {
	var want struct {
		Colours []checklists.Choice `json:"colours"`
		Types   []checklists.Choice `json:"types"`
		Sets    []struct {
			checklists.Choice
			Question model.Question `json:"question"`
		} `json:"sets"`
	}
	read(t, file, &want)
	if !reflect.DeepEqual(checklists.Colours, want.Colours) || !reflect.DeepEqual(checklists.Types, want.Types) || len(checklists.Sets) != len(want.Sets) {
		t.Errorf("got %+v, %+v and %d sets", checklists.Colours, checklists.Types, len(checklists.Sets))
	}
	for i, set := range want.Sets {
		if got := checklists.Sets[i].Choice; got != set.Choice {
			t.Errorf("got %+v, want %+v", got, set.Choice)
		}
		got := checklists.NewQuestion(set.Value)
		ids := map[string]string{got.ID: "0"}
		for n, a := range got.Answers {
			ids[a.ID] = strconv.Itoa(n + 1)
		}
		body := text(t, got)
		for id, short := range ids {
			body = strings.ReplaceAll(body, id, short)
		}
		if want := text(t, set.Question); body != want {
			t.Errorf("got %s, want %s", body, want)
		}
	}
}

// checklistCases fill what a question of a case leaves out from the question at the top of the file.
func checklistCases(t *testing.T, file []byte) {
	var set struct {
		Question json.RawMessage `json:"question"`
		Cases    []struct {
			Name     string `json:"name"`
			Sections []struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				Groups []struct {
					ID        string            `json:"id"`
					Name      string            `json:"name"`
					Questions []json.RawMessage `json:"questions"`
				} `json:"groups"`
			} `json:"sections"`
			Want []model.Fault `json:"want"`
		} `json:"cases"`
	}
	read(t, file, &set)
	if len(set.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range set.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var content model.Content
			for _, s := range c.Sections {
				section := model.Section{ID: s.ID, Name: s.Name}
				for _, g := range s.Groups {
					group := model.Group{ID: g.ID, Name: g.Name}
					for _, change := range g.Questions {
						var q model.Question
						read(t, set.Question, &q)
						if bytes.Contains(change, []byte(`"answers"`)) {
							q.Answers = nil // otherwise the new ones are laid over them
						}
						read(t, change, &q)
						group.Questions = append(group.Questions, q)
					}
					section.Groups = append(section.Groups, group)
				}
				content.Sections = append(content.Sections, section)
			}
			if got := validation.Faults(content); !reflect.DeepEqual(got, c.Want) {
				t.Errorf("got  %s\nwant %s", text(t, got), text(t, c.Want))
			}
		})
	}
}

func scoringCases(t *testing.T, file []byte) {
	var sets []struct {
		Content model.Content `json:"content"`
		Cases   []struct {
			Name    string        `json:"name"`
			Answers model.Answers `json:"answers"`
			Want    model.Outcome `json:"want"`
		} `json:"cases"`
	}
	read(t, file, &sets)
	if len(sets) == 0 {
		t.Fatal("no cases")
	}
	for _, set := range sets {
		if len(set.Cases) == 0 {
			t.Fatal("a checklist without cases")
		}
		for _, c := range set.Cases {
			t.Run(c.Name, func(t *testing.T) {
				if got := scoring.Score(set.Content, c.Answers); !reflect.DeepEqual(got, c.Want) {
					t.Errorf("got  %s\nwant %s", text(t, got), text(t, c.Want))
				}
			})
		}
	}
}

func validationCases(t *testing.T, file []byte) {
	var sets []struct {
		Content model.Content `json:"content"`
		Cases   []struct {
			Name    string                        `json:"name"`
			Answers map[string]model.AnswerChange `json:"answers"`
			Actions []string                      `json:"actions"`
			Photos  []string                      `json:"photos"`
			Want    []model.Gap                   `json:"want"`
		} `json:"cases"`
	}
	read(t, file, &sets)
	if len(sets) == 0 {
		t.Fatal("no cases")
	}
	for _, set := range sets {
		if len(set.Cases) == 0 {
			t.Fatal("a checklist without cases")
		}
		for _, c := range set.Cases {
			t.Run(c.Name, func(t *testing.T) {
				actions, photos := map[string]bool{}, map[string]bool{}
				for _, id := range c.Actions {
					actions[id] = true
				}
				for _, id := range c.Photos {
					photos[id] = true
				}
				if got := validation.Gaps(set.Content, c.Answers, actions, photos); !reflect.DeepEqual(got, c.Want) {
					t.Errorf("got  %s\nwant %s", text(t, got), text(t, c.Want))
				}
			})
		}
	}
}

func addressCases(t *testing.T, file []byte) {
	var cases []struct {
		Text string `json:"text"`
		Want bool   `json:"want"`
	}
	read(t, file, &cases)
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		if got := validation.ValidAddress(c.Text); got != c.Want {
			t.Errorf("%q: got %v", c.Text, got)
		}
	}
}

func fieldCases(t *testing.T, file []byte) {
	var cases []struct {
		Name    string          `json:"name"`
		Type    model.FieldType `json:"type"`
		Choices []string        `json:"choices"`
		Value   string          `json:"value"`
		Kept    string          `json:"kept"`
		Problem string          `json:"problem"`
	}
	read(t, file, &cases)
	for _, c := range cases {
		if kept, problem := validation.FieldValue(c.Type, c.Choices, c.Value); kept != c.Kept || problem != c.Problem {
			t.Errorf("%s: %q, %q, want %q, %q", c.Name, kept, problem, c.Kept, c.Problem)
		}
	}
}

func colourCases(t *testing.T, file []byte) {
	var cases []struct {
		Colour  string `json:"colour"`
		Problem string `json:"problem"`
		// Only the client works these out.
		OnBrand string `json:"onBrand"`
		Link    string `json:"link"`
	}
	read(t, file, &cases)
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		if got := validation.ColourProblem(c.Colour); got != c.Problem {
			t.Errorf("%q: got %q, want %q", c.Colour, got, c.Problem)
		}
	}
}

func placeholderCases(t *testing.T, file []byte) {
	var cases []struct {
		Text   string             `json:"text"`
		Values validation.Filling `json:"values"`
		Want   string             `json:"want"`
	}
	read(t, file, &cases)
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		if got := validation.Fill(c.Text, c.Values); got != c.Want {
			t.Errorf("%q: got %q, want %q", c.Text, got, c.Want)
		}
	}
}

func sendCases(t *testing.T, file []byte) {
	var cases []struct {
		Name string            `json:"name"`
		Send model.SaveSend    `json:"send"`
		Want map[string]string `json:"want"`
	}
	read(t, file, &cases)
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if got := validation.SendProblems(c.Send); !reflect.DeepEqual(got, c.Want) {
				t.Errorf("got %v, want %v", got, c.Want)
			}
		})
	}
}

func recipientCases(t *testing.T, file []byte) {
	var cases []struct {
		Name       string            `json:"name"`
		Delivery   model.Delivery    `json:"delivery"`
		Site       []model.Recipient `json:"site"`
		Recipients []model.Recipient `json:"recipients"`
	}
	read(t, file, &cases)
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range cases {
		if got := validation.UsualRecipients(c.Delivery, c.Site); !slices.Equal(got, c.Recipients) {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Recipients)
		}
	}
}

func storageCases(t *testing.T, file []byte) {
	var sets []struct {
		Storage model.SaveStorage `json:"storage"`
		Cases   []struct {
			Name string `json:"name"`
			// Change and Cleaned are the fields that differ from the storage, as typed and as kept.
			Change  json.RawMessage   `json:"change"`
			Cleaned json.RawMessage   `json:"cleaned"`
			Saved   bool              `json:"saved"`
			Want    map[string]string `json:"want"`
		} `json:"cases"`
	}
	read(t, file, &sets)
	if len(sets) == 0 {
		t.Fatal("no cases")
	}
	for _, set := range sets {
		for _, c := range set.Cases {
			t.Run(c.Name, func(t *testing.T) {
				typed := set.Storage
				read(t, c.Change, &typed)
				cleaned := typed
				read(t, c.Cleaned, &cleaned)
				got := validation.CleanStorage(typed)
				if got != cleaned {
					t.Errorf("got %+v, want %+v", got, cleaned)
				}
				if got := validation.StorageProblems(got, c.Saved); !reflect.DeepEqual(got, c.Want) {
					t.Errorf("got %v, want %v", got, c.Want)
				}
			})
		}
	}
}

func text(t *testing.T, value any) string {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// scheduleCases fill what a rule of a case leaves out from the rule at the top of the file.
func scheduleCases(t *testing.T, file []byte) {
	var set struct {
		Rule json.RawMessage `json:"rule"`
		Days []struct {
			Name string          `json:"name"`
			Rule json.RawMessage `json:"rule"`
			From string          `json:"from"`
			To   string          `json:"to"`
			Want []string        `json:"want"`
		} `json:"days"`
		Moments []struct {
			Name     string    `json:"name"`
			Day      string    `json:"day"`
			Clock    string    `json:"clock"`
			TimeZone string    `json:"timeZone"`
			Want     time.Time `json:"want"`
		} `json:"moments"`
		Today   string          `json:"today"`
		Details json.RawMessage `json:"details"`
		Checks  []struct {
			Name        string            `json:"name"`
			Change      json.RawMessage   `json:"change"`
			Rule        json.RawMessage   `json:"rule"`
			From        string            `json:"from"`
			StartBefore string            `json:"startBefore"`
			Want        map[string]string `json:"want"`
		} `json:"checks"`
	}
	read(t, file, &set)
	if len(set.Days)+len(set.Moments)+len(set.Checks) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range set.Days {
		var rule model.Rule
		read(t, set.Rule, &rule)
		read(t, c.Rule, &rule)
		if got := schedule.Days(rule, c.From, c.To); !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Want)
		}
	}
	for _, c := range set.Moments {
		zone, err := time.LoadLocation(c.TimeZone)
		if err != nil {
			t.Fatal(err)
		}
		if got := schedule.At(c.Day, c.Clock, zone); !got.Equal(c.Want) {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Want)
		}
	}
	for _, c := range set.Checks {
		var details model.ScheduleDetails
		read(t, set.Details, &details)
		if c.Change != nil {
			read(t, c.Change, &details)
		}
		if c.Rule != nil {
			read(t, c.Rule, &details.Rule)
		}
		if got := schedule.Check(details, set.Today, c.From, c.StartBefore); !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s: got %v, want %v", c.Name, got, c.Want)
		}
	}
}

func accessCases(t *testing.T, file []byte) {
	var all struct {
		Sites      map[string]string
		Checklists []string
		Cases      []struct {
			Name                        string
			Access                      model.Access
			May                         []model.May
			Sites, Checklists, Together []string
		}
	}
	read(t, file, &all)
	for _, c := range all.Cases {
		t.Run(c.Name, func(t *testing.T) {
			a := access.Of(c.Access)
			if got := a.List(); !slices.Equal(got, c.May) {
				t.Errorf("may %v, want %v", got, c.May)
			}
			var sites, checklists, together []string
			for _, site := range slices.Sorted(maps.Keys(all.Sites)) {
				if a.Covers(access.Thing{Site: site, Department: all.Sites[site]}) {
					sites = append(sites, site)
				}
				for _, checklist := range all.Checklists {
					if a.Covers(access.Thing{Site: site, Department: all.Sites[site], Checklist: checklist}) {
						together = append(together, site+" "+checklist)
					}
				}
			}
			for _, checklist := range slices.Sorted(slices.Values(all.Checklists)) {
				if a.Covers(access.Thing{Checklist: checklist}) {
					checklists = append(checklists, checklist)
				}
			}
			if !slices.Equal(sites, c.Sites) || !slices.Equal(checklists, c.Checklists) || c.Together != nil && !slices.Equal(together, c.Together) {
				t.Errorf("covers %v, %v, %v", sites, checklists, together)
			}
		})
	}
}
