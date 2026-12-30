package checklists

import (
	"context"
	"path"
	"strings"

	"audit/internal/access"
	"audit/internal/model"
)

// usualChoice is the answer type for questions without one, until the person picks another.
const usualChoice = "pass"

// LookAt says what a file would become. It keeps nothing.
func (s *Service) LookAt(ctx context.Context, who access.Person, fileName, answers string, data []byte) (model.FilePreview, error) {
	read, err := s.readFile(ctx, who, answers, data)
	if err != nil {
		return model.FilePreview{}, err
	}
	out := read.preview()
	name := oneLine(strings.TrimSuffix(fileName, path.Ext(fileName)))
	if name == "" {
		name = "New checklist"
	}
	out.NewName, err = freeName(ctx, s.db.Read, who.CompanyID, name)
	return out, err
}

// fromFile reads the file again, since nothing that a page says about it can be relied on.
func (s *Service) fromFile(ctx context.Context, who access.Person, in model.ChecklistFile) (*model.Content, error) {
	read, err := s.readFile(ctx, who, in.Answers, in.Content)
	if err != nil {
		return nil, err
	}
	return &read.content, check(read.content)
}

func (s *Service) readFile(ctx context.Context, who access.Person, answers string, data []byte) (*reading, error) {
	if answers == "" {
		answers = usualChoice
	}
	if !validAnswers(answers) {
		return nil, refuse("answers", "Pick an answer type from the list.")
	}
	select {
	case s.reading <- struct{}{}:
		defer func() { <-s.reading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	named, err := readPeople(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return nil, err
	}
	read := &reading{who: named, answers: answers}
	if err := read.open(ctx, data); err != nil {
		return nil, err
	}
	return read, read.finish()
}
