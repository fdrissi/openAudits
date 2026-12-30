package schedule

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/sheets"
)

// ErrOtherNow means that an import would no longer do what the person was shown.
var ErrOtherNow = errors.New("something changed since the preview")

const (
	mostImported = 500
	sheetName    = "Schedules"
	// clashesShown is how many others a row of the preview names that have the same audit.
	clashesShown = 3
	// patience is how long an import plans the days of its schedules itself. The job does the rest.
	patience = 3 * time.Second
)

// The columns of the file, in the order of the template, which is the one of the form.
const (
	columnTitle = iota
	columnCategory
	columnDescription
	columnChecklist
	columnSites
	columnPeople
	columnOften
	columnWeekdays
	columnMonthDay
	columnStart
	columnUntil
	columnTimes
	columnFrom
	columnFinish
	columnWarn
	columnNotify
	columnLock
	columnSwap
	columnEarly
	columnCount
)

var headings = [columnCount]sheets.Heading{
	{Text: "Title *", Also: []string{"schedule", "name"}},
	{Text: "Category"},
	{Text: "Description"},
	{Text: "Checklist *"},
	{Text: "Sites *", Also: []string{"site"}},
	{Text: "People *", Also: []string{"person"}},
	{Text: "How often *", Also: []string{"frequency"}},
	{Text: "Weekdays", Also: []string{"weekday", "days"}},
	{Text: "Day of the month"},
	{Text: "Start date *"},
	{Text: "Last date", Also: []string{"enddate"}},
	{Text: "Number of times"},
	{Text: "Start time"},
	{Text: "Finish by *"},
	{Text: "Email before it is due"},
	{Text: "Notify someone else"},
	{Text: "Lock after the due date"},
	{Text: "Allow reassign or swap"},
	{Text: "Allow early start"},
}

// help is the second sheet of the template: what goes in each column, and an example.
var help = [columnCount][2]string{
	columnTitle:       {"What the schedule is called.", "Morning round"},
	columnCategory:    {"A word to find it by.", "Kitchen"},
	columnDescription: {"What the people should know. Up to 500 characters.", "Begin at the back door."},
	columnChecklist:   {"The name of a published checklist.", "Food safety"},
	columnSites:       {"Codes or names, with a semicolon between them. Up to 50.", "HS; Mill Road"},
	columnPeople:      {"Emails or names, with a semicolon between them. Up to 50. Any of them can do the audit.", "amara@example.com; Tom Reed"},
	columnOften:       {"Daily, weekly, monthly, quarterly, yearly, or a number of days, weeks or months.", "Every 2 weeks"},
	columnWeekdays:    {"For weekly and every few weeks. Empty is the weekday of the start date.", "Monday to Friday"},
	columnMonthDay:    {"For monthly, quarterly, yearly and every few months: 1 to 31, last day, or a weekday such as first Monday. Empty is the day of the start date.", "last Friday"},
	columnStart:       {"The first day it can be. Today or later.", "2027-01-31"},
	columnUntil:       {"The last day it can be. Empty when it goes on.", "2027-12-31"},
	columnTimes:       {"Instead of a last date: after how many times it ends.", "12"},
	columnFrom:        {"The time at the site when it can start. Empty for any time of the day.", "07:30"},
	columnFinish:      {"The time at the site when it is due.", "15:00"},
	columnWarn:        {"How long before it is due the people get an email. Empty for no email.", "24 hours"},
	columnNotify:      {"The email of somebody who hears when it is done or late.", "manager@example.com"},
	columnLock:        {"Yes when a late audit cannot be started any more.", "yes"},
	columnSwap:        {"Yes when the people can hand it to each other.", "no"},
	columnEarly:       {"How long before the start time it can start. Empty for not at all.", "1 day 6 hours"},
}

// Template is an empty file with the headings that an import knows. An Excel file has a second sheet that explains them.
func Template(kind sheets.Kind) ([]byte, error) {
	row, about := make([]string, columnCount), [][]string{{"Column", "What to type", "Example"}}
	for i, h := range headings {
		row[i] = h.Text
		about = append(about, []string{h.Text, help[i][0], help[i][1]})
	}
	about = append(about, []string{"", "Columns with * are needed in every row.", ""})
	return sheets.WriteAll(kind, ',', sheets.Sheet{Name: sheetName, Rows: [][]string{row}}, sheets.Sheet{Name: "How to fill in", Rows: about, Widths: []float64{26, 110, 30}})
}

// scheduleImport is a file, and every schedule that saving it would add.
type scheduleImport struct {
	table   sheets.Table
	where   []int // the place of each column in the file, or -1
	ignored []string
	rows    []importRow
}

type importRow struct {
	Row      int
	Kind     model.ImportKind
	Details  model.ScheduleDetails
	Problems []model.ImportProblem
}

func (row *importRow) wrong(column int, reason string) {
	row.Kind = model.ImportWrong
	row.Problems = append(row.Problems, model.ImportProblem{Column: headings[column].Name(), Reason: reason})
}

func (row *importRow) has(column int) bool {
	return slices.ContainsFunc(row.Problems, func(p model.ImportProblem) bool { return p.Column == headings[column].Name() })
}

// CheckImport says what importing a file of schedules would do. It changes nothing.
func (s *Service) CheckImport(ctx context.Context, who access.Person, data []byte) (model.ScheduleImport, error) {
	out := model.ScheduleImport{Rows: []model.ScheduleImportRow{}}
	in, err := s.read(ctx, data)
	if err != nil {
		return out, err
	}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	k, err := s.fill(ctx, tx, who, in)
	if err != nil {
		return out, err
	}
	out.Plan, out.Ignored = in.id(data), unique(in.ignored)
	for _, row := range in.rows {
		switch row.Kind {
		case model.ImportNew:
			out.New++
		case model.ImportUnchanged:
			out.Unchanged++
			continue
		case model.ImportWrong:
			out.Wrong++
		}
		out.Rows = append(out.Rows, model.ScheduleImportRow{
			Row: row.Row, Kind: row.Kind, Details: row.Details, Problems: row.Problems,
			ChecklistName: k.names[row.Details.ChecklistID], SiteNames: k.named(row.Details.SiteIDs), PeopleNames: k.named(row.Details.PeopleIDs), Clashes: []model.ScheduleImportClash{},
		})
	}
	return out, s.findClashes(ctx, tx, who.CompanyID, out.Rows)
}

// WrongRows returns a file of the kind that came in with only the rows that are wrong, and what to change in each.
func (s *Service) WrongRows(ctx context.Context, who access.Person, data []byte) ([]byte, sheets.Kind, error) {
	in, err := s.read(ctx, data)
	if err != nil {
		return nil, "", err
	}
	if _, err := s.fill(ctx, s.db.Read, who, in); err != nil {
		return nil, "", err
	}
	var wrong []sheets.Wrong
	for i, row := range in.rows {
		if row.Kind != model.ImportWrong {
			continue
		}
		var reasons []string
		for _, p := range row.Problems {
			reasons = append(reasons, p.Column+": "+p.Reason)
		}
		wrong = append(wrong, sheets.Wrong{Row: in.table.Rows[i+1], Reason: strings.Join(reasons, " ")})
	}
	out, err := in.table.Corrected(sheetName, wrong, func(row sheets.Row, place int) string {
		// The new file has only texts, so that a date is the same one in every country.
		if day, ok := in.table.Date(row, place); ok && (place == in.where[columnStart] || place == in.where[columnUntil]) {
			return day
		}
		if clock, ok := in.table.Clock(row, place); ok && (place == in.where[columnFrom] || place == in.where[columnFinish]) {
			return clock
		}
		return row.Cell(place)
	})
	return out, in.table.Kind, err
}

// Import adds the schedules of the good rows of a file, all of them or none. plan is the one of the preview: when the
// file or what it names is no longer as it was then, nothing is saved. What is there already is not added again.
func (s *Service) Import(ctx context.Context, who access.Person, plan string, data []byte) (model.ImportDone, error) {
	in, err := s.read(ctx, data)
	if err != nil {
		return model.ImportDone{}, err
	}
	var ids []string
	if err := access.Tx(ctx, s.db, who, access.Needs{model.MaySetUp}, func(tx *sql.Tx, who access.Person) error {
		if _, err := s.fill(ctx, tx, who, in); err != nil {
			return err
		}
		if in.id(data) != plan {
			return ErrOtherNow
		}
		now := s.now()
		for _, row := range in.rows {
			if row.Kind != model.ImportNew {
				continue
			}
			id := uuid.Must(uuid.NewV7()).String()
			if err := add(ctx, tx, who, id, row.Details, db.Time(now)); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return Soon(ctx, tx, now)
	}); err != nil {
		return model.ImportDone{}, err
	}
	for began := time.Now(); len(ids) > 0 && time.Since(began) < patience; ids = ids[1:] {
		if err := s.plan(ctx, ids[0]); err != nil {
			// The schedules are saved, and the job plans them again.
			break
		}
	}
	return model.ImportDone{New: in.count(model.ImportNew)}, nil
}

func (in *scheduleImport) count(kind model.ImportKind) (n int) {
	for _, row := range in.rows {
		if row.Kind == kind {
			n++
		}
	}
	return n
}

// read reads the file and finds its columns.
func (s *Service) read(ctx context.Context, data []byte) (*scheduleImport, error) {
	select {
	case s.reading <- struct{}{}:
		defer func() { <-s.reading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	refuse := func(reason string) error {
		r := &audits.Refusal{}
		r.Add("file", reason)
		return r
	}
	in := &scheduleImport{}
	table, err := sheets.Read(ctx, data)
	if err == nil {
		in.table = table
		in.where, in.ignored, err = table.Find(headings[:])
	}
	if reason, ok := sheets.ReasonOf(err); ok {
		return nil, refuse(reason)
	}
	if err != nil {
		return nil, err
	}
	var missing []string
	for i, h := range headings {
		if in.where[i] < 0 && h.Text != h.Name() {
			missing = append(missing, h.Name())
		}
	}
	switch rows := len(table.Rows) - 1; {
	case len(missing) == 1:
		return nil, refuse("This file has no column with the heading " + missing[0] + ". Use the headings of the template.")
	case len(missing) > 1:
		return nil, refuse("This file has no columns with these headings: " + strings.Join(missing, ", ") + ". Use the headings of the template.")
	case rows == 0:
		return nil, refuse("This file has no schedules under the headings.")
	case rows > mostImported:
		return nil, refuse(fmt.Sprintf("This file has %d schedules. Import up to %d at a time.", rows, mostImported))
	}
	return in, nil
}

// id stands for the file and for everything that saving it would do.
func (in *scheduleImport) id(data []byte) string {
	sum := sha256.New()
	file := sha256.Sum256(data)
	sum.Write(file[:])
	// Rows of plain values cannot fail to become JSON.
	_ = json.NewEncoder(sum).Encode(in.rows)
	return hex.EncodeToString(sum.Sum(nil))
}

// choice is a checklist, a site or a person that a cell can name.
type choice struct {
	ID, Name string
	// Short is the code of a site or the email of a person.
	Short string
	// Gone says why nobody can choose it now.
	Gone string
}

// list finds choices by what a person types.
type list struct {
	one     string // such as "site"
	short   string // such as "code"
	byName  map[string][]choice
	byShort map[string][]choice
}

// known is what the company has.
type known struct {
	checklists, sites, people list
	names                     map[string]string // of all of them by id
	zones, departments        map[string]string // of the sites by id
	// there are the schedules that go on, by what counts in them.
	there map[string]bool
}

func (k *known) named(ids []string) []string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = k.names[id]
	}
	return names
}

func key(text string) string { return strings.ToLower(oneLine(text)) }

// readKnown reads what somebody has access to. All else is as if it was not there.
func readKnown(ctx context.Context, q db.Queryer, who access.Person, in *scheduleImport) (*known, error) {
	k := &known{
		checklists: list{one: "checklist"}, sites: list{one: "site", short: "code"}, people: list{one: "person", short: "email"},
		names: map[string]string{}, zones: map[string]string{}, departments: map[string]string{}, there: map[string]bool{},
	}
	checklists, which := who.Covered(``, `id`)
	sites, places := who.Covered(`id`, ``)
	for _, from := range []struct {
		into  *list
		query string
		args  []any
	}{
		{&k.checklists, `SELECT id, name, '', iif(archived_at IS NOT NULL, 'is archived. Bring it back first.', iif(current_version_id IS NULL, 'is not published yet. Publish it first.', '')), '', '' FROM checklists WHERE company_id = ? AND ` + checklists + ` ORDER BY id`, which},
		{&k.sites, `SELECT id, name, code, iif(archived_at IS NOT NULL, 'is archived. Bring it back first.', ''), time_zone, coalesce(department_id, '') FROM sites WHERE company_id = ? AND ` + sites + ` ORDER BY id`, places},
		{&k.people, `SELECT id, trim(first_name || ' ' || last_name), email, iif(disabled_at IS NOT NULL, 'cannot sign in any more. Choose somebody else.', iif(` + access.Has(model.MayDoAudits, `u`) + `, '', 'cannot do audits. Choose somebody else.')), '', '' FROM users u WHERE company_id = ? ORDER BY id`, nil},
	} {
		from.into.byName, from.into.byShort = map[string][]choice{}, map[string][]choice{}
		rows, err := q.QueryContext(ctx, from.query, append([]any{who.CompanyID}, from.args...)...)
		if _, err = scanAll(rows, err, func(rows *sql.Rows, c *choice) error {
			var zone, department string
			if err := rows.Scan(&c.ID, &c.Name, &c.Short, &c.Gone, &zone, &department); err != nil {
				return err
			}
			from.into.byName[key(c.Name)] = append(from.into.byName[key(c.Name)], *c)
			if c.Short != "" {
				from.into.byShort[key(c.Short)] = append(from.into.byShort[key(c.Short)], *c)
			}
			k.names[c.ID], k.zones[c.ID], k.departments[c.ID] = c.Name, zone, department
			return nil
		}); err != nil {
			return nil, err
		}
	}
	var titles []string
	for _, row := range in.table.Rows[1:] {
		titles = append(titles, oneLine(row.Cell(in.where[columnTitle])))
	}
	asked, err := json.Marshal(titles)
	if err != nil {
		return nil, err
	}
	there, err := views(ctx, q, who, `s.stopped_from IS NULL AND s.title_key IN (SELECT fold(value) FROM json_each(?))`, string(asked))
	for _, v := range there {
		if v.OtherSites == 0 {
			k.there[core(v.ScheduleDetails)] = true
		}
	}
	return k, err
}

// find returns the id of what a cell names, or why it cannot be used.
func (l *list) find(text string) (id, reason string) {
	inUse := func(all []choice) []choice {
		return slices.DeleteFunc(slices.Clone(all), func(c choice) bool { return c.Gone != "" })
	}
	short, name := inUse(l.byShort[key(text)]), inUse(l.byName[key(text)])
	both := slices.Concat(short, name)
	same := !slices.ContainsFunc(both, func(c choice) bool { return c.ID != both[0].ID })
	switch gone := slices.Concat(l.byShort[key(text)], l.byName[key(text)]); {
	case len(both) > 0 && same:
		return both[0].ID, ""
	case len(short) > 1:
		return "", "More than one " + l.one + " has the " + l.short + " " + text + ". Use the name, or give each its own " + l.short + " first."
	case len(short) == 1:
		return "", text + " is the " + l.short + " of " + short[0].Name + " and the name of another " + l.one + ". Type " + short[0].Name + " for the first one, or the " + l.short + " of the other one."
	case len(name) > 1:
		return "", "More than one " + l.one + " is called " + text + ". Use the " + l.short + "."
	case len(gone) > 0:
		return "", text + " " + gone[0].Gone
	}
	called := "name"
	if l.short != "" {
		called = l.short + " or name"
	}
	reason = "There is no " + l.one + " with the " + called + " " + text + "."
	if strings.Contains(text, ",") && l.short != "" {
		reason += " Put a semicolon between two of them."
	}
	return "", reason
}

// core is what counts in a schedule, as a text. Two of them with the same plan the same audits.
func core(d model.ScheduleDetails) string {
	r := d.Rule
	only := model.Rule{Start: r.Start, Ends: r.Ends}
	only.Every, only.Unit = step(r)
	switch only.Unit {
	case model.RuleUnitWeeks:
		only.Weekdays = r.Weekdays
	case model.RuleUnitMonths:
		only.MonthDay = r.MonthDay
		switch r.MonthDay {
		case model.MonthDayNumber:
			only.Day = r.Day
		case model.MonthDayWeekday:
			only.Week, only.Weekday = r.Week, r.Weekday
		}
	}
	switch r.Ends {
	case model.EndsCount:
		only.Times = r.Times
	case model.EndsDate:
		only.Until = r.Until
	}
	if !d.Warns {
		d.WarnNumber, d.WarnUnit = 0, ""
	}
	if !d.Notifies {
		d.Notify = ""
	}
	if !d.Early {
		d.EarlyDays, d.EarlyHours = 0, 0
	}
	d.Rule, d.SiteIDs, d.PeopleIDs = only, slices.Sorted(slices.Values(d.SiteIDs)), slices.Sorted(slices.Values(d.PeopleIDs))
	text, _ := json.Marshal(d) // plain values
	return string(text)
}

// fill works out what each row would do.
func (s *Service) fill(ctx context.Context, q db.Queryer, who access.Person, in *scheduleImport) (*known, error) {
	k, err := readKnown(ctx, q, who, in)
	if err != nil {
		return nil, err
	}
	first := map[string]int{}
	for _, from := range in.table.Rows[1:] {
		row := s.row(who, k, in, from)
		if row.Kind == model.ImportNew {
			if at := first[core(row.Details)]; at > 0 {
				row.wrong(columnTitle, "Row "+strconv.Itoa(at)+" is the same schedule. Keep one of them.")
			} else {
				first[core(row.Details)] = row.Row
			}
		}
		in.rows = append(in.rows, row)
	}
	return k, nil
}

// row reads one row on its own.
func (s *Service) row(who access.Person, k *known, in *scheduleImport, from sheets.Row) importRow {
	row := importRow{Row: from.Number, Kind: model.ImportNew, Problems: []model.ImportProblem{}}
	cell := func(column int) string { return oneLine(from.Cell(in.where[column])) }
	// read gives a cell with something in it to a function that knows what it can say.
	read := func(column int, understand func(text string) (reason string)) {
		if text := cell(column); text != "" {
			if reason := understand(text); reason != "" {
				row.wrong(column, reason)
			}
		}
	}
	d := &row.Details
	d.Title, d.Category, d.Description, d.Notify = cell(columnTitle), cell(columnCategory), from.Cell(in.where[columnDescription]), cell(columnNotify)
	d.Notifies = d.Notify != ""

	read(columnChecklist, func(text string) (reason string) {
		d.ChecklistID, reason = k.checklists.find(text)
		return reason
	})
	d.SiteIDs = row.choose(columnSites, &k.sites, from.Cell(in.where[columnSites]))
	d.PeopleIDs = row.choose(columnPeople, &k.people, from.Cell(in.where[columnPeople]))

	date := func(column int, into *string) {
		if day, ok := in.table.Date(from, in.where[column]); ok {
			*into = day
			return
		}
		read(column, func(text string) (reason string) {
			*into, reason = dateIn(text)
			return reason
		})
	}
	clock := func(column int, into *string) {
		if at, ok := in.table.Clock(from, in.where[column]); ok {
			*into = at
			return
		}
		read(column, func(text string) (reason string) {
			*into, reason = timeIn(text)
			return reason
		})
	}
	date(columnStart, &d.Rule.Start)
	date(columnUntil, &d.Rule.Until)
	clock(columnFrom, &d.StartTime)
	clock(columnFinish, &d.FinishBy)
	in.rule(&row, d, read)

	d.WarnUnit = model.WarnUnitHours
	read(columnWarn, func(text string) string {
		parts := before.FindStringSubmatch(strings.ToLower(text))
		if parts == nil {
			return typeWarn
		}
		d.Warns, d.WarnUnit = true, model.WarnUnit(parts[2]+"s")
		d.WarnNumber, _ = strconv.Atoi(parts[1])
		return ""
	})
	read(columnEarly, func(text string) string {
		parts := early.FindStringSubmatch(strings.ToLower(text))
		if parts == nil {
			return typeEarly
		}
		d.Early = true
		// One that is not there is 0.
		d.EarlyDays, _ = strconv.Atoi(parts[1])
		d.EarlyHours, _ = strconv.Atoi(parts[2])
		return ""
	})
	for column, into := range map[int]*bool{columnLock: &d.Locks, columnSwap: &d.Swaps} {
		read(column, func(text string) (reason string) {
			*into, reason = yesIn(text)
			return reason
		})
	}

	tidy(d)
	if row.Kind == model.ImportNew && k.there[core(*d)] {
		row.Kind = model.ImportUnchanged
		return row
	}
	var zones []string
	for _, id := range d.SiteIDs {
		zones = append(zones, k.zones[id])
	}
	wrong := Check(*d, earliest(s.now(), zones), "", "")
	for _, c := range complaints {
		if reason := wrong[c.field]; reason != "" && !row.has(c.column) {
			if cell(c.column) == "" && c.empty != "" {
				reason = c.empty
			}
			row.wrong(c.column, reason)
		}
	}
	if d.ChecklistID != "" && slices.ContainsFunc(d.SiteIDs, func(id string) bool {
		return !who.Covers(access.Thing{Site: id, Department: k.departments[id], Checklist: d.ChecklistID})
	}) {
		row.wrong(columnSites, notTogether)
	}
	slices.SortStableFunc(row.Problems, func(a, b model.ImportProblem) int { return cmp.Compare(columnOf(a), columnOf(b)) })
	return row
}

func columnOf(p model.ImportProblem) int {
	return slices.IndexFunc(headings[:], func(h sheets.Heading) bool { return h.Name() == p.Column })
}

// complaints say which column has what Check complains about, and what to say when the cell is empty.
var complaints = []struct {
	field  string
	column int
	empty  string
}{
	{"title", columnTitle, ""},
	{"category", columnCategory, ""},
	{"description", columnDescription, ""},
	{"checklistId", columnChecklist, "Type the name of a checklist."},
	{"siteIds", columnSites, "Type at least one site."},
	{"peopleIds", columnPeople, "Type at least one person."},
	{"frequency", columnOften, typeOften},
	{"every", columnOften, ""},
	{"weekdays", columnWeekdays, ""},
	{"day", columnMonthDay, ""},
	{"start", columnStart, typeDate},
	{"until", columnUntil, ""},
	{"times", columnTimes, ""},
	{"rule", columnStart, ""},
	{"startTime", columnFrom, ""},
	{"finishBy", columnFinish, typeTime},
	{"warnNumber", columnWarn, ""},
	{"notify", columnNotify, ""},
	{"early", columnEarly, ""},
}

// choose reads a cell with one or more names in it.
func (row *importRow) choose(column int, l *list, text string) []string {
	ids := []string{}
	for _, name := range strings.FieldsFunc(text, func(r rune) bool { return r == ';' || r == '\n' }) {
		if name = oneLine(name); name == "" {
			continue
		}
		id, reason := l.find(name)
		if reason != "" {
			row.wrong(column, reason)
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// rule reads the columns that say on which days. What is left empty is as the form suggests it for the start date.
func (in *scheduleImport) rule(row *importRow, d *model.ScheduleDetails, read func(column int, understand func(text string) string)) {
	r := &d.Rule
	r.Every, r.Unit, r.MonthDay, r.Ends = 2, model.RuleUnitWeeks, model.MonthDayNumber, model.EndsNever
	// Without a start date the row is wrong anyway, and any day does.
	start := day(r.Start)
	r.Weekdays, r.Day, r.Week, r.Weekday = []int{weekday(start)}, start.Day(), (start.Day()+6)/7, weekday(start)
	read(columnOften, func(text string) string { return oftenIn(text, r) })
	unit := model.RuleUnit("")
	if r.Frequency != "" {
		_, unit = step(*r)
	}
	read(columnWeekdays, func(text string) (reason string) {
		if unit == model.RuleUnitDays || unit == model.RuleUnitMonths {
			return "Leave this empty, or make it weekly or every few weeks."
		}
		r.Weekdays, reason = weekdaysIn(text)
		return reason
	})
	read(columnMonthDay, func(text string) string {
		if unit == model.RuleUnitDays || unit == model.RuleUnitWeeks {
			return "Leave this empty, or make it monthly, quarterly, yearly or every few months."
		}
		return monthDayIn(text, r)
	})
	if r.Until != "" {
		r.Ends = model.EndsDate
	}
	read(columnTimes, func(text string) string {
		times, err := strconv.Atoi(text)
		if err != nil {
			return typeCount
		}
		if r.Until != "" {
			return "Fill in a last date or a number of times, not both."
		}
		r.Ends, r.Times = model.EndsCount, times
		return ""
	})
}

// lookAhead is how far the rows of a file are compared, in days. It is a multiple of 64.
const lookAhead = 12 * 64

// daySet has a bit for each day from today on.
type daySet [lookAhead / 64]uint64

// findClashes says for each new row which schedules and which other rows have the same checklist at the same site on
// the same day. Of the schedules only the days that are planned already count.
func (s *Service) findClashes(ctx context.Context, q db.Queryer, companyID string, rows []model.ScheduleImportRow) error {
	now := s.now()
	today := now.UTC().AddDate(0, 0, -1)
	first, last := today.Format(time.DateOnly), today.AddDate(0, 0, lookAhead-1).Format(time.DateOnly)
	type plan struct {
		days  daySet
		sites map[string]bool
	}
	plans := make([]plan, len(rows))
	add := func(row *model.ScheduleImportRow, c model.ScheduleImportClash) {
		if row.ClashCount++; row.ClashCount <= clashesShown {
			row.Clashes = append(row.Clashes, c)
		}
	}
	others := map[string][]*sameChecklist{}
	for i := range rows {
		row := &rows[i]
		if row.Kind != model.ImportNew {
			continue
		}
		plans[i].sites = map[string]bool{}
		for _, id := range row.Details.SiteIDs {
			plans[i].sites[id] = true
		}
		for _, on := range Days(row.Details.Rule, first, last) {
			n := int(day(on).Sub(day(first)).Hours() / 24)
			plans[i].days[n/64] |= 1 << (n % 64)
		}
		there, read := others[row.Details.ChecklistID]
		if !read {
			var err error
			if there, err = readOthers(ctx, q, companyID, row.Details.ChecklistID, first, now); err != nil {
				return err
			}
			others[row.Details.ChecklistID] = there
		}
		found := []model.ScheduleClash{}
		for _, other := range there {
			on, at := 64, 0
			for n, id := range row.Details.SiteIDs {
				if same := other.days[id] & plans[i].days[0]; same != 0 && bits.TrailingZeros64(same) < on {
					on, at = bits.TrailingZeros64(same), n
				}
			}
			if on < 64 {
				found = append(found, model.ScheduleClash{SiteName: row.SiteNames[at], Day: day(first).AddDate(0, 0, on).Format(time.DateOnly), Title: other.title})
			}
		}
		slices.SortStableFunc(found, func(a, b model.ScheduleClash) int { return strings.Compare(a.Day, b.Day) })
		for _, c := range found {
			add(row, model.ScheduleImportClash{ScheduleClash: c})
		}
	}
	for i := range rows {
		for j := i + 1; j < len(rows); j++ {
			a, b := &rows[i], &rows[j]
			if a.Kind != model.ImportNew || b.Kind != model.ImportNew || a.Details.ChecklistID != b.Details.ChecklistID {
				continue
			}
			on := plans[i].days.both(plans[j].days)
			site := slices.IndexFunc(a.Details.SiteIDs, func(id string) bool { return plans[j].sites[id] })
			if on < 0 || site < 0 {
				continue
			}
			clash := model.ScheduleClash{SiteName: a.SiteNames[site], Day: day(first).AddDate(0, 0, on).Format(time.DateOnly)}
			clash.Title = b.Details.Title
			add(a, model.ScheduleImportClash{ScheduleClash: clash, Row: b.Row})
			clash.Title = a.Details.Title
			add(b, model.ScheduleImportClash{ScheduleClash: clash, Row: a.Row})
		}
	}
	return nil
}

// sameChecklist is a schedule that is there already, with a bit for each planned day from the first one on by site.
type sameChecklist struct {
	title string
	days  map[string]uint64
}

// readOthers reads the days of every schedule with a checklist. They are planned for less than 64 days.
func readOthers(ctx context.Context, q db.Queryer, companyID, checklistID, first string, now time.Time) ([]*sameChecklist, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT s.id, s.title, o.site_id, sum(1 << CAST(julianday(o.day) - julianday(?) AS INTEGER)) FROM schedules s JOIN occurrences o ON o.schedule_id = s.id JOIN schedule_versions v ON v.id = o.version_id
		 WHERE s.company_id = ? AND v.checklist_id = ? AND o.day >= ? AND o.day < date(?, '+63 days') AND o.state <> 'dropped' AND (o.state <> 'planned' OR o.due_at > ?)
		 GROUP BY s.id, o.site_id ORDER BY s.title_key, s.id`, first, companyID, checklistID, first, first, db.Time(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all, last := []*sameChecklist{}, ""
	for rows.Next() {
		var id, title, siteID string
		var days int64
		if err := rows.Scan(&id, &title, &siteID, &days); err != nil {
			return nil, err
		}
		if id != last {
			all, last = append(all, &sameChecklist{title: title, days: map[string]uint64{}}), id
		}
		all[len(all)-1].days[siteID] = uint64(days)
	}
	return all, rows.Err()
}

// both returns the first day that two sets have, or -1.
func (s daySet) both(other daySet) int {
	for i := range s {
		if same := s[i] & other[i]; same != 0 {
			return i*64 + bits.TrailingZeros64(same)
		}
	}
	return -1
}
