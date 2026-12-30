package checklists

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/sheets"
)

var some = people{
	emails: map[string]string{"u1": "ana@example.com", "u2": "gone@example.com"},
	users:  map[string]string{"ana@example.com": "u1"},
	fixers: map[string]bool{"repairs@example.com": true},
}

// again writes a checklist into a file and makes one of the file.
func again(t *testing.T, content model.Content, kind sheets.Kind) *reading {
	t.Helper()
	tidy(&content)
	questions, answers := tables(content, some)
	file, err := book(kind, questions, answers)
	if err != nil {
		t.Fatal(err)
	}
	return readAs(t, file, usualChoice)
}

func readAs(t *testing.T, file []byte, answers string) *reading {
	t.Helper()
	read := &reading{who: some, answers: answers}
	if err := read.open(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	if err := read.finish(); err != nil {
		t.Fatal(err)
	}
	if err := check(read.content); err != nil {
		t.Fatal(err)
	}
	tidy(&read.content)
	return read
}

// comparable gives everything ids that say where it is, so that two checklists can be compared.
func comparable(t *testing.T, content model.Content) model.Content {
	t.Helper()
	copied := cloned(t, content)
	tidy(&copied)
	ids := map[string]string{}
	name := func(id *string, kind string, at ...int) {
		place := kind + fmt.Sprint(at)
		ids[*id] = place
		*id = place
	}
	each := func(do func(q *model.Question, i, j, k int)) {
		for i := range copied.Sections {
			for j := range copied.Sections[i].Groups {
				for k := range copied.Sections[i].Groups[j].Questions {
					do(&copied.Sections[i].Groups[j].Questions[k], i, j, k)
				}
			}
		}
	}
	for i := range copied.Sections {
		name(&copied.Sections[i].ID, "section", i)
		for j := range copied.Sections[i].Groups {
			name(&copied.Sections[i].Groups[j].ID, "group", i, j)
		}
	}
	each(func(q *model.Question, i, j, k int) {
		name(&q.ID, "question", i, j, k)
		for n := range q.Answers {
			name(&q.Answers[n].ID, "answer", i, j, k, n)
		}
	})
	point := func(id *string) {
		if place, ok := ids[*id]; ok {
			*id = place
		}
	}
	each(func(q *model.Question, _, _, _ int) {
		point(&q.DefaultAnswer)
		for n := range q.Action.AnswerIDs {
			point(&q.Action.AnswerIDs[n])
		}
		if q.ShowIf != nil {
			point(&q.ShowIf.QuestionID)
			point(&q.ShowIf.AnswerID)
		}
	})
	return copied
}

const awkward = "  '=1+1; \"two\"\nlines, + - @ ; "

// fields calls do for every field of a question, also those within its answers, its rule and its action.
func fields(t *testing.T, do func(name string, field func(q *model.Question) reflect.Value)) {
	var walk func(name string, of reflect.Type, get func(q *model.Question) reflect.Value)
	walk = func(name string, of reflect.Type, get func(q *model.Question) reflect.Value) {
		switch {
		case of == reflect.TypeFor[[]model.Answer]():
			walk(name, of.Elem(), func(q *model.Question) reflect.Value { return get(q).Index(1) })
		case of == reflect.TypeFor[*model.ShowIf]():
			walk(name, of.Elem(), func(q *model.Question) reflect.Value { return get(q).Elem() })
		case of.Kind() == reflect.Struct:
			for i := range of.NumField() {
				walk(strings.TrimPrefix(name+"."+of.Field(i).Name, "."), of.Field(i).Type, func(q *model.Question) reflect.Value { return get(q).Field(i) })
			}
		default:
			do(name, get)
		}
	}
	walk("", reflect.TypeFor[model.Question](), func(q *model.Question) reflect.Value { return reflect.ValueOf(q).Elem() })
}

// Every field of a question has to come back. A field that is added later without a column fails here.
func TestEveryFieldComesBack(t *testing.T) {
	// Those that take only some values get one here. The others get one by their type.
	special := map[string]func(content model.Content, q *model.Question) any{
		"Type":           func(model.Content, *model.Question) any { return model.QuestionTypeList },
		"Colour":         func(model.Content, *model.Question) any { return "#123ABC" },
		"Answers.Colour": func(model.Content, *model.Question) any { return "" },
		"DefaultAnswer":  func(_ model.Content, q *model.Question) any { return q.Answers[2].ID },
		"Links": func(model.Content, *model.Question) any {
			return []string{"https://example.com/a;b", "http://example.com/?c=1"}
		},
		"EmailOnFail":         func(model.Content, *model.Question) any { return "u1" },
		"Action.DefaultFixer": func(model.Content, *model.Question) any { return "repairs@example.com" },
		"Action.AnswerIDs":    func(_ model.Content, q *model.Question) any { return []string{q.Answers[2].ID, q.Answers[0].ID} },
		"ShowIf.QuestionID": func(content model.Content, q *model.Question) any {
			q.ShowIf.AnswerID = content.Sections[0].Groups[0].Questions[1].Answers[1].ID
			return content.Sections[0].Groups[0].Questions[1].ID
		},
		"ShowIf.AnswerID": func(content model.Content, _ *model.Question) any {
			return content.Sections[0].Groups[0].Questions[0].Answers[2].ID
		},
	}
	// Critical is worked out from the answers, and ids are new ones.
	apart := []string{"ID", "Answers.ID", "Critical", "Picture"}

	for _, kind := range []sheets.Kind{sheets.Excel, sheets.CSV} {
		fields(t, func(name string, field func(q *model.Question) reflect.Value) {
			if slices.Contains(apart, name) || kind == sheets.CSV && strings.HasPrefix(name, "Answers.") {
				return
			}
			t.Run(string(kind)+" "+name, func(t *testing.T) {
				first, second, q := NewQuestion("pass"), NewQuestion("pass"), NewQuestion("pass")
				first.Text, second.Text, q.Text = "First", "Second", "Third"
				q.ShowIf = &model.ShowIf{QuestionID: first.ID, Is: true, AnswerID: first.Answers[1].ID}
				content := model.Content{Sections: []model.Section{{ID: newID(), Name: "One", Groups: []model.Group{{ID: newID(), Questions: []model.Question{first, second, q}}}}}}
				before := comparable(t, content)

				changed := &content.Sections[0].Groups[0].Questions[2]
				at := field(changed)
				if value, ok := special[name]; ok {
					at.Set(reflect.ValueOf(value(content, changed)))
				} else {
					switch at.Interface().(type) {
					case string:
						at.SetString(awkward)
					case bool:
						at.SetBool(!at.Bool())
					case int:
						at.SetInt(7)
					case *int:
						at.Set(reflect.ValueOf(new(35)))
					case *float64:
						at.Set(reflect.ValueOf(new(-2.25)))
					case []string:
						at.Set(reflect.ValueOf([]string{"plain", awkward, "", "-", `"`, "=1"}))
					default:
						t.Fatalf("say here what a %s can be", at.Type())
					}
				}
				want := comparable(t, content)
				if reflect.DeepEqual(before, want) {
					t.Fatal("this test changed nothing")
				}
				read := again(t, content, kind)
				if got := comparable(t, read.content); !reflect.DeepEqual(got, want) {
					t.Errorf("got  %+v\nwant %+v", got.Sections[0].Groups[0].Questions[2], want.Sections[0].Groups[0].Questions[2])
				}
			})
		})
	}
}

func TestAWholeChecklistComesBack(t *testing.T) {
	names := []string{"007", "1.50", "=SUM(A1)", "+44", "-", "@home", " spaces ", "a; b", `"quoted"`, "two\nlines", "'=x", "#2", "", "Same", "same", "100%", "1/2", "TRUE"}
	ask := func(text, set string, change ...func(q *model.Question)) model.Question {
		q := NewQuestion(set)
		q.Text = text
		for _, c := range change {
			c(&q)
		}
		return q
	}
	odd := ask("Which one?", "pass", func(q *model.Question) {
		var answers []model.Answer
		for i, name := range names {
			answers = append(answers, model.Answer{Name: name, Score: new(i), Colour: []string{green, "", "#ABCDEF"}[i%3], CountsAsFailed: i%2 == 0, FailsAudit: i == 4})
		}
		setAnswers(q, answers)
		for _, a := range q.Answers {
			q.Action.AnswerIDs = append(q.Action.AnswerIDs, a.ID)
		}
		q.Action.AnswerIDs = slices.Compact(slices.Sorted(slices.Values(q.Action.AnswerIDs)))
	})
	rules := []model.Question{}
	for i, a := range odd.Answers {
		rules = append(rules, ask(fmt.Sprintf("After %d", i), "five", func(q *model.Question) {
			q.ShowIf = &model.ShowIf{QuestionID: odd.ID, Is: i%2 == 0, AnswerID: a.ID}
			q.DefaultAnswer = q.Answers[i%5].ID
		}))
	}
	typed := []model.Question{}
	for _, kind := range types {
		typed = append(typed, ask("A "+string(kind), "pass", func(q *model.Question) {
			q.Type = kind
			if len(typed)%2 == 0 {
				setAnswers(q, nil)
			}
		}))
	}
	group := func(name string, questions ...model.Question) model.Group {
		return model.Group{ID: newID(), Name: name, Questions: questions}
	}
	section := func(name string, groups ...model.Group) model.Section {
		return model.Section{ID: newID(), Name: name, Groups: groups}
	}
	content := model.Content{Sections: []model.Section{
		section("", group("", ask("", "yes"))),
		section("Kitchen", group("", odd), group("Fridges", rules...), group("", ask("-", "ten")), group("", ask(`"-"`, "level")), group("fridges ", ask(" =1 ", "yesna"))),
		section("Kitchen", group("First", ask("One", "pass"))),
		section(" kitchen ", group("First", typed...), group("Empty"), group("Empty")),
		section("Nothing", group("")),
		section("Only a group", group("Here")),
		section("-", group("-", ask("Unfinished", "pass", func(q *model.Question) { q.ShowIf = &model.ShowIf{} }))),
		section("Last", group(""), group("After nothing", ask("Temperature", "pass", func(q *model.Question) {
			q.Type, q.Unit, q.Min, q.Max = model.QuestionTypeTemperature, "", new(-18.0), new(0.1)
			q.EmailOnFail, q.Action.DefaultFixer = model.SiteManager, "u1"
			q.Picture = "p1"
		}))),
	}}
	read := again(t, content, sheets.Excel)
	last := &content.Sections[7].Groups[1].Questions[0]
	last.Picture = ""
	got, want := comparable(t, read.content), comparable(t, content)
	for i := range want.Sections {
		if i >= len(got.Sections) || !reflect.DeepEqual(got.Sections[i], want.Sections[i]) {
			t.Errorf("section %d\ngot  %+v\nwant %+v", i, got.Sections[min(i, len(got.Sections)-1)], want.Sections[i])
		}
	}
	if len(got.Sections) != len(want.Sections) {
		t.Errorf("%d sections, want %d", len(got.Sections), len(want.Sections))
	}
	var said []string
	for _, row := range read.rows {
		for _, p := range row.Problems {
			said = append(said, p.Column+": "+p.Reason)
		}
	}
	if !slices.Equal(said, []string{"Question: This question has no text.", "Example picture: Pictures are not in the file. Add this one again in the builder."}) {
		t.Errorf("to check: %q", said)
	}
}

func TestEveryColumnIsExplained(t *testing.T) {
	for _, set := range [][]column{columns, answerColumns} {
		for _, c := range set {
			if c.heading == "" || c.about == "" || strings.Contains(c.about, "\n") {
				t.Errorf("column %q says %q", c.heading, c.about)
			}
			for _, other := range set {
				if other.heading != c.heading && slices.Contains(append(slices.Clone(other.also), letters(other.heading)), letters(c.heading)) {
					t.Errorf("%q and %q are the same heading", c.heading, other.heading)
				}
			}
		}
	}
	file, err := Template(sheets.Excel)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := sheets.ReadNamed(t.Context(), file, sheets.Wanted{Name: helpSheet, Rows: 100})
	if err != nil || len(tables[0].Rows) != 1+columnCount+answerCount {
		t.Errorf("%d lines of help, %v", len(tables[0].Rows), err)
	}
}

// csvOf reads rows the way somebody types them.
func csvOf(t *testing.T, answers string, lines ...string) *reading {
	t.Helper()
	return readAs(t, []byte(strings.Join(lines, "\n")), answers)
}

func textsOf(read *reading) (texts []string) {
	for _, one := range read.items {
		texts = append(texts, one.Text)
	}
	return texts
}

func TestASimpleList(t *testing.T) {
	read := csvOf(t, "yes", "Is the floor clean?", "", "Is the door closed?")
	if got := textsOf(read); !slices.Equal(got, []string{"Is the floor clean?", "Is the door closed?"}) {
		t.Errorf("got %q", got)
	}
	section := read.content.Sections[0]
	if len(read.content.Sections) != 1 || section.Name != firstSection || len(section.Groups) != 1 || section.Groups[0].Questions[0].Answers[1].Name != "No" {
		t.Errorf("got %+v", read.content)
	}
	if shown := read.preview(); shown.Plain != 2 || shown.Questions != 2 || shown.Sections != 1 || shown.ToCheck != 0 || shown.Rows[1].Number != 3 {
		t.Errorf("preview %+v", shown)
	}
	// With the heading of the template the first row is no question.
	if got := textsOf(csvOf(t, "pass", "question", "Is the floor clean?")); len(got) != 1 {
		t.Errorf("got %q", got)
	}
}

func TestWhatIsNotUnderstoodIsNamed(t *testing.T) {
	read := csvOf(t, "pass",
		"ANSWERS;question ;Type;Extra;Section;Critical;Required;Question colour;Default fixer;Show only if question;Show only if answer;No.;Default answer;Weight;Fails above;Email when it fails",
		"Pass/Fail/N/A;One;;x;Kitchen;yes;;;;;;1;;;;",
		"Good, Bad;Two;Nonsense;;;;maybe;pinkish;nobody@example.com;9;;1;;;;",
		"\"Yes; Maybe\";Three;;;;;;;;;;;;;;",
		";Four;Number;;;yes;;;;1;Perhaps;4;;eleven;1,000;gone@example.com",
		";;;nothing here;;;;;;;;;;;;",
		"\"Good; Bad\";Five;;;Bar;;x;Blue;ANA@example.com;1;fail;5;bad;3;;site manager",
	)
	want := map[string][]string{
		"One":   {},
		"Three": {"Answers"},
		"Two":   {"No.", "Required", "Type", "Answers", "Question colour", "Default fixer", "Show only if question"},
		"Four":  {"Fails above", "Critical", "Weight", "Email when it fails", "Show only if answer"},
	}
	for _, row := range read.rows {
		if columns, ok := want[row.Text]; ok {
			var got []string
			for _, p := range row.Problems {
				got = append(got, p.Column)
			}
			if !slices.Equal(got, columns) && len(got)+len(columns) > 0 {
				t.Errorf("%s: %q, want %q", row.Text, got, columns)
			}
		}
	}
	shown := read.preview()
	if shown.LeftOut != 1 || !slices.Equal(shown.Ignored, []string{"Extra"}) || shown.Sections != 2 {
		t.Errorf("preview %+v", shown)
	}
	five := read.items[len(read.items)-1].Question
	if five.Text != "Five" || five.ShowIf == nil || five.ShowIf.QuestionID != read.items[0].ID || five.ShowIf.AnswerID != read.items[0].Answers[1].ID ||
		five.Colour != blue || five.Action.DefaultFixer != "u1" || !five.Action.On || five.DefaultAnswer != five.Answers[1].ID || five.EmailOnFail != model.SiteManager || five.Weight != 3 {
		t.Errorf("got %+v", five)
	}
	if !read.items[0].Critical && !read.items[0].Answers[1].FailsAudit {
		t.Error("the first question is not critical")
	}
}

func TestListsThatCannotBeRead(t *testing.T) {
	for name, one := range map[string]struct{ file, says string }{
		"no heading":   {"Text,Section\nOne,Two", "no heading Question"},
		"two of them":  {"Question,Question\nOne,Two", "Two columns"},
		"only heading": {"Question,Type", "no question"},
		"too many":     {"Question\n" + strings.Repeat("One\n", 1001), "1,001 questions"},
		"too long":     {"Question\n" + strings.Repeat(strings.Repeat("x", 90_000)+"\n", 25), "too much text"},
		"empty":        {"", "empty"},
		"PDF":          {"%PDF-1.7 ...", "PDF"},
		"old Word":     {"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1rest", "old Word or Excel"},
		"rich text":    {`{\rtf1\ansi`, "rich text"},
		"a picture":    {"\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR", "not an Excel, CSV or Word"},
		"cut off":      {"PK\x03\x04 and no more", "damaged"},
	} {
		read := &reading{answers: usualChoice}
		err := read.open(t.Context(), []byte(one.file))
		if err == nil {
			err = read.finish()
		}
		refusal, ok := err.(*audits.Refusal)
		if !ok || !strings.Contains(refusal.Fields["file"], one.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestListsInACell(t *testing.T) {
	for _, items := range [][]string{{}, {"a"}, {""}, {"-"}, {`"`}, {`""`}, {"a;b", ` c`, `d"e`, `"f"`, "g\nh"}, {"", ""}, {"'=1", "=1"}} {
		if got := split(joined(items)); !slices.Equal(got, items) {
			t.Errorf("%q became %q through %q", items, got, joined(items))
		}
	}
	for cell, want := range map[string][]string{"a;b ;; c": {"a", "b", "c"}, `"open; b`: {`"open`, "b"}, `say "yes"; no`: {`say "yes"`, "no"}, " ": {}} {
		if got := split(cell); !slices.Equal(got, want) {
			t.Errorf("%q: %q", cell, got)
		}
	}
	for _, text := range []string{"", "-", `"-"`, `""`, " ", `" "`, `"`, "word", `"word"`, "- word", " - "} {
		if got := readNamed(named(text)); got != text {
			t.Errorf("%q became %q through %q", text, got, named(text))
		}
	}
}

func cloned(t *testing.T, content model.Content) (out model.Content) {
	t.Helper()
	body, err := json.Marshal(content)
	if err == nil {
		err = json.Unmarshal(body, &out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}
