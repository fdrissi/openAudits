package audits

import (
	"errors"

	"audit/internal/access"
	"audit/internal/model"
)

var (
	// ErrDecided is for a decision about an audit that does not wait for one any more.
	ErrDecided = errors.New("the audit does not wait for a decision")
	// ErrOwnAudit is for somebody who decides about an audit that they started or are the auditor of, while somebody else
	// can.
	ErrOwnAudit = errors.New("somebody else decides about this audit")
)

// step is one that a person takes with a whole audit.
type step string

const (
	stepFinish   step = "finish"
	stepApprove  step = "approve"
	stepSendBack step = "send_back"
)

// position is where an audit is, and what whoever takes the step has to do with it.
type position struct {
	status model.AuditStatus
	// asks says that a rule, or its auditor, asks for approval. An audit that was sent back needs it in any case.
	asks bool
	// alone says that the audit is the owner's and nobody else can decide about it.
	alone bool
	// first says that it was never finished before.
	first bool
	// own says that the person started it or is its auditor, and decides that they may decide about it.
	own, decides bool
}

// follows is what comes after a step, besides the new status.
type follows struct {
	// same says that this was done already, so that nothing changes.
	same bool
	// counts gives the actions, tells about what failed and closes the planned one. It happens once for an audit.
	counts bool
	// ask is for whoever has to decide.
	ask bool
	// release lets the reports go that waited.
	release bool
	// keep stores the version as it was finished, for later.
	keep bool
	// tell is for the auditor.
	tell bool
}

// leads says what a step makes of an audit, or why it cannot be taken.
func leads(s step, at position) (model.AuditStatus, follows, error) {
	if s == stepFinish {
		switch {
		case !at.own:
			return at.status, follows{}, ErrNotFound
		case at.status == model.AuditStatusWaiting || at.status == model.AuditStatusFinished:
			return at.status, follows{same: true}, nil
		case (at.asks || at.status == model.AuditStatusSentBack) && !at.alone:
			return model.AuditStatusWaiting, follows{counts: at.first, ask: true}, nil
		}
		// What waited from an earlier time goes out now as well.
		return model.AuditStatusFinished, follows{counts: at.first, release: !at.first}, nil
	}
	switch {
	case !at.decides && at.own:
		return at.status, follows{}, ErrOwnAudit
	case !at.decides:
		return at.status, follows{}, access.ErrNotAllowed
	case at.status != model.AuditStatusWaiting:
		return at.status, follows{}, ErrDecided
	case s == stepApprove:
		return model.AuditStatusFinished, follows{release: true, tell: true}, nil
	}
	return model.AuditStatusSentBack, follows{keep: true, tell: true}, nil
}
