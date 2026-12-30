package checklists

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/sheets"
	"audit/internal/validation"
)

const (
	// maxContent is how large a checklist can be so that the builder can still send it as a whole.
	maxContent = 2<<20 - 10_000
	// shownText is how much of a text a preview has.
	shownText = 300
	// firstSection is the name of the section for questions that have none in the file.
	firstSection = "Questions"
)

// item is a question that was read, and where it goes.
type item struct {
	model.Question
	section, group int
	// row is its place in the rows of the preview.
	row int
	// source has the cells that can only be read when all questions are known.
	source sheets.Row
	// own are its answers from the second sheet.
	own []model.Answer
}

// reading is a file that is being made into a checklist.
type reading struct {
	content model.Content
	items   []*item
	rows    []model.FileRow
	ignored []string
	counted model.FileUnit
	who     people
	// answers is the ready set or the type for questions that have none.
	answers string
}

// validAnswers says whether this is a choice for the questions without an answer type.
func validAnswers(choice string) bool {
	return choice != "tick" && readySet(choice) != nil ||
		choice != string(model.QuestionTypeButtons) && slices.Contains(types, model.QuestionType(choice))
}

func (r *reading) section(name string) {
	r.content.Sections = append(r.content.Sections, model.Section{ID: newID(), Name: name})
}

func (r *reading) group(name string) {
	if len(r.content.Sections) == 0 {
		r.section(firstSection)
	}
	section := &r.content.Sections[len(r.content.Sections)-1]
	section.Groups = append(section.Groups, model.Group{ID: newID(), Name: name})
}

// now returns the section and the group that the next question goes in.
func (r *reading) now() (section *model.Section, group *model.Group) {
	if n := len(r.content.Sections); n > 0 {
		section = &r.content.Sections[n-1]
		if n := len(section.Groups); n > 0 {
			group = &section.Groups[n-1]
		}
	}
	return section, group
}

func (r *reading) note(number int, kind model.FileRowKind, text string, problems ...model.ImportProblem) *model.FileRow {
	r.rows = append(r.rows, model.FileRow{Number: number, Kind: kind, Text: shortened(text), Problems: list(problems)})
	return &r.rows[len(r.rows)-1]
}

func shortened(text string) string {
	if letters := []rune(text); len(letters) > shownText {
		return string(letters[:shownText]) + "…"
	}
	return text
}

// ask adds a question to the section and the group of now.
func (r *reading) ask(number int, q model.Question) *item {
	section, group := r.now()
	if section == nil || group == nil {
		r.group("")
		section, group = r.now()
	}
	row := r.note(number, model.FileRowQuestion, q.Text)
	row.Place = section.Name
	if group.Name != "" {
		row.Place += ", " + group.Name
	}
	one := &item{Question: q, section: len(r.content.Sections) - 1, group: len(section.Groups) - 1, row: len(r.rows) - 1}
	r.items = append(r.items, one)
	return one
}

func (r *reading) problem(one *item, column int, reason string) {
	row := &r.rows[one.row]
	row.Problems = append(row.Problems, model.ImportProblem{Column: columns[column].title(), Reason: reason})
}

// show says in the preview how a question is answered.
func (r *reading) show(one *item, plain bool) {
	row := &r.rows[one.row]
	row.Type, row.Plain = one.Type, plain
	if scoring.IsChoice(one.Type) {
		for _, a := range one.Answers {
			row.Answers = append(row.Answers, shortened(a.Name))
		}
	}
}

// plain gives a question the answer type that was picked for all that have none.
func (r *reading) plain(q *model.Question) {
	if set := readySet(r.answers); set != nil {
		q.Type = model.QuestionTypeButtons
		setAnswers(q, set)
		return
	}
	q.Type = model.QuestionType(r.answers)
	setAnswers(q, usualAnswers(q.Type))
	if q.Type == model.QuestionTypeTemperature && q.Unit == "" {
		q.Unit = celsius
	}
}

const celsius = "°C"

// usualAnswers are those that the builder starts with.
func usualAnswers(kind model.QuestionType) []model.Answer {
	switch {
	case kind == model.QuestionTypeCheckbox:
		return readySet("tick")
	case scoring.IsChoice(kind):
		return readySet("pass")
	}
	return nil
}

// finish puts the questions in their places.
func (r *reading) finish() error {
	if len(r.items) > maxQuestions {
		return refuse("file", fmt.Sprintf("This file has %s questions. A checklist can have up to 1,000.", counted(len(r.items))))
	}
	if len(r.content.Sections) == 0 {
		return refuse("file", "There is no question in this file.")
	}
	for i := range r.content.Sections {
		if section := &r.content.Sections[i]; len(section.Groups) == 0 {
			section.Groups = []model.Group{{ID: newID()}}
		}
	}
	for _, one := range r.items {
		group := &r.content.Sections[one.section].Groups[one.group]
		group.Questions = append(group.Questions, one.Question)
	}
	body, err := json.Marshal(r.content)
	if err == nil && len(body) > maxContent {
		err = refuse("file", "There is too much text in this file for one checklist. Make two files of it.")
	}
	return err
}

// counted writes a number with a comma for the thousands.
func counted(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

func (r *reading) preview() model.FilePreview {
	out := model.FilePreview{Sections: len(r.content.Sections), Questions: len(r.items), Rows: list(r.rows), Ignored: list(r.ignored), Counted: r.counted}
	for _, row := range r.rows {
		if row.Plain {
			out.Plain++
		}
		if row.Kind == model.FileRowLeftOut {
			out.LeftOut++
		} else if len(row.Problems) > 0 {
			out.ToCheck++
		}
	}
	return out
}

// columnsOf finds the columns of a sheet by its headings. One that is not there is -1.
func columnsOf(columns []column, headings sheets.Row) (where []int, others []string, err error) {
	where = slices.Repeat([]int{-1}, len(columns))
	for place, heading := range headings.Cells {
		if heading == "" {
			continue
		}
		at := slices.IndexFunc(columns, func(c column) bool {
			return letters(heading) == letters(c.heading) || slices.Contains(c.also, letters(heading))
		})
		switch {
		case at < 0:
			others = append(others, heading)
		case where[at] >= 0:
			return nil, nil, refuse("file", "Two columns of this file are for "+columns[at].title()+". Keep one of them.")
		default:
			where[at] = place
		}
	}
	return where, others, nil
}

// ordered returns a row with its cells in the order of the template.
func ordered(row sheets.Row, where []int) sheets.Row {
	out := sheets.Row{Number: row.Number, Cells: make([]string, len(where)), Raw: make([]string, len(where)), Full: make([]string, len(where))}
	for column, place := range where {
		if place >= 0 {
			out.Cells[column], out.Raw[column], out.Full[column] = row.Cell(place), row.RawCell(place), row.FullCell(place)
		}
	}
	return out
}

// readTables makes a checklist of the first sheet of a file, and of the second with the answers.
func (r *reading) readTables(questions, answers sheets.Table) error {
	r.counted = model.FileUnitRow
	where, others, err := columnsOf(columns, questions.Rows[0])
	if err != nil {
		return err
	}
	rows := questions.Rows[1:]
	if where[columnQuestion] < 0 {
		if only := onlyColumn(questions.Rows); only >= 0 && len(others) == 1 {
			where[columnQuestion], rows, others = only, questions.Rows, nil
		} else {
			return refuse("file", "The first row of this file has no heading Question. Write it above the column with the questions, or use the headings of the template.")
		}
	}
	r.ignored = others
	given, err := r.readAnswers(answers)
	if err != nil {
		return err
	}
	for _, row := range rows {
		r.readRow(row, where)
	}
	r.number(given)
	for _, one := range r.items {
		r.readQuestion(one)
	}
	for _, one := range r.items {
		r.readRule(one)
	}
	for _, a := range given {
		if len(a.problems) > 0 {
			r.note(a.row.Number, model.FileRowAnswers, a.Name, a.problems...)
		}
	}
	return nil
}

// onlyColumn returns the one column that has something in it, or -1.
func onlyColumn(rows []sheets.Row) int {
	only := -1
	for _, row := range rows {
		for i := range row.Cells {
			if row.Cell(i) != "" && i != only {
				if only >= 0 {
					return -1
				}
				only = i
			}
		}
	}
	return only
}

func (r *reading) readRow(source sheets.Row, where []int) {
	row := ordered(source, where)
	section, group := r.now()
	hasSection, hasGroup, hasQuestion := row.Cell(columnSection) != "", row.Cell(columnGroup) != "", row.Cell(columnQuestion) != ""
	sectionName, groupName := readNamed(row.FullCell(columnSection)), readNamed(row.FullCell(columnGroup))
	if !hasQuestion && !hasSection && !hasGroup {
		r.note(row.Number, model.FileRowLeftOut, filled(source.Cells), model.ImportProblem{Column: columns[columnQuestion].title(), Reason: "There is no question in this row."})
		return
	}
	if hasSection && (section == nil || !hasQuestion || key(section.Name) != key(sectionName)) {
		r.section(sectionName)
		group = nil
		if !hasQuestion {
			r.note(row.Number, model.FileRowSection, sectionName)
		}
	}
	if hasGroup && (group == nil || !hasQuestion || key(group.Name) != key(groupName)) {
		r.group(groupName)
		if !hasQuestion && !hasSection {
			r.note(row.Number, model.FileRowGroup, groupName)
		}
	}
	if hasQuestion {
		one := r.ask(row.Number, model.Question{ID: newID(), Text: readNamed(row.FullCell(columnQuestion)), Required: true, Active: true, Weight: 1, Tags: []string{}, Links: []string{}})
		one.source = row
	}
}

// filled writes the cells that have something in them.
func filled(cells []string) string {
	return strings.Join(slices.DeleteFunc(slices.Clone(cells), func(cell string) bool { return cell == "" }), ", ")
}

// givenAnswer is a row of the second sheet.
type givenAnswer struct {
	model.Answer
	number   string
	row      sheets.Row
	problems []model.ImportProblem
}

func (a *givenAnswer) wrong(column int, reason string) {
	a.problems = append(a.problems, model.ImportProblem{Column: answerColumns[column].title(), Reason: reason})
}

func (r *reading) readAnswers(table sheets.Table) ([]*givenAnswer, error) {
	if len(table.Rows) == 0 {
		return nil, nil
	}
	where, _, err := columnsOf(answerColumns, table.Rows[0])
	if err != nil {
		return nil, err
	}
	if where[answerNo] < 0 || where[answerName] < 0 {
		r.note(table.Rows[0].Number, model.FileRowAnswers, filled(table.Rows[0].Cells),
			model.ImportProblem{Column: answerColumns[answerNo].title(), Reason: "The Answers sheet needs the headings No. and Answer. It was left out."})
		return nil, nil
	}
	var given []*givenAnswer
	for _, source := range table.Rows[1:] {
		row := ordered(source, where)
		if !slices.ContainsFunc(row.Cells[answerName:], func(cell string) bool { return cell != "" }) {
			continue
		}
		a := &givenAnswer{Answer: model.Answer{Name: row.FullCell(answerName)}, number: key(row.Cell(answerNo)), row: row}
		if cell := row.RawCell(answerScore); cell != "" {
			score, ok := readWhole(cell)
			if ok {
				a.Score = &score
			}
			if !ok || score < 0 || score > 100 {
				a.wrong(answerScore, "Use a whole number from 0 to 100.")
			}
		}
		for i, into := range []*bool{&a.CountsAsFailed, &a.CommentRequired, &a.PhotoRequired, &a.FailsAudit} {
			column := answerFailed + i
			if cell := row.Cell(column); cell != "" {
				on, ok := readYesNo(cell)
				if *into = on; !ok {
					a.wrong(column, "Write Yes or No.")
				}
			}
		}
		a.Colour = colourFor(a.Answer)
		if cell := row.Cell(answerColour); cell == none {
			a.Colour = ""
		} else if cell != "" {
			if value, ok := readColour(cell); ok {
				a.Colour = value
			} else {
				a.wrong(answerColour, "This is not a colour. Write "+colourWords)
			}
		}
		given = append(given, a)
	}
	return given, nil
}

func colourFor(a model.Answer) string {
	switch {
	case a.CountsAsFailed || a.FailsAudit:
		return red
	case a.Score == nil:
		return grey
	}
	return green
}

// number finds out which question has which No., and gives each its answers of the second sheet.
func (r *reading) number(given []*givenAnswer) {
	numbers := map[string]*item{}
	for _, one := range r.items {
		number := key(one.source.Cell(columnNo))
		if number == "" {
			continue
		}
		if numbers[number] != nil {
			r.problem(one, columnNo, "An earlier question has this No. too. What points to it goes to the earlier one.")
			continue
		}
		numbers[number] = one
	}
	// Questions without one are counted from the top.
	for i, one := range r.items {
		if number := strconv.Itoa(i + 1); one.source.Cell(columnNo) == "" && numbers[number] == nil {
			numbers[number] = one
		}
	}
	for _, a := range given {
		if one := numbers[a.number]; one != nil {
			one.own = append(one.own, a.Answer)
		} else {
			a.wrong(answerNo, "No question has this No., so this answer was left out.")
		}
	}
	for _, one := range r.items {
		if cell := one.source.Cell(columnRule); cell != "" {
			if on := numbers[key(cell)]; on != nil {
				one.ShowIf = &model.ShowIf{QuestionID: on.ID}
			}
		}
	}
}

func (r *reading) readQuestion(one *item) {
	row, q := one.source, &one.Question
	wrong := func(column int, reason string) { r.problem(one, column, reason) }
	yes := func(column int, into *bool) {
		if cell := row.Cell(column); cell != "" {
			on, ok := readYesNo(cell)
			if !ok {
				wrong(column, "Write Yes or No.")
				return
			}
			*into = on
		}
	}
	number := func(column int) *float64 {
		cell := row.RawCell(column)
		if cell == "" {
			return nil
		}
		value, ok := readNumber(cell)
		if !ok {
			wrong(column, "This is not a number. Write one such as 1500 or 2.5.")
		}
		return value
	}
	if q.Text == "" {
		wrong(columnQuestion, "This question has no text.")
	}
	yes(columnRequired, &q.Required)
	yes(columnActive, &q.Active)
	yes(columnPhoto, &q.PhotoRequired)
	q.Min, q.Max = number(columnMin), number(columnMax)
	q.Unit = readNamed(row.FullCell(columnUnit))

	plain := r.readType(one)
	if !plain && q.Type == model.QuestionTypeTemperature && row.Cell(columnUnit) == "" {
		q.Unit = celsius
	}
	r.show(one, plain)

	if cell := row.RawCell(columnWeight); cell != "" {
		weight, ok := readWhole(cell)
		if ok {
			q.Weight = weight
		}
		if !ok || weight < 1 || weight > 10 {
			wrong(columnWeight, "Use a weight from 1 to 10.")
		}
	}
	if cell := row.Cell(columnColour); cell != "" && cell != none {
		value, ok := readColour(cell)
		if ok {
			q.Colour = value
		} else {
			wrong(columnColour, "This is not a colour. Write "+colourWords)
		}
	}
	if row.Cell(columnPicture) != "" {
		wrong(columnPicture, "Pictures are not in the file. Add this one again in the builder.")
	}
	q.Help, q.DefaultComment = row.FullCell(columnHelp), row.FullCell(columnUsualComment)
	if cell := row.FullCell(columnUsualAnswer); !scoring.IsChoice(q.Type) {
		q.DefaultAnswer = cell
	} else if row.Cell(columnUsualAnswer) != "" {
		var ok bool
		if q.DefaultAnswer, ok = readAnswer(*q, cell); !ok {
			wrong(columnUsualAnswer, "This question has no such answer.")
		}
	}
	if cell := row.FullCell(columnTags); row.Cell(columnTags) != "" {
		q.Tags = split(cell)
	}
	for _, address := range split(row.Cell(columnLinks)) {
		if validation.ValidLink(address) {
			q.Links = append(q.Links, address)
		} else {
			wrong(columnLinks, "Start each link with https:// and a site name.")
		}
	}
	if cell := key(row.Cell(columnEmail)); cell != "" {
		if letters(cell) == letters(siteManagerCell) {
			q.EmailOnFail = model.SiteManager
		} else if q.EmailOnFail = r.who.users[cell]; q.EmailOnFail == "" {
			wrong(columnEmail, "Nobody who can sign in has this email address. Pick a person in the builder.")
		}
	}
	r.readAction(one, yes)
}

func (r *reading) readAction(one *item, yes func(column int, into *bool)) {
	row, q := one.source, &one.Question
	q.Action.DefaultText = row.FullCell(columnActionText)
	if cell := key(row.Cell(columnFixer)); cell != "" {
		if id := r.who.users[cell]; id != "" {
			q.Action.DefaultFixer = id
		} else if r.who.fixers[cell] {
			q.Action.DefaultFixer = cell
		} else {
			r.problem(one, columnFixer, "No fixer has this email address. Pick one in the builder.")
		}
	}
	if cell := row.Cell(columnActionAnswers); cell != "" {
		q.Action.AnswerIDs = []string{}
		for _, name := range split(cell) {
			if id, ok := readAnswer(*q, name); ok {
				q.Action.AnswerIDs = append(q.Action.AnswerIDs, id)
			} else {
				r.problem(one, columnActionAnswers, "This question has no answer "+shortened(name)+".")
			}
		}
	}
	q.Action.On = q.Action.DefaultText != "" || q.Action.DefaultFixer != ""
	yes(columnAction, &q.Action.On)
	yes(columnActionRequired, &q.Action.Required)
}

// readType reads how a question is answered. It says true when the file does not tell.
func (r *reading) readType(one *item) (plain bool) {
	row, q := one.source, &one.Question
	typeCell, answersCell := row.Cell(columnType), row.Cell(columnAnswers)
	kind, known := readChoice(Types, typeCell)
	named, isSet := readyFor(typeCell)
	if typeCell != "" && !known && !isSet {
		r.problem(one, columnType, "This is not an answer type. The Excel template lists them under How to fill it in.")
	}
	switch {
	case known:
		q.Type = model.QuestionType(kind)
	case one.own != nil || answersCell != "" || isSet:
		q.Type = model.QuestionTypeButtons
	default:
		plain = true
	}
	switch {
	case plain:
		r.plain(q)
	case one.own != nil:
		setAnswers(q, r.atMost(one, one.own))
	case answersCell != "":
		setAnswers(q, r.atMost(one, r.readAnswerNames(one, answersCell)))
	case isSet && !known:
		setAnswers(q, named.Answers)
	default:
		setAnswers(q, usualAnswers(q.Type))
	}
	critical := false
	if cell := row.Cell(columnCritical); cell != "" && one.own == nil {
		var ok bool
		if critical, ok = readYesNo(cell); !ok {
			r.problem(one, columnCritical, "Write Yes or No.")
		}
	}
	if critical && len(q.Action.AnswerIDs) == 0 {
		r.problem(one, columnCritical, "No answer of this question counts as failed, so none can fail the audit. Set it in the builder.")
	}
	for i := range q.Answers {
		if critical && q.Answers[i].CountsAsFailed {
			q.Answers[i].FailsAudit = true
		}
	}
	return plain
}

func (r *reading) atMost(one *item, answers []model.Answer) []model.Answer {
	if len(answers) <= maxAnswers {
		return answers
	}
	r.problem(one, columnAnswers, "A question can have up to 50 answers. The others were left out.")
	return answers[:maxAnswers]
}

func (r *reading) readAnswerNames(one *item, cell string) []model.Answer {
	names := split(cell)
	if len(names) == 1 {
		if set, ok := readyFor(cell); ok {
			return set.Answers
		}
	}
	set, ready := setWith(names)
	answers, unknown := make([]model.Answer, len(names)), []string{}
	for i, name := range names {
		var known bool
		if ready {
			answers[i] = set.Answers[i]
			answers[i].Name = name
		} else if answers[i], known = answerCalled(name); !known {
			unknown = append(unknown, shortened(name))
		}
	}
	if !scoring.IsChoice(one.Type) {
		return answers
	}
	switch {
	case len(names) == 1:
		r.problem(one, columnAnswers, "This is one answer only. Put ; between the answers.")
	case len(unknown) > 0:
		r.problem(one, columnAnswers, "No score yet for "+strings.Join(unknown, ", ")+". Set it in the builder if they should count.")
	}
	return answers
}

// readRule reads "show only if". number has found the question already.
func (r *reading) readRule(one *item) {
	row, q := one.source, &one.Question
	about, condition, answer := row.Cell(columnRule), row.Cell(columnRuleIs), row.Cell(columnRuleAnswer)
	if about == "" && condition == "" && answer == "" {
		return
	}
	always := func(column int, reason string) {
		q.ShowIf = nil
		r.problem(one, column, reason+" The question is always shown now.")
	}
	if about != "" && q.ShowIf == nil {
		always(columnRule, "No question has the No. "+shortened(about)+".")
		return
	}
	if q.ShowIf == nil {
		q.ShowIf = &model.ShowIf{}
	}
	switch letters(condition) {
	case "", "is":
		q.ShowIf.Is = true
	case "isnot", "not":
		q.ShowIf.Is = false
	default:
		always(columnRuleIs, "Write is or is not.")
		return
	}
	if answer == "" {
		return
	}
	for _, other := range r.items {
		if other.ID == q.ShowIf.QuestionID {
			id, ok := readAnswer(other.Question, row.FullCell(columnRuleAnswer))
			if !ok {
				always(columnRuleAnswer, "That question has no such answer.")
				return
			}
			q.ShowIf.AnswerID = id
			return
		}
	}
}
