package word

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const (
	open1  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><w:body>`
	close1 = `<w:sectPr/></w:body></w:document>`
	// The names are the same in every language, and the ids are not.
	styles = `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
		<w:style w:styleId="berschrift1"><w:name w:val="heading 1"/><w:pPr><w:outlineLvl w:val="0"/></w:pPr></w:style>
		<w:style w:styleId="berschrift2"><w:name w:val="Heading 2"/></w:style>
		<w:style w:styleId="Own"><w:name w:val="Our title"/><w:basedOn w:val="berschrift2"/></w:style>
		<w:style w:styleId="Outlined"><w:name w:val="Outlined"/><w:pPr><w:outlineLvl w:val="2"/></w:pPr></w:style>
		<w:style w:styleId="Bullets"><w:name w:val="List Bullet"/><w:pPr><w:numPr><w:numId w:val="3"/></w:numPr></w:pPr></w:style>
		<w:style w:styleId="Loop"><w:name w:val="Loop"/><w:basedOn w:val="Loop"/></w:style>
	</w:styles>`
)

func file(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	packed := zip.NewWriter(&out)
	for name, content := range parts {
		part, err := packed.Create(name)
		if err == nil {
			_, err = part.Write([]byte(content))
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

func document(t *testing.T, body string) []byte {
	return file(t, map[string]string{"word/document.xml": open1 + body + close1, "word/styles.xml": styles})
}

func p(style, text string) string {
	if style != "" {
		style = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
	}
	return `<w:p>` + style + `<w:r><w:t xml:space="preserve">` + text + `</w:t></w:r></w:p>`
}

func TestRead(t *testing.T) {
	cell := func(text string) string { return `<w:tc>` + p("", text) + `</w:tc>` }
	for name, one := range map[string]struct {
		body string
		want []Block
	}{
		"headings in another language": {
			p("berschrift1", "Kitchen") + p("berschrift2", "Fridges") + p("Own", "Freezers") + p("Outlined", "Doors") + p("Nowhere", "Text") + p("Loop", "Text"),
			[]Block{{Kind: Heading, Level: 1, Text: "Kitchen"}, {Kind: Heading, Level: 2, Text: "Fridges"}, {Kind: Heading, Level: 2, Text: "Freezers"}, {Kind: Heading, Level: 3, Text: "Doors"}, {Text: "Text"}, {Text: "Text"}},
		},
		"a level of its own": {
			`<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:r><w:t>One</w:t></w:r></w:p><w:p><w:pPr><w:pStyle w:val="berschrift1"/><w:outlineLvl w:val="9"/></w:pPr><w:r><w:t>Two</w:t></w:r></w:p>`,
			[]Block{{Kind: Heading, Level: 2, Text: "One"}, {Text: "Two"}},
		},
		"lists": {
			p("Bullets", "One") + `<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Two</w:t></w:r></w:p>` +
				`<w:p><w:pPr><w:pStyle w:val="Bullets"/><w:numPr><w:numId w:val="0"/></w:numPr></w:pPr><w:r><w:t>Three</w:t></w:r></w:p>`,
			[]Block{{Kind: Item, Text: "One"}, {Kind: Item, Text: "Two"}, {Text: "Three"}},
		},
		"text in pieces": {
			`<w:p><w:r><w:t>Is the </w:t></w:r><w:proofErr/><w:hyperlink><w:r><w:rPr><w:b/></w:rPr><w:t>do</w:t></w:r></w:hyperlink><w:r><w:t>or</w:t><w:br/><w:t>closed</w:t><w:tab/><w:t>?</w:t></w:r></w:p>` + p("", "  ") + p("", "a &amp; b"),
			[]Block{{Text: "Is the door closed ?"}, {Text: "a & b"}},
		},
		"tracked changes": {
			`<w:p><w:pPr><w:pStyle w:val="berschrift1"/><w:pPrChange><w:pPr><w:pStyle w:val="Bullets"/><w:outlineLvl w:val="5"/></w:pPr></w:pPrChange></w:pPr>` +
				`<w:ins><w:r><w:t>New</w:t></w:r></w:ins><w:del><w:r><w:delText>Old</w:delText><w:t>Old</w:t></w:r></w:del><w:moveFrom><w:r><w:t>Gone</w:t></w:r></w:moveFrom><w:moveTo><w:r><w:t>er</w:t></w:r></w:moveTo></w:p>`,
			[]Block{{Kind: Heading, Level: 1, Text: "Newer"}},
		},
		"fields and boxes": {
			`<w:p><w:r><w:instrText>PAGE 1</w:instrText></w:r><w:r><w:t>Outside</w:t></w:r><w:r><mc:AlternateContent><mc:Choice><w:txbxContent>` + p("", "Inside") + `</w:txbxContent></mc:Choice><mc:Fallback><w:txbxContent>` + p("", "Inside") + `</w:txbxContent></mc:Fallback></mc:AlternateContent></w:r></w:p>`,
			[]Block{{Text: "Inside"}, {Text: "Outside"}},
		},
		"tables": {
			`<w:tbl><w:tr><w:trPr><w:tblHeader/></w:trPr>` + cell("Area") + cell("Check") + `</w:tr><w:tr><w:trPr><w:tblHeader w:val="0"/></w:trPr>` + cell("") + `<w:tc>` + p("berschrift1", "One") + p("", "two") + `<w:tbl><w:tr>` + cell("deep") + `</w:tr></w:tbl></w:tc></w:tr><w:tr>` + cell(" ") + `</w:tr></w:tbl>` + p("", "After"),
			[]Block{{Kind: Row, Cells: []string{"Area", "Check"}, Titles: true, First: true}, {Kind: Row, Cells: []string{"", "One two deep"}}, {Text: "After"}},
		},
	} {
		got, err := Read(t.Context(), document(t, one.body))
		if err != nil || !reflect.DeepEqual(got, one.want) {
			t.Errorf("%s\ngot  %+v, %v\nwant %+v", name, got, err, one.want)
		}
	}
}

func TestPartsAreFoundByWhatTheyAreFor(t *testing.T) {
	const rels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">%s</Relationships>`
	got, err := Read(t.Context(), file(t, map[string]string{
		"_rels/.rels":                   fmt.Sprintf(rels, `<Relationship Type="http://purl.oclc.org/ooxml/officeDocument/relationships/officeDocument" Target="/word/document2.xml"/>`),
		"word/_rels/document2.xml.rels": fmt.Sprintf(rels, `<Relationship Type="x/styles" Target="other/looks.xml"/>`),
		"word/other/looks.xml":          styles,
		"word/document2.xml":            open1 + p("berschrift1", "Found") + close1,
	}))
	if err != nil || len(got) != 1 || got[0].Kind != Heading {
		t.Errorf("got %+v, %v", got, err)
	}
	// Without a list of styles everything is plain text.
	got, err = Read(t.Context(), file(t, map[string]string{"word/document.xml": open1 + p("berschrift1", "Found") + close1}))
	if err != nil || len(got) != 1 || got[0].Kind != Paragraph {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestFilesThatAreRefused(t *testing.T) {
	for name, one := range map[string]struct {
		data []byte
		want error
	}{
		"not packed":     {[]byte("PK\x03\x04"), ErrDamaged},
		"no document":    {file(t, map[string]string{"word/other.xml": ""}), ErrDamaged},
		"empty document": {file(t, map[string]string{"word/document.xml": ""}), ErrDamaged},
		"something else": {file(t, map[string]string{"word/document.xml": "<a/>"}), ErrDamaged},
		"cut off":        {file(t, map[string]string{"word/document.xml": open1 + p("", "One")}), ErrDamaged},
		"wrong order":    {file(t, map[string]string{"word/document.xml": open1 + "<w:p></w:r></w:p>" + close1}), ErrDamaged},
		"broken styles":  {file(t, map[string]string{"word/document.xml": open1 + close1, "word/styles.xml": "<w:styles>"}), ErrDamaged},
		"own entities":   {file(t, map[string]string{"word/document.xml": `<!DOCTYPE a [<!ENTITY b "bbbb">]><w:document><w:body><w:p><w:r><w:t>&b;</w:t></w:r></w:p></w:body></w:document>`}), ErrDamaged},
		"too long":       {document(t, p("", strings.Repeat("word ", 100_000))), ErrTooMuch},
		"too many":       {document(t, strings.Repeat(p("", "One"), MaxBlocks+10)), ErrTooMuch},
		"ends too often": {document(t, "</w:body></w:document></w:p></w:tbl></w:tr>"), ErrDamaged},
	} {
		if got, err := Read(t.Context(), one.data); !errors.Is(err, one.want) {
			t.Errorf("%s: %d blocks, %v, want %v", name, len(got), err, one.want)
		}
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := Read(stopped, document(t, p("", "One"))); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v after the request was gone", err)
	}
}
