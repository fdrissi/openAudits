package checklists

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"audit/internal/access"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/sheets"
)

// The columns of the first sheet, in the order of the template. Every field of a question has one.
const (
	columnNo = iota
	columnSection
	columnGroup
	columnQuestion
	columnType
	columnAnswers
	columnRequired
	columnCritical
	columnHelp
	columnActive
	columnWeight
	columnColour
	columnPicture
	columnUsualAnswer
	columnUsualComment
	columnMin
	columnMax
	columnUnit
	columnPhoto
	columnRule
	columnRuleIs
	columnRuleAnswer
	columnAction
	columnActionRequired
	columnActionAnswers
	columnFixer
	columnActionText
	columnTags
	columnLinks
	columnEmail
	columnCount
)

// The columns of the second sheet: one row for each answer.
const (
	answerNo = iota
	answerName
	answerScore
	answerColour
	answerFailed
	answerComment
	answerPhoto
	answerFailsAudit
	answerCount
)

type column struct {
	heading string
	about   string
	// also are other headings for the same thing, in small letters without spaces.
	also []string
}

func (c column) title() string { return strings.TrimSuffix(c.heading, " *") }

const colourWords = "Green, Blue, Amber, Red or Grey, or a colour such as #2E6B4F."

var columns = []column{
	columnNo:             {"No.", "A number of your own for the question. Other cells and the Answers sheet point to it.", []string{"number", "nr"}},
	columnSection:        {"Section", "The section that the question is in. Leave it empty to go on with the one above. A row with a section and no question starts a section. - is a section without a name.", []string{"category", "sectionname"}},
	columnGroup:          {"Group", "A group within the section. Leave it empty to go on with the one above. - ends the group.", []string{"subsection", "groupname"}},
	columnQuestion:       {"Question *", "The question. This is the only column that has to be there.", []string{"questions", "questiontext", "item", "items"}},
	columnType:           {"Type", "How it is answered: Buttons, List, Radio buttons, Checkbox, Text, Number, Temperature, Date, Date and time, Photo or Signature. Empty is Buttons when there are answers. Otherwise you pick one type for all of them when you add the file.", []string{"answertype", "questiontype"}},
	columnAnswers:        {"Answers", "A ready set, such as Pass, Fail, N/A, or Yes, No, or 1 to 5. Or your own answers with ; between them. - is none. Rows in the Answers sheet are used instead of this cell.", []string{"answer", "answeroptions", "options", "choices"}},
	columnRequired:       {"Required", "Yes or No. The audit cannot finish without an answer. Empty is Yes.", []string{"mandatory"}},
	columnCritical:       {"Critical", "Yes or No. With Yes, a failed answer fails the whole audit. Rows in the Answers sheet are used instead of this cell.", nil},
	columnHelp:           {"Help", "How to check this, for the person who does the audit.", []string{"helptext", "instructions", "guidance"}},
	columnActive:         {"Active", "Yes or No. No keeps the question in the checklist and hides it on phones. Empty is Yes.", nil},
	columnWeight:         {"Weight", "How much the question counts in the score, 1 to 10. Empty is 1.", nil},
	columnColour:         {"Question colour", colourWords + " Empty is none.", []string{"colour", "color"}},
	columnPicture:        {"Example picture", "Pictures are not in this file. Add them again in the builder.", []string{"picture"}},
	columnUsualAnswer:    {"Default answer", "The answer that is filled in at the start. For an answer from a list its name, or #2 for the second one.", nil},
	columnUsualComment:   {"Default comment", "The comment that is filled in at the start.", nil},
	columnMin:            {"Fails below", "For Number and Temperature. A lower value counts as failed.", nil},
	columnMax:            {"Fails above", "For Number and Temperature. A higher value counts as failed.", nil},
	columnUnit:           {"Unit", "For Number and Temperature, such as kg. Empty is °C for a temperature. - is none.", nil},
	columnPhoto:          {"Photo required", "Yes or No. Asks for a photo with every answer. Empty is No.", nil},
	columnRule:           {"Show only if question", "The No. of an earlier question that this one depends on. Empty shows it always.", nil},
	columnRuleIs:         {"Show only if", "is or is not. Empty is is.", nil},
	columnRuleAnswer:     {"Show only if answer", "The answer of that question, by its name, or #2 for the second one.", nil},
	columnAction:         {"Create an action", "Yes or No. Asks for a fix after the answers in Action after. Empty is Yes when there is a fixer or a text for it.", nil},
	columnActionRequired: {"Action is required", "Yes or No. The audit cannot finish without the action. Empty is No.", nil},
	columnActionAnswers:  {"Action after", "The answers that create an action, with ; between them. Empty is every failed answer. - is none.", nil},
	columnFixer:          {"Default fixer", "The email address of the person who usually fixes it.", nil},
	columnActionText:     {"Default action text", "What the action says at the start.", nil},
	columnTags:           {"Tags", "Tags with ; between them.", []string{"tag"}},
	columnLinks:          {"Links", "Web addresses with ; between them. Each starts with https://", []string{"link"}},
	columnEmail:          {"Email when it fails", "The email address of a person who can sign in, or Site manager.", nil},
}

var answerColumns = []column{
	answerNo:         {"No. *", "The No. of the question on the Questions sheet. One row for each answer, in the order they are shown.", []string{"number", "nr", "question"}},
	answerName:       {"Answer *", "The name of the answer.", []string{"name"}},
	answerScore:      {"Score", "0 to 100. Empty is an answer that does not count, such as N/A.", nil},
	answerColour:     {"Colour", colourWords + " Empty is red for a failed answer, green for another one with a score, and grey without one. - is none.", []string{"color"}},
	answerFailed:     {"Counts as failed", "Yes or No. Empty is No.", []string{"failed"}},
	answerComment:    {"Comment required", "Yes or No. Empty is No.", nil},
	answerPhoto:      {"Photo required", "Yes or No. Empty is No.", nil},
	answerFailsAudit: {"Fails the whole audit", "Yes or No. Yes makes the question critical. Empty is No.", []string{"failstheaudit"}},
}

const (
	questionSheet = "Questions"
	answerSheet   = "Answers"
	helpSheet     = "How to fill it in"

	pictureLeftOut  = "Not in this file"
	siteManagerCell = "Site manager"
	isCell          = "is"
	isNotCell       = "is not"
)

func headings(columns []column) []string {
	out := make([]string, len(columns))
	for i, c := range columns {
		out[i] = c.heading
	}
	return out
}

func book(kind sheets.Kind, questions, answers [][]string) ([]byte, error) {
	help := [][]string{{"Sheet", "Column", "What to write"}}
	for _, part := range []struct {
		sheet   string
		columns []column
	}{{questionSheet, columns}, {answerSheet, answerColumns}} {
		for _, c := range part.columns {
			help = append(help, []string{part.sheet, c.title(), c.about})
		}
	}
	return sheets.WriteAll(kind, ',',
		sheets.Sheet{Name: questionSheet, Rows: questions, Widths: []float64{6, 24, 24, 60, 16, 32}},
		sheets.Sheet{Name: answerSheet, Rows: answers, Widths: []float64{6, 32}},
		sheets.Sheet{Name: helpSheet, Rows: help, Widths: []float64{14, 24, 140}})
}

// Template is an empty file with the headings that making a checklist knows.
func Template(kind sheets.Kind) ([]byte, error) {
	return book(kind, [][]string{headings(columns)}, [][]string{headings(answerColumns)})
}

// Export writes a checklist as the builder shows it. Made into a checklist again it is the same, apart from the ids
// and the pictures. A CSV file has the questions without what is set for each answer.
func (s *Service) Export(ctx context.Context, who access.Person, id string, kind sheets.Kind) (name string, file []byte, err error) {
	found, err := find(ctx, s.db.Read, who, id)
	if err != nil {
		return "", nil, err
	}
	named, err := readPeople(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return "", nil, err
	}
	questions, answers := tables(found.Content, named)
	file, err = book(kind, questions, answers)
	if reason, ok := sheets.ReasonOf(err); ok {
		err = refuse("file", reason)
	}
	return found.Name, file, err
}

// people are those that a question can name, all of the company to write them and only those in use to read them.
type people struct {
	emails map[string]string // by id
	users  map[string]string // ids by email
	fixers map[string]bool   // emails of those who have no account
}

func readPeople(ctx context.Context, q db.Queryer, companyID string) (people, error) {
	who := people{map[string]string{}, map[string]string{}, map[string]bool{}}
	rows, err := q.QueryContext(ctx,
		`SELECT id, email, disabled_at IS NULL FROM users WHERE company_id = ?1
		 UNION ALL SELECT '', email, 1 FROM fixers WHERE company_id = ?1 AND user_id IS NULL AND archived_at IS NULL`, companyID)
	if err != nil {
		return who, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, email string
		var active bool
		if err := rows.Scan(&id, &email, &active); err != nil {
			return who, err
		}
		switch {
		case id == "":
			who.fixers[email] = true
		case active:
			who.users[email] = id
			fallthrough
		default:
			who.emails[id] = email
		}
	}
	return who, rows.Err()
}

// cell writes a person by their email address. Somebody who is nowhere to be found is left out.
func (p people) cell(who string) string {
	if who == model.SiteManager {
		return siteManagerCell
	}
	if email, ok := p.emails[who]; ok {
		return email
	}
	if strings.Contains(who, "@") {
		return who
	}
	return ""
}

func tables(content model.Content, who people) (questions, answers [][]string) {
	questions, answers = [][]string{headings(columns)}, [][]string{headings(answerColumns)}
	byID, numbers := map[string]model.Question{}, map[string]string{}
	for _, section := range content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				byID[q.ID], numbers[q.ID] = q, strconv.Itoa(len(numbers)+1)
			}
		}
	}
	for i, section := range content.Sections {
		// A row of its own says that a section starts where the first question would not show it.
		empty := len(section.Groups) == 0 || len(section.Groups[0].Questions) == 0
		if empty || i > 0 && key(content.Sections[i-1].Name) == key(section.Name) {
			questions = append(questions, row(map[int]string{columnSection: named(section.Name)}))
		}
		for j, group := range section.Groups {
			again := j > 0 && key(section.Groups[j-1].Name) == key(group.Name)
			if again || len(group.Questions) == 0 && (len(section.Groups) > 1 || group.Name != "") {
				questions = append(questions, row(map[int]string{columnGroup: named(group.Name)}))
			}
			for _, q := range group.Questions {
				cells := questionCells(q, who)
				cells[columnNo], cells[columnSection] = numbers[q.ID], named(section.Name)
				if j > 0 || group.Name != "" {
					cells[columnGroup] = named(group.Name)
				}
				if q.ShowIf != nil {
					cells[columnRule] = numbers[q.ShowIf.QuestionID]
					cells[columnRuleAnswer] = answerCell(byID[q.ShowIf.QuestionID], q.ShowIf.AnswerID)
					cells[columnRuleIs] = isCell
					if !q.ShowIf.Is {
						cells[columnRuleIs] = isNotCell
					}
				}
				questions = append(questions, row(cells))
				for _, a := range q.Answers {
					answers = append(answers, answerCells(numbers[q.ID], a))
				}
			}
		}
	}
	return questions, answers
}

func row(cells map[int]string) []string {
	out := make([]string, columnCount)
	for column, cell := range cells {
		out[column] = cell
	}
	return out
}

func questionCells(q model.Question, who people) map[int]string {
	cells := map[int]string{
		columnQuestion:       named(q.Text),
		columnType:           labelOf(Types, string(q.Type)),
		columnRequired:       yesNo(q.Required),
		columnCritical:       yesNo(q.Critical),
		columnHelp:           q.Help,
		columnActive:         yesNo(q.Active),
		columnWeight:         strconv.Itoa(q.Weight),
		columnColour:         labelOf(Colours, q.Colour),
		columnUsualAnswer:    q.DefaultAnswer,
		columnUsualComment:   q.DefaultComment,
		columnMin:            numberCell(q.Min),
		columnMax:            numberCell(q.Max),
		columnUnit:           q.Unit,
		columnPhoto:          yesNo(q.PhotoRequired),
		columnAction:         yesNo(q.Action.On),
		columnActionRequired: yesNo(q.Action.Required),
		columnFixer:          who.cell(q.Action.DefaultFixer),
		columnActionText:     q.Action.DefaultText,
		columnEmail:          who.cell(q.EmailOnFail),
	}
	if scoring.IsChoice(q.Type) || len(q.Answers) > 0 {
		names := make([]string, len(q.Answers))
		for i, a := range q.Answers {
			names[i] = a.Name
		}
		cells[columnAnswers] = joined(names)
	}
	// The usual answer of the other types is a text of its own.
	if scoring.IsChoice(q.Type) || slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return a.ID == q.DefaultAnswer }) {
		cells[columnUsualAnswer] = answerCell(q, q.DefaultAnswer)
	}
	if q.Picture != "" {
		cells[columnPicture] = pictureLeftOut
	}
	if q.Type == model.QuestionTypeTemperature || q.Unit != "" {
		cells[columnUnit] = named(q.Unit)
	}
	if after := existing(q); !slices.Equal(after, failing(q.Answers)) {
		names := make([]string, len(after))
		for i, id := range after {
			names[i] = answerCell(q, id)
		}
		cells[columnActionAnswers] = joined(names)
	}
	if len(q.Tags) > 0 {
		cells[columnTags] = joined(q.Tags)
	}
	if len(q.Links) > 0 {
		cells[columnLinks] = joined(q.Links)
	}
	return cells
}

// existing are the answers that create an action, without those that were removed.
func existing(q model.Question) []string {
	return slices.DeleteFunc(slices.Clone(q.Action.AnswerIDs), func(id string) bool {
		return !slices.ContainsFunc(q.Answers, func(a model.Answer) bool { return a.ID == id })
	})
}

func answerCells(number string, a model.Answer) []string {
	out := make([]string, answerCount)
	out[answerNo], out[answerName] = number, a.Name
	if a.Score != nil {
		out[answerScore] = strconv.Itoa(*a.Score)
	}
	out[answerColour] = none
	if a.Colour != "" {
		out[answerColour] = labelOf(Colours, a.Colour)
	}
	out[answerFailed], out[answerComment] = yesNo(a.CountsAsFailed), yesNo(a.CommentRequired)
	out[answerPhoto], out[answerFailsAudit] = yesNo(a.PhotoRequired), yesNo(a.FailsAudit)
	return out
}
