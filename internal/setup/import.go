package setup

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/mail"
	"audit/internal/model"
	"audit/internal/sheets"
)

// ErrChanged means that an import would no longer do what the person was shown.
var ErrChanged = errors.New("something changed since the preview")

// The columns of the file, in the order of the template.
const (
	columnName = iota
	columnCode
	columnAddress
	columnPostcode
	columnTimeZone
	columnLatitude
	columnLongitude
	columnDepartment
	columnTo
	columnCc
	columnBcc
	columnTags
	columnFixer
	columnCount
)

var headings = [columnCount]sheets.Heading{
	{Text: "Name *", Also: []string{"site", "sitename"}},
	{Text: "Code", Also: []string{"sitecode"}},
	{Text: "Address"},
	{Text: "Postcode"},
	{Text: "Time zone"},
	{Text: "Latitude"},
	{Text: "Longitude"},
	{Text: "Department", Also: []string{"company", "companyordepartment"}},
	{Text: "Report emails to", Also: []string{"to", "reportemails"}},
	{Text: "Report emails cc", Also: []string{"cc"}},
	{Text: "Report emails bcc", Also: []string{"bcc"}},
	{Text: "Tags", Also: []string{"tag"}},
	{Text: "Usual fixer", Also: []string{"fixer"}},
}

// fields are the ones of model.SiteDetails that checkSite complains about.
var fields = [columnCount]string{
	"name", "code", "address", "postcode", "timeZone", "latitude", "longitude", "departmentId", "to", "cc", "bcc", "tagIds", "usualFixerId",
}

const (
	sheetName = "Sites"
	// rowsShown is how many rows of each kind a preview has.
	rowsShown    = 100
	siteTagsName = "Site tags"
)

func columnTitle(column int) string { return headings[column].Name() }

// Template is an empty file with the headings that an import knows.
func Template(kind sheets.Kind) ([]byte, error) {
	row := make([]string, columnCount)
	for i, h := range headings {
		row[i] = h.Text
	}
	return sheets.Write(kind, ',', sheetName, [][]string{row})
}

// siteImport is a file, and everything that saving it would do.
type siteImport struct {
	table   sheets.Table
	where   []int // the place of each column in the file, or -1
	ignored []string
	rows    []importRow
	// departments, tags and category are made along with the sites.
	departments, tags []string
	category          tagCategory
}

type tagCategory struct {
	ID   string // empty for a new one
	Name string
}

type importRow struct {
	model.ImportRow
	SiteID string
	Before model.SiteDetails
	After  model.SiteDetails
	// NewDepartment and NewTags are names that nothing has yet.
	NewDepartment string
	NewTags       []string
}

func (row *importRow) wrong(column int, reason string) {
	row.Kind = model.ImportWrong
	row.Problems = append(row.Problems, model.ImportProblem{Column: columnTitle(column), Reason: reason})
}

func (row *importRow) has(column int) bool {
	return slices.ContainsFunc(row.Problems, func(p model.ImportProblem) bool { return p.Column == columnTitle(column) })
}

// CheckImport says what importing a file of sites would do. It changes nothing.
func (s *Service) CheckImport(ctx context.Context, who access.Person, timeZone string, data []byte) (model.ImportPreview, error) {
	in, err := s.planned(ctx, who, timeZone, data)
	if err != nil {
		return model.ImportPreview{}, err
	}
	out := model.ImportPreview{
		Plan: in.id(data), Rows: []model.ImportRow{}, NewDepartments: unique(in.departments), NewTags: unique(in.tags), TagCategory: in.category.Name, Ignored: unique(in.ignored),
	}
	counts := map[model.ImportKind]*int{model.ImportNew: &out.New, model.ImportChanged: &out.Changed, model.ImportUnchanged: &out.Unchanged, model.ImportWrong: &out.Wrong}
	for _, row := range in.rows {
		*counts[row.Kind]++
		if row.Kind != model.ImportUnchanged && *counts[row.Kind] <= rowsShown {
			out.Rows = append(out.Rows, row.ImportRow)
		}
	}
	return out, nil
}

// WrongRows returns a file of the kind that came in with only the rows that are wrong, and what to change in each.
func (s *Service) WrongRows(ctx context.Context, who access.Person, timeZone string, data []byte) ([]byte, sheets.Kind, error) {
	in, err := s.planned(ctx, who, timeZone, data)
	if err != nil {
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
		if place == in.where[columnLatitude] || place == in.where[columnLongitude] {
			return row.RawCell(place)
		}
		return row.Cell(place)
	})
	return out, in.table.Kind, err
}

// Import saves the good rows of a file, all of them or none. plan is the one of the preview: when the file or the
// sites are no longer as they were then, nothing is saved.
func (s *Service) Import(ctx context.Context, who access.Person, timeZone, plan string, data []byte) (model.ImportDone, error) {
	var out model.ImportDone
	in, err := s.read(ctx, data)
	if err != nil {
		return out, err
	}
	return out, access.Tx(ctx, s.db, who, one, func(tx *sql.Tx, who access.Person) error {
		if err := in.fill(ctx, tx, who, timeZone); err != nil {
			return err
		}
		if in.id(data) != plan {
			return ErrChanged
		}
		out, err = s.write(ctx, tx, who.CompanyID, in)
		return err
	})
}

func (s *Service) planned(ctx context.Context, who access.Person, timeZone string, data []byte) (*siteImport, error) {
	in, err := s.read(ctx, data)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return in, in.fill(ctx, tx, who, timeZone)
}

// read reads the file and finds its columns.
func (s *Service) read(ctx context.Context, data []byte) (*siteImport, error) {
	select {
	case s.reading <- struct{}{}:
		defer func() { <-s.reading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	table, err := sheets.Read(ctx, data)
	if reason, ok := sheets.ReasonOf(err); ok {
		return nil, refuse("file", reason)
	}
	if err != nil {
		return nil, err
	}
	in := &siteImport{table: table}
	in.where, in.ignored, err = table.Find(headings[:])
	if reason, ok := sheets.ReasonOf(err); ok {
		return nil, refuse("file", reason)
	}
	if in.where[columnName] < 0 {
		return nil, refuse("file", "This file has no column with the heading Name. Use the headings of the template.")
	}
	if len(table.Rows) == 1 {
		return nil, refuse("file", "This file has no sites under the headings.")
	}
	return in, nil
}

// id stands for the file and for everything that saving it would do.
func (in *siteImport) id(data []byte) string {
	sum := sha256.New()
	file := sha256.Sum256(data)
	sum.Write(file[:])
	// Rows of plain values cannot fail to become JSON.
	_ = json.NewEncoder(sum).Encode([]any{in.rows, in.departments, in.tags, in.category})
	return hex.EncodeToString(sum.Sum(nil))
}

// known is what the company has already. Of a site that the person has no access to it is only the name and the code.
type known struct {
	who         access.Person
	sites       map[string]model.SiteRow
	outside     map[string]bool     // codes of sites without access, also of archived ones
	codes       map[string][]string // sites in use, by code
	archived    map[string]bool     // codes of archived sites
	names       map[string]string   // sites in use, by name, also the ones without access
	setUp       model.SetUp
	departments map[string]string // names by id
	fixers      map[string]string
	tags        map[string]string
	visible     map[string]bool // tags that a site can get
}

func key(text string) string { return strings.ToLower(oneLine(text)) }

func readKnown(ctx context.Context, tx *sql.Tx, who access.Person) (*known, error) {
	k := &known{
		who: who, sites: map[string]model.SiteRow{}, outside: map[string]bool{}, codes: map[string][]string{}, archived: map[string]bool{}, names: map[string]string{},
		departments: map[string]string{}, fixers: map[string]string{}, tags: map[string]string{}, visible: map[string]bool{},
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+detailColumns+` FROM sites s WHERE s.company_id = ? ORDER BY s.id`, who.CompanyID)
	sites, err := scanAll(rows, err, func(rows *sql.Rows, s *model.SiteRow) error { return scanDetails(rows, s) })
	if err != nil {
		return nil, err
	}
	for _, site := range sites {
		code := key(site.Code)
		if !who.Covers(access.Thing{Site: site.ID, Department: site.DepartmentID}) {
			k.outside[code] = true
			if !site.Archived {
				k.names[key(site.Name)] = site.ID
			}
			continue
		}
		if site.Archived {
			k.archived[code] = true
			continue
		}
		k.sites[site.ID] = site
		k.names[key(site.Name)] = site.ID
		if code != "" {
			k.codes[code] = append(k.codes[code], site.ID)
		}
	}
	if k.setUp, err = all(ctx, tx, who); err != nil {
		return nil, err
	}
	for _, d := range k.setUp.Departments {
		k.departments[d.ID] = d.Name
	}
	for _, f := range k.setUp.Fixers {
		k.fixers[f.ID] = f.ShownName
	}
	for _, category := range k.setUp.TagCategories {
		for _, tag := range category.Tags {
			k.tags[tag.ID] = tag.Name
			k.visible[tag.ID] = !tag.Archived && category.Active && category.ShownOn == model.TagUseSites
		}
	}
	return k, nil
}

// fill works out what each row would do.
func (in *siteImport) fill(ctx context.Context, tx *sql.Tx, who access.Person, timeZone string) error {
	k, err := readKnown(ctx, tx, who)
	if err != nil {
		return err
	}
	codes := map[string]int{}
	for _, row := range in.table.Rows[1:] {
		codes[key(row.Cell(in.where[columnCode]))]++
	}
	for _, row := range in.table.Rows[1:] {
		in.rows = append(in.rows, in.row(k, row, codes, timeZone))
	}
	in.checkNames(k)

	departments, tags := map[string]bool{}, map[string]bool{}
	for i := range in.rows {
		row := &in.rows[i]
		if row.Kind == model.ImportWrong {
			continue
		}
		if row.NewDepartment != "" && !departments[key(row.NewDepartment)] {
			departments[key(row.NewDepartment)] = true
			in.departments = append(in.departments, row.NewDepartment)
		}
		for _, tag := range row.NewTags {
			if !tags[key(tag)] {
				tags[key(tag)] = true
				in.tags = append(in.tags, tag)
			}
		}
	}
	return in.chooseCategory(k)
}

// row works out one row on its own, without the names of the other ones.
func (in *siteImport) row(k *known, from sheets.Row, codes map[string]int, timeZone string) importRow {
	cell := func(column int) string { return oneLine(from.Cell(in.where[column])) }
	row := importRow{ImportRow: model.ImportRow{Row: from.Number, Kind: model.ImportNew, Name: cell(columnName), Code: cell(columnCode), Changes: []model.ImportChange{}, Problems: []model.ImportProblem{}}}
	row.Before.TimeZone = timeZone
	code := key(row.Code)
	switch found := k.codes[code]; {
	case code == "":
	case codes[code] > 1:
		row.wrong(columnCode, "Another row has this code too.")
	case k.outside[code]:
		row.wrong(columnCode, "Another site has this code, and you have no access to it.")
	case len(found) > 1:
		row.wrong(columnCode, "More than one site has this code. Give each of them its own first.")
	case len(found) == 1:
		row.Kind, row.SiteID, row.Before = model.ImportUnchanged, found[0], k.sites[found[0]].SiteDetails
		if row.Name == "" {
			row.Name = row.Before.Name
		}
	case k.archived[code]:
		row.wrong(columnCode, "An archived site has this code. Bring it back first.")
	}

	after := row.Before
	after.TagIDs = slices.DeleteFunc(slices.Clone(after.TagIDs), func(id string) bool { return !k.visible[id] })
	row.Before.TagIDs = slices.Clone(after.TagIDs)
	after.Name = row.Name
	if row.SiteID == "" {
		after.Code = row.Code
	}
	for column, into := range map[int]*string{columnAddress: &after.Address, columnPostcode: &after.Postcode, columnTimeZone: &after.TimeZone} {
		if text := cell(column); text != "" {
			*into = text
		}
	}
	for column, into := range map[int]*[]string{columnTo: &after.To, columnCc: &after.Cc, columnBcc: &after.Bcc} {
		if emails := strings.FieldsFunc(cell(column), func(r rune) bool { return r == ',' || r == ';' || r == ' ' }); len(emails) > 0 {
			*into = emails
		}
	}
	for column, into := range [columnCount]**float64{columnLatitude: &after.Latitude, columnLongitude: &after.Longitude} {
		if into == nil || from.RawCell(in.where[column]) == "" {
			continue
		}
		value, err := strconv.ParseFloat(strings.Replace(from.RawCell(in.where[column]), ",", ".", 1), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			row.wrong(column, "Type a number, such as 51.5072.")
			// Then the other one is not on its own.
			value = 0
		}
		*into = &value
	}
	row.chooseDepartment(k, &after, cell(columnDepartment))
	row.chooseTags(k, &after, from.Cell(in.where[columnTags]))
	row.chooseFixer(k, &after, cell(columnFixer))
	row.checkAccess(k.who, after)

	r := &audits.Refusal{}
	checkSite(r, &after)
	for i, field := range fields {
		// Until its code is right nobody knows whether this is a site that has a name already.
		unsure := i == columnName && row.Name == "" && row.has(columnCode)
		if reason := r.Fields[field]; reason != "" && !unsure && !row.has(i) {
			row.wrong(i, reason)
		}
	}
	row.After = after

	old, new := k.texts(row.Before, "", nil), k.texts(after, row.NewDepartment, row.NewTags)
	for i := range headings {
		if row.SiteID == "" {
			old[i] = ""
		}
		if old[i] != new[i] {
			row.Changes = append(row.Changes, model.ImportChange{Column: columnTitle(i), Before: old[i], After: new[i]})
		}
	}
	if row.Kind == model.ImportUnchanged && len(row.Changes) > 0 {
		row.Kind = model.ImportChanged
	}
	return row
}

// checkAccess refuses what the person may not do with a site. Until its code is right nobody knows which one it is.
func (row *importRow) checkAccess(who access.Person, after model.SiteDetails) {
	if row.has(columnCode) {
		return
	}
	with := access.Thing{Site: cmp.Or(row.SiteID, "new"), Department: after.DepartmentID}
	if !who.Covers(with) && !row.has(columnDepartment) {
		row.wrong(columnDepartment, noPlace)
	}
	if who.SeesAllOf(with) {
		return
	}
	for _, list := range []struct {
		column        int
		before, after []string
	}{{columnTo, row.Before.To, after.To}, {columnCc, row.Before.Cc, after.Cc}, {columnBcc, row.Before.Bcc, after.Bcc}} {
		if !sameEmails(list.before, list.after) {
			row.wrong(list.column, noRecipients)
		}
	}
}

func (row *importRow) chooseDepartment(k *known, after *model.SiteDetails, name string) {
	if name == "" || key(name) == key(k.departments[after.DepartmentID]) {
		return
	}
	archived := false
	for _, d := range k.setUp.Departments {
		if key(d.Name) != key(name) {
			continue
		}
		if archived = d.Archived; !archived {
			after.DepartmentID = d.ID
			return
		}
	}
	r := &audits.Refusal{}
	checkLength(r, "", name, maxName)
	switch {
	case archived:
		row.wrong(columnDepartment, "The department "+name+" is archived. Bring it back first.")
	case len(r.Fields) > 0:
		row.wrong(columnDepartment, r.Fields[""])
	case !k.who.May(model.MayEverywhere):
		row.wrong(columnDepartment, "There is no department with this name that you have access to.")
	default:
		after.DepartmentID, row.NewDepartment = "", name
	}
}

func (row *importRow) chooseTags(k *known, after *model.SiteDetails, text string) {
	seen := map[string]bool{"": true}
	for _, name := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' }) {
		if name = oneLine(name); seen[key(name)] {
			continue
		}
		if len(seen) == 1 {
			after.TagIDs = []string{}
		}
		seen[key(name)] = true
		id, reason := k.tag(name)
		switch {
		case reason != "":
			row.wrong(columnTags, reason)
		case id != "":
			after.TagIDs = append(after.TagIDs, id)
		default:
			row.NewTags = append(row.NewTags, name)
		}
	}
}

// tag finds a tag by its name. Without an id and a reason there is none yet.
func (k *known) tag(name string) (id, reason string) {
	archived := false
	for _, category := range k.setUp.TagCategories {
		for _, tag := range category.Tags {
			switch {
			case key(tag.Name) != key(name):
			case tag.Archived:
				archived = true
			case k.visible[tag.ID]:
				return tag.ID, ""
			case !category.Active:
				return "", "The tag " + name + " is in " + category.Name + ", which is not active."
			default:
				return "", "The tag " + name + " is in " + category.Name + ", which is not for sites."
			}
		}
	}
	if archived {
		return "", "The tag " + name + " is archived. Bring it back first."
	}
	if !k.who.May(model.MayEverywhere) {
		return "", "There is no tag " + name + ". Only somebody with access to everything can add one."
	}
	r := &audits.Refusal{}
	checkLength(r, "", name, maxTag)
	return "", r.Fields[""]
}

func (row *importRow) chooseFixer(k *known, after *model.SiteDetails, who string) {
	if who == "" || key(who) == key(k.fixers[after.UsualFixerID]) {
		return
	}
	var found []string
	for _, f := range k.setUp.Fixers {
		if !f.Archived && (key(f.ShownName) == key(who) || key(f.ShownEmail) == key(who)) {
			found = append(found, f.ID)
		}
	}
	switch len(found) {
	case 0:
		row.wrong(columnFixer, "There is no fixer with this name or email. Add them under Fixers first.")
	case 1:
		after.UsualFixerID = found[0]
	default:
		row.wrong(columnFixer, "More than one fixer has this name. Use the email.")
	}
}

// texts is a site as its row in a file would say it.
func (k *known) texts(d model.SiteDetails, newDepartment string, newTags []string) [columnCount]string {
	number := func(value *float64) string {
		if value == nil {
			return ""
		}
		return strconv.FormatFloat(*value, 'f', -1, 64)
	}
	// In one order, because another order is no change.
	sorted := func(list []string) string {
		list = slices.Clone(list)
		slices.SortFunc(list, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
		return strings.Join(list, ", ")
	}
	tags := slices.Clone(newTags)
	for _, id := range d.TagIDs {
		tags = append(tags, k.tags[id])
	}
	department := newDepartment
	if department == "" {
		department = k.departments[d.DepartmentID]
	}
	return [columnCount]string{
		d.Name, d.Code, d.Address, d.Postcode, d.TimeZone, number(d.Latitude), number(d.Longitude), department,
		sorted(d.To), sorted(d.Cc), sorted(d.Bcc), sorted(tags), k.fixers[d.UsualFixerID],
	}
}

// checkNames finds the rows whose name something else has after the import. A site whose row is wrong keeps the name it
// has, which can be one that another row wants, so it looks again until nothing more is wrong.
func (in *siteImport) checkNames(k *known) {
	for again := true; again; {
		again = false
		names := map[string]int{}
		renamed := map[string]bool{}
		for i := range in.rows {
			row := &in.rows[i]
			if row.Kind == model.ImportWrong {
				continue
			}
			names[key(row.Name)]++
			renamed[row.SiteID] = true
		}
		for name, id := range k.names {
			if !renamed[id] {
				names[name]++
			}
		}
		for i := range in.rows {
			row := &in.rows[i]
			if row.Kind == model.ImportWrong || names[key(row.Name)] < 2 || key(row.Name) == key(row.Before.Name) {
				continue
			}
			again = true
			id, taken := k.names[key(row.Name)]
			switch {
			case !taken || renamed[id]:
				row.wrong(columnName, "Another row has this name too.")
			case k.sites[id].ID == "":
				row.wrong(columnName, "Another site has this name, and you have no access to it.")
			case row.Code == "" && k.sites[id].Code != "":
				row.wrong(columnName, "This site is there already. Put its code, "+k.sites[id].Code+", in this row to change it.")
			case row.Code == "":
				row.wrong(columnName, "This site is there already. Give it a code first, and put that in this row to change it.")
			default:
				row.wrong(columnName, "Another site has this name.")
			}
		}
	}
}

// chooseCategory finds the category that new tags go in: the first one for sites.
func (in *siteImport) chooseCategory(k *known) error {
	if len(in.tags) == 0 {
		return nil
	}
	taken := map[string]bool{}
	have := 0
	for _, c := range k.setUp.TagCategories {
		if c.Active && c.ShownOn == model.TagUseSites {
			in.category, have = tagCategory{c.ID, c.Name}, len(c.Tags)
			break
		}
		taken[key(c.Name)] = c.Active
	}
	for n := 2; in.category.Name == ""; n++ {
		if !taken[key(siteTagsName)] {
			in.category.Name = siteTagsName
		} else if name := siteTagsName + " " + strconv.Itoa(n); !taken[key(name)] {
			in.category.Name = name
		}
	}
	if have+len(in.tags) > maxTags {
		return refuse("file", "This file has too many new tags. A category can have up to 1,000.")
	}
	return nil
}

func (s *Service) write(ctx context.Context, tx *sql.Tx, companyID string, in *siteImport) (model.ImportDone, error) {
	var out model.ImportDone
	now := s.now()
	at := db.Time(now)
	newID := func() string { return uuid.Must(uuid.NewV7()).String() }

	departments, tags := map[string]string{}, map[string]string{}
	for _, name := range in.departments {
		id := newID()
		departments[key(name)] = id
		if _, err := tx.ExecContext(ctx, `INSERT INTO departments (id, company_id, name, name_key, created_at, updated_at) VALUES (?, ?, ?, fold(?), ?, ?)`,
			id, companyID, name, name, at, at); err != nil {
			return out, err
		}
	}
	if len(in.tags) > 0 && in.category.ID == "" {
		in.category.ID = newID()
		if _, err := tx.ExecContext(ctx, `INSERT INTO tag_categories (id, company_id, name, name_key, shown_on, created_at, updated_at) VALUES (?, ?, ?, fold(?), 'sites', ?, ?)`,
			in.category.ID, companyID, in.category.Name, in.category.Name, at, at); err != nil {
			return out, err
		}
	}
	for _, name := range in.tags {
		id := newID()
		tags[key(name)] = id
		if _, err := tx.ExecContext(ctx, `INSERT INTO tags (id, company_id, category_id, name, name_key, created_at, updated_at) VALUES (?, ?, ?, ?, fold(?), ?, ?)`,
			id, companyID, in.category.ID, name, name, at, at); err != nil {
			return out, err
		}
	}

	// Two sites can swap their names, so none of them has one while they are written.
	for _, row := range in.rows {
		if row.Kind == model.ImportChanged && key(row.After.Name) != key(row.Before.Name) {
			if _, err := tx.ExecContext(ctx, `UPDATE sites SET name_key = id WHERE id = ?`, row.SiteID); err != nil {
				return out, err
			}
		}
	}
	for _, row := range in.rows {
		id, d := row.SiteID, row.After
		switch row.Kind {
		case model.ImportNew:
			id = newID()
			out.New++
		case model.ImportChanged:
			out.Changed++
		default:
			continue
		}
		if row.NewDepartment != "" {
			d.DepartmentID = departments[key(row.NewDepartment)]
		}
		for _, name := range row.NewTags {
			d.TagIDs = append(d.TagIDs, tags[key(name)])
		}
		if err := writeSite(ctx, tx, companyID, id, row.Kind == model.ImportNew, d, now); err != nil {
			return out, err
		}
		if err := mail.SetSiteRecipients(ctx, tx, companyID, id, d.To, d.Cc, d.Bcc); err != nil {
			return out, err
		}
		if err := setTags(ctx, tx, companyID, model.TagUseSites, id, d.TagIDs); err != nil {
			return out, err
		}
	}
	return out, s.askAgain(ctx, tx, companyID)
}
