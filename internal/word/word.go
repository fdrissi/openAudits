// Package word reads the headings, lists, tables and paragraphs of a Word file, and nothing of how they look.
package word

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	// MaxBlocks is the most headings, paragraphs and table rows of a file.
	MaxBlocks = 5_000
	// maxText is far more than any question has, in bytes.
	maxText = 100_000
	// maxParents is how many styles can be made from each other.
	maxParents = 20
)

var (
	ErrDamaged = errors.New("the file is damaged")
	ErrTooMuch = errors.New("the file has too much in it")
)

type Kind int

const (
	Paragraph Kind = iota
	Heading
	Item
	Row
)

// Block is a part of the text with something in it.
type Block struct {
	Kind Kind
	// Level is that of a heading, from 1.
	Level int
	Text  string
	// Cells are those of a table row, in place of Text. Titles is a row that the file marks as a heading, and First
	// the first one of its table.
	Cells         []string
	Titles, First bool
}

// Read returns the blocks of a file that packed.Check has let through.
func Read(ctx context.Context, data []byte) ([]Block, error) {
	files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrDamaged
	}
	main := related(files, "", "/officeDocument", "word/document.xml")
	r := &reader{ctx: ctx, styles: map[string]style{}}
	if part := open(files, related(files, main, "/styles", "word/styles.xml")); part != nil {
		defer part.Close()
		if err := r.readStyles(part); err != nil {
			return nil, err
		}
	}
	part := open(files, main)
	if part == nil {
		return nil, ErrDamaged
	}
	defer part.Close()
	if err := r.readText(part); err != nil {
		return nil, err
	}
	if !r.body {
		return nil, ErrDamaged
	}
	return r.blocks, nil
}

func open(files *zip.Reader, name string) io.ReadCloser {
	for _, file := range files.File {
		if strings.EqualFold(strings.TrimPrefix(file.Name, "/"), name) {
			if part, err := file.Open(); err == nil {
				return part
			}
			return nil
		}
	}
	return nil
}

// related returns the part that another one names for this use, or the usual one.
func related(files *zip.Reader, of, use, usual string) string {
	folder, file := path.Split(of)
	part := open(files, folder+"_rels/"+file+".rels")
	if part == nil {
		return usual
	}
	defer part.Close()
	name := usual
	// A list that cannot be read is as good as none.
	_ = walk(part, func(at xml.StartElement) error {
		if at.Name.Local == "Relationship" && strings.HasSuffix(value(at, "Type"), use) && value(at, "TargetMode") != "External" {
			target := value(at, "Target")
			if name = strings.TrimPrefix(target, "/"); name == target {
				name = path.Join(folder, target)
			}
			return io.EOF
		}
		return nil
	}, nil, nil)
	return name
}

// walk goes through a part from top to bottom.
func walk(part io.Reader, start func(xml.StartElement) error, end func(name string), text func(string) error) error {
	decoder := xml.NewDecoder(part)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrDamaged
		}
		switch at := token.(type) {
		case xml.StartElement:
			err = start(at)
		case xml.EndElement:
			if end != nil {
				end(at.Name.Local)
			}
		case xml.CharData:
			if text != nil {
				err = text(string(at))
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// value returns an attribute without regard to the namespace, which two editions of the format write differently.
func value(at xml.StartElement, name string) string {
	for _, attr := range at.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

func on(at xml.StartElement) bool {
	switch value(at, "val") {
	case "0", "false", "off":
		return false
	}
	return true
}

type look struct {
	style string
	// outline is 1 to 9 for a heading, 10 for text, and 0 when nothing is said.
	outline int
	// number is the list that a paragraph is in, 0 for none, and empty when nothing is said.
	number string
}

type style struct {
	look
	name string
}

var headingName = regexp.MustCompile(`^(?i)heading ([1-9])$`)

func (l *look) read(at xml.StartElement) {
	switch at.Name.Local {
	case "outlineLvl":
		if level, err := strconv.Atoi(value(at, "val")); err == nil && level >= 0 && level <= 9 {
			l.outline = level + 1
		}
	case "numId":
		l.number = value(at, "val")
	}
}

type reader struct {
	ctx    context.Context
	styles map[string]style
	blocks []Block
	body   bool

	// paragraphs are the open ones: a text box has some of its own inside another.
	paragraphs []*paragraph
	tables     int
	row        *Block
	cell       []string
	first      bool
	skipped    int
	inText     bool
}

type paragraph struct {
	look
	text strings.Builder
}

func (r *reader) readStyles(part io.Reader) error {
	var id string
	var now style
	return walk(part, func(at xml.StartElement) error {
		switch at.Name.Local {
		case "style":
			id, now = value(at, "styleId"), style{}
		case "name":
			now.name = value(at, "val")
		case "basedOn":
			now.style = value(at, "val")
		default:
			now.read(at)
		}
		return nil
	}, func(name string) {
		if name == "style" && id != "" {
			r.styles[id] = now
			id = ""
		}
	}, nil)
}

// whole adds to a paragraph what its style says.
func (r *reader) whole(l look) look {
	next := l.style
	for range maxParents {
		from, ok := r.styles[next]
		if !ok {
			break
		}
		if found := headingName.FindStringSubmatch(from.name); found != nil && l.outline == 0 {
			l.outline, _ = strconv.Atoi(found[1])
		}
		if l.outline == 0 {
			l.outline = from.outline
		}
		if l.number == "" {
			l.number = from.number
		}
		next = from.style
	}
	return l
}

// left are the parts whose text is not in the document as it reads now: deleted text, earlier settings, the codes of
// fields, and the second edition of a drawing for old programs.
func left(name string) bool {
	switch name {
	case "del", "moveFrom", "instrText", "delText", "Fallback":
		return true
	}
	return strings.HasSuffix(name, "PrChange")
}

func (r *reader) readText(part io.Reader) error {
	return walk(part, r.start, r.end, func(text string) error {
		if r.inText && r.skipped == 0 {
			return r.write(text)
		}
		return nil
	})
}

func (r *reader) write(text string) error {
	if len(r.paragraphs) == 0 {
		return nil
	}
	now := &r.paragraphs[len(r.paragraphs)-1].text
	if now.Len()+len(text) > maxText {
		return ErrTooMuch
	}
	now.WriteString(text)
	return nil
}

func (r *reader) start(at xml.StartElement) error {
	name := at.Name.Local
	if r.skipped > 0 || left(name) {
		r.skipped++
		return nil
	}
	switch name {
	case "body":
		r.body = true
	case "p":
		if len(r.blocks) > MaxBlocks {
			return ErrTooMuch
		}
		if err := r.ctx.Err(); err != nil {
			return err
		}
		r.paragraphs = append(r.paragraphs, &paragraph{})
	case "t":
		r.inText = true
	case "tab", "br", "cr":
		// tab is also the name of a tab stop, which comes before any text.
		return r.write(" ")
	case "noBreakHyphen":
		return r.write("-")
	case "pStyle":
		if n := len(r.paragraphs); n > 0 {
			r.paragraphs[n-1].style = value(at, "val")
		}
	case "outlineLvl", "numId":
		if n := len(r.paragraphs); n > 0 {
			r.paragraphs[n-1].read(at)
		}
	case "tbl":
		if r.tables++; r.tables == 1 {
			r.first = true
		}
	case "tr":
		if r.tables == 1 {
			r.row = &Block{Kind: Row, First: r.first}
			r.first = false
		}
	case "tblHeader":
		if r.tables == 1 && r.row != nil {
			r.row.Titles = on(at)
		}
	case "tc":
		if r.tables == 1 {
			r.cell = nil
		}
	}
	return nil
}

func (r *reader) end(name string) {
	if r.skipped > 0 {
		r.skipped--
		return
	}
	switch name {
	case "t":
		r.inText = false
	case "p":
		if n := len(r.paragraphs); n > 0 {
			r.close(r.paragraphs[n-1])
			r.paragraphs = r.paragraphs[:n-1]
		}
	case "tc":
		if r.tables == 1 && r.row != nil {
			r.row.Cells = append(r.row.Cells, strings.Join(r.cell, " "))
		}
	case "tr":
		if r.tables == 1 && r.row != nil {
			if strings.Join(r.row.Cells, "") != "" {
				r.blocks = append(r.blocks, *r.row)
			}
			r.row = nil
		}
	case "tbl":
		r.tables--
	}
}

func (r *reader) close(p *paragraph) {
	text := strings.Join(strings.FieldsFunc(p.text.String(), unicode.IsSpace), " ")
	if text == "" {
		return
	}
	if r.tables > 0 {
		r.cell = append(r.cell, text)
		return
	}
	block, l := Block{Text: text}, r.whole(p.look)
	switch {
	case l.outline >= 1 && l.outline <= 9:
		block.Kind, block.Level = Heading, l.outline
	case l.number != "" && l.number != "0":
		block.Kind = Item
	}
	r.blocks = append(r.blocks, block)
}
