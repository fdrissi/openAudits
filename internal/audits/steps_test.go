package audits

import (
	"errors"
	"testing"

	"audit/internal/access"
	"audit/internal/model"
)

func TestLeads(t *testing.T) {
	const (
		inProgress = model.AuditStatusInProgress
		waiting    = model.AuditStatusWaiting
		sentBack   = model.AuditStatusSentBack
		finished   = model.AuditStatusFinished
	)
	mine, decider := position{own: true}, position{decides: true}
	at := func(p position, status model.AuditStatus, change ...func(*position)) position {
		p.status, p.first = status, status == inProgress
		for _, one := range change {
			one(&p)
		}
		return p
	}
	asks, alone := func(p *position) { p.asks = true }, func(p *position) { p.alone = true }
	both := func(p *position) { p.own, p.decides = true, true }
	for _, c := range []struct {
		name  string
		step  step
		at    position
		to    model.AuditStatus
		after follows
		err   error
	}{
		{"finished without a rule", stepFinish, at(mine, inProgress), finished, follows{counts: true}, nil},
		{"finished under a rule", stepFinish, at(mine, inProgress, asks), waiting, follows{counts: true, ask: true}, nil},
		{"finished by the owner, who is alone", stepFinish, at(mine, inProgress, asks, alone), finished, follows{counts: true}, nil},
		{"finished by somebody else", stepFinish, at(decider, inProgress), inProgress, follows{}, ErrNotFound},
		{"finished again after it was sent back", stepFinish, at(mine, sentBack, asks), waiting, follows{ask: true}, nil},
		{"finished again when no rule asks any more", stepFinish, at(mine, sentBack), waiting, follows{ask: true}, nil},
		{"finished again by the owner, who is alone now", stepFinish, at(mine, sentBack, asks, alone), finished, follows{release: true}, nil},
		{"finished twice while it waits", stepFinish, at(mine, waiting, asks), waiting, follows{same: true}, nil},
		{"finished twice while it waits and the rule is gone", stepFinish, at(mine, waiting), waiting, follows{same: true}, nil},
		{"finished twice", stepFinish, at(mine, finished, asks), finished, follows{same: true}, nil},

		{"approved", stepApprove, at(decider, waiting), finished, follows{release: true, tell: true}, nil},
		{"approved, whatever the rules say by now", stepApprove, at(decider, waiting, asks, alone), finished, follows{release: true, tell: true}, nil},
		{"approved before it is finished", stepApprove, at(decider, inProgress), inProgress, follows{}, ErrDecided},
		{"approved after it was sent back", stepApprove, at(decider, sentBack), sentBack, follows{}, ErrDecided},
		{"approved after it was approved", stepApprove, at(decider, finished), finished, follows{}, ErrDecided},
		{"approved by the owner, who is its auditor and the last one asked", stepApprove, at(decider, waiting, both), finished, follows{release: true, tell: true}, nil},
		{"approved by its auditor", stepApprove, at(mine, waiting), waiting, follows{}, ErrOwnAudit},
		{"approved by somebody who may not", stepApprove, at(position{}, waiting), waiting, follows{}, access.ErrNotAllowed},

		{"sent back", stepSendBack, at(decider, waiting), sentBack, follows{keep: true, tell: true}, nil},
		{"sent back before it is finished", stepSendBack, at(decider, inProgress), inProgress, follows{}, ErrDecided},
		{"sent back twice", stepSendBack, at(decider, sentBack), sentBack, follows{}, ErrDecided},
		{"sent back after it was approved", stepSendBack, at(decider, finished), finished, follows{}, ErrDecided},
		{"sent back by the owner, who is its auditor and the last one asked", stepSendBack, at(decider, waiting, both), sentBack, follows{keep: true, tell: true}, nil},
		{"sent back by its auditor", stepSendBack, at(mine, waiting), waiting, follows{}, ErrOwnAudit},
		{"sent back by somebody who may not", stepSendBack, at(position{}, waiting), waiting, follows{}, access.ErrNotAllowed},
	} {
		to, after, err := leads(c.step, c.at)
		if to != c.to || after != c.after || !errors.Is(err, c.err) || (err == nil) != (c.err == nil) {
			t.Errorf("%s: %q %+v %v, want %q %+v %v", c.name, to, after, err, c.to, c.after, c.err)
		}
	}
}
