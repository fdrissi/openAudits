package checklists

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/sheets"
)

func packedFile(t *testing.T, parts ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	packed := zip.NewWriter(&out)
	for i := 0; i < len(parts); i += 2 {
		part, err := packed.Create(parts[i])
		if err == nil {
			_, err = part.Write([]byte(parts[i+1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := packed.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// wordFile makes a Word file. A line that starts with # is a heading, with * a list item, and with | a table row.
func wordFile(t *testing.T, lines ...string) []byte {
	t.Helper()
	paragraph := func(settings, text string) string {
		return `<w:p><w:pPr>` + settings + `</w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
	}
	var body strings.Builder
	for i, line := range lines {
		table := strings.HasPrefix(line, "|")
		if table && (i == 0 || !strings.HasPrefix(lines[i-1], "|")) {
			body.WriteString("<w:tbl>")
		}
		mark, text, _ := strings.Cut(line, " ")
		switch {
		case table:
			body.WriteString("<w:tr>")
			for cell := range strings.SplitSeq(line[1:], "|") {
				body.WriteString("<w:tc>" + paragraph("", strings.TrimSpace(cell)) + "</w:tc>")
			}
			body.WriteString("</w:tr>")
		case mark == "*":
			body.WriteString(paragraph(`<w:numPr><w:numId w:val="1"/></w:numPr>`, text))
		case mark != "" && strings.Trim(mark, "#") == "":
			body.WriteString(paragraph(fmt.Sprintf(`<w:outlineLvl w:val="%d"/>`, len(mark)-1), text))
		default:
			body.WriteString(paragraph("", line))
		}
		if table && (i == len(lines)-1 || !strings.HasPrefix(lines[i+1], "|")) {
			body.WriteString("</w:tbl>")
		}
	}
	return packedFile(t, "word/document.xml", `<w:document xmlns:w="w"><w:body>`+body.String()+`</w:body></w:document>`)
}

func TestAWordFile(t *testing.T) {
	read := readAs(t, wordFile(t,
		"Our weekly check", "# About this list", "Read it first.",
		"# Kitchen", "* ☐ Is the floor clean?", "## Fridges", "* Is the fridge cold?", "* Is the fridge clean?",
		"# Doors", "Look at every door.", "|No.|Question|Yes|No", "|1|Is the door closed?||", "|2|Is the lock whole?|Yes|see plan", "|3||", "### Outside", "* Is the light on?",
	), "yes")
	var got []string
	for _, section := range read.content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				got = append(got, section.Name+"/"+group.Name+"/"+q.Text)
			}
		}
	}
	want := []string{"Kitchen//Is the floor clean?", "Kitchen/Fridges/Is the fridge cold?", "Kitchen/Fridges/Is the fridge clean?", "Doors//Is the door closed?", "Doors//Is the lock whole?", "Doors/Outside/Is the light on?"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	var left []string
	for _, row := range read.rows {
		if row.Kind == model.FileRowLeftOut {
			left = append(left, fmt.Sprintf("%d %s", row.Number, row.Text))
		}
		if row.Text == "Is the lock whole?" && (len(row.Problems) != 1 || row.Problems[0].Reason != "Left out of this row: Yes, see plan") {
			t.Errorf("got %+v", row)
		}
	}
	if want := []string{"1 Our weekly check", "2 About this list", "3 Read it first.", "10 Look at every door.", "11 No., Question, Yes, No", "14 3"}; !slices.Equal(left, want) {
		t.Errorf("left out %q\nwant     %q", left, want)
	}
	if shown := read.preview(); shown.Plain != 6 || shown.Questions != 6 || shown.Sections != 2 || shown.ToCheck != 1 || shown.LeftOut != 6 || shown.Counted != model.FileUnitLine {
		t.Errorf("preview %+v", shown)
	}
	if answers := read.items[0].Answers; answers[0].Name != "Yes" {
		t.Errorf("got %+v", answers)
	}
}

func TestAWordFileWithoutLists(t *testing.T) {
	read := readAs(t, wordFile(t, "## Kitchen", "Is the floor clean?", "Is the door closed?", "### Fridges", "Is it cold?"), "temperature")
	if got := textsOf(read); len(got) != 3 || len(read.content.Sections) != 1 || read.content.Sections[0].Name != "Kitchen" || read.content.Sections[0].Groups[1].Name != "Fridges" {
		t.Errorf("got %q in %+v", got, read.content.Sections)
	}
	if q := read.items[0]; q.Type != model.QuestionTypeTemperature || q.Unit != celsius || len(q.Answers) != 0 {
		t.Errorf("got %+v", q)
	}
}

func TestFilesOfOneKindWithTheNameOfAnother(t *testing.T) {
	excel, err := sheets.Write(sheets.Excel, 0, "List", [][]string{{"Question"}, {"One"}})
	if err != nil {
		t.Fatal(err)
	}
	const types = "[Content_Types].xml"
	for name, one := range map[string]struct {
		file []byte
		says string
	}{
		"Word with macros":       {packedFile(t, "word/document.xml", "<a/>", "word/vbaProject.bin", "x"), "macros"},
		"macros by its types":    {packedFile(t, types, `<Types ContentType="application/vnd.ms-excel.sheet.macroEnabled.main+xml"/>`, "xl/workbook.xml", "<a/>"), "macros"},
		"another packed file":    {packedFile(t, "ppt/slides.xml", "<a/>"), "not an Excel, CSV or Word"},
		"nothing in it":          {packedFile(t), "not an Excel, CSV or Word"},
		"damaged Word":           {packedFile(t, "word/document.xml", "<w:document>"), "Word file is damaged"},
		"damaged Excel":          {packedFile(t, "xl/workbook.xml", "<workbook>"), "Excel file is damaged"},
		"cut off":                {excel[:len(excel)/2], "damaged"},
		"Word with no questions": {wordFile(t, "# Only a heading"), "no question"},
		"a bomb":                 {packedFile(t, "word/document.xml", strings.Repeat(" ", 60_000_000)), "holds too much"},
	} {
		read := &reading{answers: usualChoice}
		err := read.open(t.Context(), one.file)
		var refusal *audits.Refusal
		if !errors.As(err, &refusal) || !strings.Contains(refusal.Fields["file"], one.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What a file is called is never asked.
	if got := textsOf(readAs(t, excel, usualChoice)); !slices.Equal(got, []string{"One"}) {
		t.Errorf("got %q", got)
	}
}
