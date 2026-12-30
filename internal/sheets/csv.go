package sheets

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

func readCSV(data []byte, most limits) (Table, error) {
	text, err := decoded(data)
	if err != nil {
		return Table{}, ErrOther
	}
	table := Table{Kind: CSV}
	first := 1
	// Excel can say in the first line what separates the cells.
	if rest, ok := strings.CutPrefix(text, "sep="); ok && len(rest) > 1 && strings.ContainsRune(",;\t", rune(rest[0])) && (rest[1] == '\r' || rest[1] == '\n') {
		table.Comma = rune(rest[0])
		text = strings.TrimPrefix(strings.TrimPrefix(rest[1:], "\r"), "\n")
		first = 2
	} else {
		table.Comma = separator(text)
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma, reader.FieldsPerRecord = table.Comma, -1
	// A cell with line ends in it makes the number of its line larger than that of its row.
	extra := 0
	for {
		cells, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		var broken *csv.ParseError
		if errors.As(err, &broken) {
			return Table{}, &Problem{fmt.Sprintf("Row %d of this file has a quotation mark in the wrong place, so it cannot be read.", broken.StartLine-extra+first-1)}
		}
		if err != nil {
			return Table{}, err
		}
		line, _ := reader.FieldPos(0)
		number := line - extra + first - 1
		for _, cell := range cells {
			extra += strings.Count(cell, "\n")
		}
		if err := table.add(number, cells, cells, most); err != nil {
			return Table{}, err
		}
	}
	if len(table.Rows) == 0 {
		return Table{}, errEmpty
	}
	return table, nil
}

// decoded returns the text of a file in UTF-8, with \n or \r\n at the end of its lines.
func decoded(data []byte) (string, error) {
	var err error
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xfe")), bytes.HasPrefix(data, []byte("\xfe\xff")):
		data, err = unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data)
	case utf8.Valid(data):
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	default:
		// Neither says what it is. Only an old program on a Mac ends its lines with \r alone.
		var old encoding.Encoding = charmap.Windows1252
		if macLines(data) {
			old = charmap.Macintosh
		}
		data, err = old.NewDecoder().Bytes(data)
	}
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", ErrOther
	}
	if macLines(data) {
		data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	}
	return string(data), nil
}

func macLines(data []byte) bool {
	return bytes.IndexByte(data, '\r') >= 0 && bytes.IndexByte(data, '\n') < 0
}

// separator is the one that the headings have most of.
func separator(text string) rune {
	counts, quoted := map[rune]int{}, false
	for _, c := range strings.TrimLeft(text, "\r\n") {
		if c == '"' {
			quoted = !quoted
		} else if c == '\n' && !quoted {
			break
		} else if !quoted {
			counts[c]++
		}
	}
	best := ','
	for _, c := range ";\t" {
		if counts[c] > counts[best] {
			best = c
		}
	}
	return best
}
