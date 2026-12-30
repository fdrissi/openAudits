package checklists

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"audit/internal/model"
	"audit/internal/scoring"
)

// How values stand in the cells of the template. Every function that writes has one that reads the same back.

// none stands for "nothing", where an empty cell means something else.
const none = "-"

// key is what counts when a person types a name again.
func key(text string) string { return strings.ToLower(oneLine(text)) }

// letters leaves only what counts in a heading, or in a word that a cell can have.
func letters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

// named writes a text that can be empty where an empty cell means something else.
func named(text string) string {
	if text == "" {
		return none
	}
	if inQuotes(text) {
		return `"` + text + `"`
	}
	return text
}

func readNamed(cell string) string {
	if strings.TrimSpace(cell) == none {
		return ""
	}
	if len(cell) > 2 && cell[0] == '"' && cell[len(cell)-1] == '"' && inQuotes(cell) {
		return cell[1 : len(cell)-1]
	}
	return cell
}

// inQuotes says whether a text would be taken for "nothing", with or without quotation marks around it.
func inQuotes(text string) bool {
	inner := strings.TrimSpace(strings.Trim(text, `"`))
	return inner == "" || inner == none
}

// joined writes several texts into one cell.
func joined(items []string) string {
	if len(items) == 0 {
		return none
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item
		if item == "" || item == none || item != strings.TrimSpace(item) || strings.ContainsAny(item, ";\"\n") {
			out[i] = `"` + strings.ReplaceAll(item, `"`, `""`) + `"`
		}
	}
	return strings.Join(out, "; ")
}

// split reads them. A quotation mark in the middle of a text is one like any other.
func split(cell string) []string {
	cell = strings.TrimSpace(cell)
	if cell == none {
		return []string{}
	}
	items := []string{}
	for cell != "" {
		if quoted := quotedItem.FindStringSubmatch(cell); quoted != nil {
			items = append(items, strings.ReplaceAll(quoted[1], `""`, `"`))
			cell = strings.TrimSpace(cell[len(quoted[0]):])
			continue
		}
		item, rest, _ := strings.Cut(cell, ";")
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
		cell = strings.TrimSpace(rest)
	}
	return items
}

var quotedItem = regexp.MustCompile(`^"((?:[^"]|"")*)"\s*(?:;|$)`)

func yesNo(on bool) string {
	if on {
		return "Yes"
	}
	return "No"
}

func readYesNo(cell string) (on, ok bool) {
	switch key(cell) {
	case "yes", "y", "true", "x", "1", "✓", "✔":
		return true, true
	case "no", "n", "false", "0", none:
		return false, true
	}
	return false, false
}

func labelOf(choices []Choice, value string) string {
	for _, c := range choices {
		if strings.EqualFold(c.Value, value) {
			return c.Label
		}
	}
	return value
}

func readChoice(choices []Choice, cell string) (string, bool) {
	for _, c := range choices {
		if letters(cell) == letters(c.Label) || strings.EqualFold(strings.TrimSpace(cell), c.Value) {
			return c.Value, true
		}
	}
	return "", false
}

func readColour(cell string) (string, bool) {
	cell = strings.TrimSpace(cell)
	if value, ok := readChoice(Colours, cell); ok {
		return value, true
	}
	return cell, colour.MatchString(cell)
}

func numberCell(value *float64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatFloat(*value, 'f', -1, 64)
}

// thousands could be 1,000 or 1.000, depending on who wrote it.
var thousands = regexp.MustCompile(`^-?\d{1,3}(,\d{3})+$`)

func readNumber(cell string) (*float64, bool) {
	if thousands.MatchString(strings.TrimSpace(cell)) {
		return nil, false
	}
	number, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(cell), ",", ".", 1), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil, false
	}
	return &number, true
}

func readWhole(cell string) (int, bool) {
	number, ok := readNumber(cell)
	if !ok || *number != math.Trunc(*number) || math.Abs(*number) > 1_000_000 {
		return 0, false
	}
	return int(*number), true
}

var place = regexp.MustCompile(`^#(\d{1,3})$`)

// answerCell writes which answer is meant: its name, or its place when the name does not say it.
func answerCell(q model.Question, id string) string {
	at := slices.IndexFunc(q.Answers, func(a model.Answer) bool { return a.ID == id })
	if at < 0 {
		return ""
	}
	name, same := q.Answers[at].Name, 0
	for _, a := range q.Answers {
		if key(a.Name) == key(name) {
			same++
		}
	}
	if same > 1 || scoring.Blank(name) || place.MatchString(strings.TrimSpace(name)) {
		return "#" + strconv.Itoa(at+1)
	}
	return name
}

// readAnswer finds the answer that a cell means and returns its id.
func readAnswer(q model.Question, cell string) (string, bool) {
	for _, a := range q.Answers {
		if a.Name == cell {
			return a.ID, true
		}
	}
	for _, a := range q.Answers {
		if key(a.Name) == key(cell) {
			return a.ID, true
		}
	}
	if found := place.FindStringSubmatch(strings.TrimSpace(cell)); found != nil {
		if at, _ := strconv.Atoi(found[1]); at >= 1 && at <= len(q.Answers) {
			return q.Answers[at-1].ID, true
		}
	}
	return "", false
}

// readyFor returns the ready set that a cell names, or whose answers it has with a comma or a stroke between them.
func readyFor(cell string) (Set, bool) {
	for _, set := range Sets {
		if set.Label != "" && letters(cell) == letters(set.Label) {
			return set, true
		}
	}
	if strings.Contains(cell, ",") {
		return setWith(strings.Split(cell, ","))
	}
	// N/A has a stroke of its own.
	return setWith(strings.Split(strings.NewReplacer("N/A", "NA", "n/a", "na").Replace(cell), "/"))
}

// setWith returns the ready set that has these answers.
func setWith(names []string) (Set, bool) {
	for _, set := range Sets {
		if slices.EqualFunc(set.Answers, names, func(a model.Answer, name string) bool { return letters(a.Name) == letters(name) }) {
			return set, true
		}
	}
	return Set{}, false
}

// answerCalled is a new answer, with the score and the colour that its name has in the ready sets.
func answerCalled(name string) (answer model.Answer, known bool) {
	if letters(name) == "notapplicable" {
		return unscored(name), true
	}
	for _, id := range []string{"pass", "yesna", "tick"} {
		for _, a := range readySet(id) {
			if letters(a.Name) == letters(name) {
				a.Name = name
				return a, true
			}
		}
	}
	return unscored(name), false
}
