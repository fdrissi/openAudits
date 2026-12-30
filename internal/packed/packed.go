// Package packed looks into an Excel or Word file before anything is read from it. Both are packed folders, and one
// that somebody chose can be anything.
package packed

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Most is how large a file can be once it is unpacked.
const Most = 50_000_000

// maxDepth is how deep the parts of a file can be in each other. Excel and Word stay far below it.
const maxDepth = 500

// Kind says which program a file is for.
type Kind int

const (
	Other Kind = iota
	Excel
	Word
)

var (
	ErrDamaged = errors.New("the file is damaged")
	ErrTooMuch = errors.New("the file is too large once it is unpacked")
	ErrMacros  = errors.New("the file has macros in it")
)

// Is says whether these bytes begin like a packed file.
func Is(data []byte) bool { return bytes.HasPrefix(data, []byte("PK\x03\x04")) }

// Check unpacks everything once without keeping it, because the sizes that a file says it has can be wrong.
func Check(ctx context.Context, data []byte) (Kind, error) {
	packed, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Other, ErrDamaged
	}
	left, kind := int64(Most), Other
	for _, part := range packed.File {
		if err := ctx.Err(); err != nil {
			return Other, err
		}
		name := strings.ToLower(strings.TrimPrefix(part.Name, "/"))
		if strings.HasSuffix(name, "vbaproject.bin") {
			return Other, ErrMacros
		}
		switch {
		case strings.HasPrefix(name, "xl/"):
			kind = Excel
		case strings.HasPrefix(name, "word/") && kind == Other:
			kind = Word
		}
		content, err := part.Open()
		if err != nil {
			return Other, ErrDamaged
		}
		read := &counted{from: io.LimitReader(content, left+1)}
		if name == "[content_types].xml" {
			read.kept = &bytes.Buffer{}
		}
		deep := checkDepth(read)
		_, err = io.Copy(io.Discard, read)
		content.Close()
		if left -= read.size; left < 0 {
			return Other, ErrTooMuch
		}
		if deep != nil {
			return Other, deep
		}
		if err != nil {
			return Other, ErrDamaged
		}
		if read.kept != nil && bytes.Contains(read.kept.Bytes(), []byte("macroEnabled")) {
			return Other, ErrMacros
		}
	}
	return kind, nil
}

// counted says how much was read, and keeps it when there is somewhere to keep it.
type counted struct {
	from io.Reader
	size int64
	kept *bytes.Buffer
}

func (c *counted) Read(into []byte) (int, error) {
	n, err := c.from.Read(into)
	c.size += int64(n)
	if c.kept != nil {
		c.kept.Write(into[:n])
	}
	return n, err
}

// checkDepth refuses a part with things in each other without end. Reading it would take far more memory than its size.
// A part that is not XML is left alone: what reads the parts later stops at the same place.
func checkDepth(part io.Reader) error {
	decoder, depth, strange := xml.NewDecoder(part), 0, false
	decoder.CharsetReader = func(name string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(name) {
		case "us-ascii", "iso-8859-1", "windows-1252":
			return in, nil
		}
		strange = true
		return nil, ErrDamaged
	}
	for {
		token, err := decoder.RawToken()
		if strange {
			return ErrDamaged
		}
		if err != nil {
			return nil
		}
		switch token.(type) {
		case xml.StartElement:
			if depth++; depth > maxDepth {
				return ErrTooMuch
			}
		case xml.EndElement:
			depth--
		}
	}
}
