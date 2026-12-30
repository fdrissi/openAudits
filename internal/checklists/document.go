package checklists

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"audit/internal/model"
	"audit/internal/packed"
	"audit/internal/sheets"
	"audit/internal/word"
)

const (
	notAList      = "This is not an Excel, CSV or Word file. Choose a file that ends in .xlsx, .csv or .docx."
	damagedWord   = "This Word file is damaged. Open it in Word, save it again and choose the new file."
	damagedPacked = "This file is damaged. Open it in the program it was made with, save it again and choose the new file."
	tooMuch       = "This file holds too much. Keep only the part with the questions, and save it again."
)

// answerRows is room for every answer of the largest checklist.
const answerRows = maxQuestions * maxAnswers

// open finds out what a file is by its content, since its name says nothing, and reads it.
func (r *reading) open(ctx context.Context, data []byte) error {
	begins := func(with string) bool { return bytes.HasPrefix(data, []byte(with)) }
	switch {
	case len(data) == 0:
		return refuse("file", "This file is empty. Choose another one.")
	case len(data) > sheets.MaxSize:
		return refuse("file", "This file is too large. It can be up to 5 MB.")
	case begins("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"):
		return refuse("file", "This is an old Word or Excel file, or one with a password. Save it as .docx or .xlsx without a password and choose that.")
	case begins("%PDF-"):
		return refuse("file", "A PDF cannot be read. Choose the Word or Excel file it was made from, or copy the questions into an Excel file.")
	case begins(`{\rtf`):
		return refuse("file", "This is a rich text file. Open it in Word, save it as a Word document (.docx) and choose that.")
	case packed.Is(data):
		kind, err := packed.Check(ctx, data)
		switch {
		case errors.Is(err, packed.ErrMacros):
			return refuse("file", "This file has macros in it. Save it as a Word document (.docx) or an Excel workbook (.xlsx) and choose that.")
		case errors.Is(err, packed.ErrTooMuch):
			return refuse("file", tooMuch)
		case errors.Is(err, packed.ErrDamaged):
			return refuse("file", damagedPacked)
		case err != nil:
			return err
		case kind == packed.Word:
			return r.openDocument(ctx, data)
		case kind == packed.Other:
			return refuse("file", notAList)
		}
	}
	tables, err := sheets.ReadNamed(ctx, data, sheets.Wanted{Name: questionSheet, Rows: sheets.MaxRows}, sheets.Wanted{Name: answerSheet, Rows: answerRows})
	if errors.Is(err, sheets.ErrOther) {
		return refuse("file", notAList)
	}
	if reason, ok := sheets.ReasonOf(err); ok {
		return refuse("file", reason)
	}
	if err != nil {
		return err
	}
	return r.readTables(tables[0], tables[1])
}

func (r *reading) openDocument(ctx context.Context, data []byte) error {
	blocks, err := word.Read(ctx, data)
	switch {
	case errors.Is(err, word.ErrDamaged):
		return refuse("file", damagedWord)
	case errors.Is(err, word.ErrTooMuch):
		return refuse("file", tooMuch)
	case err != nil:
		return err
	}
	r.readBlocks(blocks)
	if len(r.items) == 0 {
		return refuse("file", "There is no question in this file.")
	}
	return nil
}

// titles are words above the questions of a table, besides those of the template.
var titles = []string{"check", "checks", "checklist", "description", "requirement", "requirements"}

func isTitle(cell string) bool {
	return slices.Contains(titles, letters(cell)) ||
		slices.ContainsFunc(columns, func(c column) bool {
			return letters(cell) == letters(c.heading) || slices.Contains(c.also, letters(cell))
		})
}

// readBlocks makes a checklist of a Word file. The numbers in the preview count the lines that have something in them.
func (r *reading) readBlocks(blocks []word.Block) {
	r.counted = model.FileUnitLine
	// The largest headings in use are the sections, whatever level they have.
	largest, lists := 10, false
	for _, b := range blocks {
		if b.Kind == word.Heading {
			largest = min(largest, b.Level)
		}
		lists = lists || b.Kind == word.Item || b.Kind == word.Row
	}
	left := func(number int, text, reason string) {
		r.note(number, model.FileRowLeftOut, text, model.ImportProblem{Reason: reason})
	}
	ask := func(number int, text string) *item {
		q := NewQuestion(usualChoice)
		// Many lists have a box to tick before each line.
		q.Text = strings.TrimLeft(text, "☐☑☒□❑❒ ")
		r.plain(&q)
		one := r.ask(number, q)
		r.show(one, true)
		return one
	}
	for i, b := range blocks {
		number := i + 1
		switch b.Kind {
		case word.Heading:
			// A heading with nothing to ask below it would be an empty section on the phone.
			if !asksBelow(blocks[i+1:], b.Level, lists) {
				left(number, b.Text, "There is no question under this heading.")
			} else if b.Level == largest {
				r.section(b.Text)
				r.note(number, model.FileRowSection, b.Text)
			} else {
				r.group(b.Text)
				r.note(number, model.FileRowGroup, b.Text)
			}
		case word.Row:
			at := slices.IndexFunc(b.Cells, hasWords)
			whole := filled(b.Cells)
			switch {
			case at < 0:
				left(number, whole, "There are no words in this row.")
			case b.Titles || b.First && isTitle(b.Cells[at]):
				left(number, whole, "This row has the headings of a table.")
			default:
				one := ask(number, b.Cells[at])
				others := slices.Clone(b.Cells)
				others[at] = ""
				if others := filled(slices.DeleteFunc(others, func(cell string) bool { return !hasWords(cell) })); others != "" {
					row := &r.rows[one.row]
					row.Problems = append(row.Problems, model.ImportProblem{Reason: "Left out of this row: " + shortened(others)})
				}
			}
		default:
			if b.Kind == word.Item || !lists {
				ask(number, b.Text)
			} else {
				left(number, b.Text, "This text is not in a list or a table.")
			}
		}
	}
}

// hasWords leaves out numbers and boxes to tick.
func hasWords(cell string) bool { return strings.ContainsFunc(cell, unicode.IsLetter) }

// asksBelow says whether there is a question before the next heading of the same level or a larger one.
func asksBelow(blocks []word.Block, level int, lists bool) bool {
	for _, b := range blocks {
		switch b.Kind {
		case word.Heading:
			if b.Level <= level {
				return false
			}
		case word.Paragraph:
			if !lists {
				return true
			}
		default:
			return true
		}
	}
	return false
}
