package actions

import (
	"context"
	"errors"
	"slices"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/model"
)

// About is what an email about a step can say: only what the person who gets it may know.
type About struct {
	Action model.ActionDetail
	Event  model.ActionEvent
	// Link says that the email needs a link of its own, because this person has no login.
	Link bool
}

// About returns what the email says, or nothing when it would not be true any more.
func (s *Service) About(ctx context.Context, p MailPayload) (*About, error) {
	tx, err := s.db.Read.BeginTx(ctx, nil) // so that the action and its history are of one moment
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Somebody who signs in reads what the action shows them there, everybody else what a link shows.
	reader := Who{Person: access.Person{CompanyID: p.CompanyID}, ActionID: p.ActionID, Email: p.Email}
	switch p.Part {
	case PartGiver, PartAsked:
		column := "given_by"
		if p.Part == PartAsked {
			column = "asked_id"
		}
		if reader, err = personOf(ctx, tx, column, p.CompanyID, p.ActionID); err == nil && reader.Email != p.Email {
			return nil, nil
		}
	case PartFixer:
		err = tx.QueryRowContext(ctx, `SELECT coalesce(max(u.id), '') FROM actions a JOIN users u ON u.id = a.fixer_user_id WHERE a.id = ? AND a.company_id = ? AND u.password_hash <> ''`,
			p.ActionID, p.CompanyID).Scan(&reader.ID)
	}
	if err != nil {
		return nil, err
	}
	a, err := s.find(ctx, tx, reader, p.ActionID)
	if errors.Is(err, audits.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	all, err := s.details(ctx, tx, reader, []action{a})
	if err != nil {
		return nil, err
	}
	events := all[0].Events
	at := slices.IndexFunc(events, func(e model.ActionEvent) bool { return e.ID == p.EventID })
	if at < 0 || p.Part == PartFixer && (p.Email != a.address || !a.reachable) || !stillTrue(events[at], events[at+1:], a.Status) {
		return nil, nil
	}
	if asks(events[at].What, events[at].Status) && !a.May.Approve {
		return nil, nil
	}
	return &About{Action: all[0], Event: events[at], Link: p.Part == PartFixer && !a.login}, nil
}

// stillTrue says whether an email about a step can still go out, after the later steps.
func stillTrue(e model.ActionEvent, later []model.ActionEvent, now model.ActionStatus) bool {
	none := func(steps ...model.ActionStep) bool {
		return !slices.ContainsFunc(later, func(e model.ActionEvent) bool { return slices.Contains(steps, e.What) })
	}
	toFix := now == open || now == inProgress
	switch e.What {
	case model.ActionStepFixed:
		if e.Status == waiting {
			return now == waiting && none(model.ActionStepFixed, model.ActionStepSendBack, model.ActionStepApprove, model.ActionStepFixer)
		}
	case model.ActionStepAskTime:
		return toFix && none(model.ActionStepAskTime, model.ActionStepAnswerTime, model.ActionStepChangeDate, model.ActionStepFixed, model.ActionStepFixer)
	case model.ActionStepNewLink:
		return now != closed && none(model.ActionStepNewLink, model.ActionStepFixer)
	case model.ActionStepGiven, model.ActionStepFixer:
		return toFix && none(model.ActionStepNewLink, model.ActionStepFixer)
	case model.ActionStepSendBack, model.ActionStepOpenAgain:
		return toFix && none(model.ActionStepFixed, model.ActionStepSendBack, model.ActionStepOpenAgain, model.ActionStepFixer)
	case model.ActionStepAnswerTime, model.ActionStepChangeDate:
		return toFix && none(model.ActionStepAnswerTime, model.ActionStepChangeDate, model.ActionStepFixed, model.ActionStepFixer)
	}
	return now == closed && none(model.ActionStepOpenAgain)
}
