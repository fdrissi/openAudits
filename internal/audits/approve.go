package audits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"audit/internal/access"
	"audit/internal/approvals"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

// ApprovalMailJob is the kind of job that sends one email about an approval, and RemindJob the one that has whoever is
// asked reminded. Their payloads are an ApprovalMailPayload and a RemindPayload.
const (
	ApprovalMailJob = "approval-mail"
	RemindJob       = "approval-remind"

	remindAfter = 2 * 24 * time.Hour
)

type ApprovalMailPayload struct {
	ID string `json:"id"`
}

type RemindPayload struct {
	CompanyID string `json:"companyId"`
	AuditID   string `json:"auditId"`
	Round     int    `json:"round"`
}

func remindKey(auditID string, round int) string {
	return RemindJob + ":" + auditID + ":" + strconv.Itoa(round)
}

// DecidedError is for a decision that comes after another one. Approval says who decided what and when.
type DecidedError struct{ Approval model.Approval }

func (e *DecidedError) Error() string { return "somebody decided about this audit already" }

// ErrChanged is for a phone that finishes an audit again and does not know what another phone did to it meanwhile.
var ErrChanged = errors.New("the audit was changed on another phone")

// matter is what it takes to know who has to approve an audit.
type matter struct {
	about access.Thing
	// auditor is who it is by now, and own everybody whose own work it is: who started it, and whoever was its auditor
	// when it was finished or after that.
	auditor string
	own     []string
	// owners says that all of them are the owner, and flagged that the audits of one of them need approval.
	owners, flagged bool
	ownerID         string
	// asked is who has to approve it the way it was finished last, or did.
	asked string
	// archived says that nobody has to do anything with it.
	archived bool
}

func matterOf(ctx context.Context, q db.Queryer, companyID, id string) (matter, error) {
	var m matter
	var own string
	err := q.QueryRowContext(ctx,
		`WITH own AS MATERIALIZED (
		   SELECT u.id, u.is_owner, u.needs_approval FROM users u WHERE u.id IN (
		     SELECT created_by FROM audits WHERE id = ?1 UNION SELECT auditor_id FROM audits WHERE id = ?1 UNION SELECT auditor_id FROM audit_approvals WHERE audit_id = ?1
		     UNION SELECT before_id FROM audit_changes WHERE audit_id = ?1 AND kind = 'auditor'))
		 SELECT a.site_id, coalesce(s.department_id, ''), v.checklist_id, a.auditor_id, (SELECT json_group_array(id) FROM own), NOT EXISTS (SELECT 1 FROM own WHERE is_owner = 0),
		   EXISTS (SELECT 1 FROM own WHERE is_owner = 0 AND needs_approval = 1 AND id IN (a.created_by, a.auditor_id)),
		   coalesce((SELECT id FROM users WHERE company_id = a.company_id AND is_owner = 1 ORDER BY created_at, id LIMIT 1), ''),
		   coalesce((SELECT asked_id FROM audit_approvals WHERE audit_id = a.id AND round = a.rounds), ''), a.archived_at IS NOT NULL
		 FROM audits a JOIN sites s ON s.id = a.site_id JOIN checklist_versions v ON v.id = a.checklist_version_id WHERE a.id = ?1 AND a.company_id = ?2`, id, companyID).
		Scan(&m.about.Site, &m.about.Department, &m.about.Checklist, &m.auditor, &own, &m.owners, &m.flagged, &m.ownerID, &m.asked, &m.archived)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal([]byte(own), &m.own)
}

// asks returns who of these people has to approve it. first are the ones that a rule names. The owner is the last one,
// also about their own work, so that nothing waits without end.
func (m matter) asks(people []approvals.Person, first ...string) *approvals.Person {
	if asked := approvals.Asked(people, model.MayApproveAudits, m.about, first, m.own); asked != nil {
		return asked
	}
	others := slices.DeleteFunc(slices.Clone(m.own), func(id string) bool { return id == m.ownerID })
	return approvals.Asked(people, model.MayApproveAudits, m.about, nil, others)
}

// decides says whether it is a person's own work, and whether they may decide about it. Only the owner may about their
// own, and only when they are asked, which is when nobody else may: AskAgain belongs to every change of that. Nobody may
// about one in the archive.
func (m matter) decides(who access.Person) (own, may bool) {
	own = slices.Contains(m.own, who.ID)
	return own, !m.archived && who.Can(model.MayApproveAudits, m.about) && (!own || who.ID == m.ownerID && who.ID == m.asked)
}

// asking is who has to approve an audit, by which rule.
type asking struct {
	ruleID, approverID, standInID string
	signature                     bool
	// asked is nil when nobody may.
	asked *approvals.Person
}

// approvalFor says who has to approve an audit that is being finished, or nil when nobody has to. One that was sent back
// goes by the rule of before when no rule fits it any more.
func approvalFor(ctx context.Context, tx *sql.Tx, companyID, id string, m matter, before audit) (*asking, error) {
	rules, err := approvals.Load(ctx, tx, companyID, model.ApprovalKindAudits)
	if err != nil {
		return nil, err
	}
	var a asking
	if rule, ok := approvals.Wins(rules, m.about); ok {
		a = asking{ruleID: rule.ID, approverID: rule.ApproverID, standInID: rule.StandInID, signature: rule.Signature}
	} else if m.flagged {
		a = asking{approverID: m.ownerID}
	} else if before.status == model.AuditStatusSentBack {
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(rule_id, ''), approver_id, coalesce(stand_in_id, ''), signature FROM audit_approvals WHERE audit_id = ? AND round = ?`, id, before.rounds).
			Scan(&a.ruleID, &a.approverID, &a.standInID, &a.signature); err != nil {
			return nil, err
		}
	} else {
		return nil, nil
	}
	people, err := approvals.People(ctx, tx, companyID, model.MayApproveAudits)
	if err != nil {
		return nil, err
	}
	a.asked = m.asks(people, a.approverID, a.standInID)
	return &a, nil
}

func (a asking) askedID() string {
	if a.asked == nil {
		return ""
	}
	return a.asked.ID
}

// ask writes down that an audit waits, and has whoever is asked told about it now and once more in two days.
func ask(ctx context.Context, tx *sql.Tx, companyID, id string, round int, auditorID string, a asking, now time.Time) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO audit_approvals (audit_id, round, rule_id, approver_id, stand_in_id, signature, asked_id, asked_at, auditor_id)
		 VALUES (?, ?, nullif(?, ''), ?, nullif(?, ''), ?, nullif(?, ''), ?, ?)`,
		id, round, a.ruleID, a.approverID, a.standInID, a.signature, a.askedID(), db.Time(now), auditorID); err != nil {
		return err
	}
	if err := tellAbout(ctx, tx, id, round, "asked", a.asked, now); err != nil {
		return err
	}
	return jobs.Add(ctx, tx, RemindJob, remindKey(id, round), RemindPayload{companyID, id, round}, now.Add(remindAfter))
}

// tellAbout has an email sent to a person, unless there is nobody.
func tellAbout(ctx context.Context, tx *sql.Tx, auditID string, round int, kind string, to *approvals.Person, now time.Time) error {
	if to == nil {
		return nil
	}
	id := uuid.Must(uuid.NewV7()).String()
	if _, err := tx.ExecContext(ctx, `INSERT INTO approval_mails (id, audit_id, round, kind, user_id, email, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7)`,
		id, auditID, round, kind, to.ID, to.Email, db.Time(now)); err != nil {
		return err
	}
	return jobs.Add(ctx, tx, ApprovalMailJob, ApprovalMailJob+":"+id, ApprovalMailPayload{id}, now)
}

// AskAgain works out anew who has to approve the audits that wait. Whoever has to now, and did not before, gets the
// email. It belongs to every change of what somebody may do, and of the department of a site.
func AskAgain(ctx context.Context, tx *sql.Tx, companyID string, now time.Time) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT p.audit_id, p.round, p.approver_id, coalesce(p.stand_in_id, ''), coalesce(p.asked_id, '')
		 FROM audits a JOIN audit_approvals p ON p.audit_id = a.id AND p.round = a.rounds WHERE a.company_id = ? AND a.status = 'waiting' AND a.archived_at IS NULL ORDER BY p.audit_id`, companyID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type waiting struct {
		id    string
		round int
		first [2]string
		asked string
	}
	var all []waiting
	for rows.Next() {
		var w waiting
		if err := rows.Scan(&w.id, &w.round, &w.first[0], &w.first[1], &w.asked); err != nil {
			return err
		}
		all = append(all, w)
	}
	if err := rows.Err(); err != nil || len(all) == 0 {
		return err
	}
	people, err := approvals.People(ctx, tx, companyID, model.MayApproveAudits)
	if err != nil {
		return err
	}
	for _, w := range all {
		m, err := matterOf(ctx, tx, companyID, w.id)
		if err != nil {
			return err
		}
		a := asking{asked: m.asks(people, w.first[:]...)}
		if a.askedID() == w.asked {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE audit_approvals SET asked_id = nullif(?, ''), asked_at = ? WHERE audit_id = ? AND round = ?`, a.askedID(), db.Time(now), w.id, w.round); err != nil {
			return err
		}
		if err := tellAbout(ctx, tx, w.id, w.round, "asked", a.asked, now); err != nil {
			return err
		}
	}
	return nil
}

// Remind has whoever is asked about an audit that still waits told once more.
func (s *Service) Remind(ctx context.Context, p RemindPayload) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := AskAgain(ctx, tx, p.CompanyID, s.now()); err != nil {
			return err
		}
		var to approvals.Person
		err := tx.QueryRowContext(ctx,
			`SELECT u.id, u.email FROM audits a JOIN audit_approvals p ON p.audit_id = a.id AND p.round = a.rounds JOIN users u ON u.id = p.asked_id
			 WHERE a.id = ? AND a.company_id = ? AND a.status = 'waiting' AND a.archived_at IS NULL AND p.round = ? AND p.asked_at < ?`, p.AuditID, p.CompanyID, p.Round, db.Time(s.now())).Scan(&to.ID, &to.Email)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return tellAbout(ctx, tx, p.AuditID, p.Round, "reminder", &to, s.now())
	})
}

// Decide approves an audit that waits or sends it back, and returns its report after that. The same person deciding the
// same again changes nothing.
func (s *Service) Decide(ctx context.Context, who access.Person, id string, round int, in model.Decide) (model.AuditReport, error) {
	in.Comment = strings.TrimSpace(in.Comment)
	var report model.AuditReport
	err := access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		now := s.now()
		m, err := matterOf(ctx, tx, who.CompanyID, id)
		if err != nil {
			return err
		}
		var at position
		var rounds int
		if err := tx.QueryRowContext(ctx, `SELECT status, rounds FROM audits WHERE id = ?`, id).Scan(&at.status, &rounds); err != nil {
			return err
		}
		if seen, err := Sees(ctx, tx, who, id); err != nil {
			return err
		} else if !seen {
			return ErrNotFound
		}
		if m.archived {
			return ErrArchived
		}
		at.own, at.decides = m.decides(who)
		step := stepSendBack
		if in.Decision == model.DecisionApproved {
			step = stepApprove
		}
		status, next, err := leads(step, at)
		if errors.Is(err, ErrDecided) || err == nil && round != rounds {
			before, by, err := approvalOf(ctx, tx, id, round)
			switch {
			case err != nil:
				return err
			case before == nil || before.Decision == "":
				return ErrNotFound
			case by != who.ID || before.Decision != in.Decision:
				return &DecidedError{*before}
			}
			report, err = ReportOf(ctx, tx, who.CompanyID, id)
			return err
		}
		if err != nil {
			return err
		}
		waits, _, err := approvalOf(ctx, tx, id, round)
		if err != nil {
			return err
		}
		if err := checkDecision(in, waits.Signs); err != nil {
			return err
		}
		var signed, kept any
		if next.keep {
			version, err := ReportOf(ctx, tx, who.CompanyID, id)
			if err != nil {
				return err
			}
			body, err := json.Marshal(version)
			if err != nil {
				return err
			}
			kept = string(body)
			for _, file := range version.Files {
				if _, err := tx.ExecContext(ctx, `UPDATE files SET kept = 1 WHERE id = ?`, file.ID); err != nil {
					return err
				}
			}
			// It has to be signed again. The summary stays, to go on with.
			if _, err := tx.ExecContext(ctx, `UPDATE audits SET signature = '[]', signed_name = '', signed_at = NULL, finished_at = NULL, snapshot = NULL WHERE id = ?`, id); err != nil {
				return err
			}
			// Its question was hidden, which another answer can change now.
			if _, err := tx.ExecContext(ctx, `UPDATE actions SET archived_at = NULL WHERE audit_id = ? AND given_at IS NULL`, id); err != nil {
				return err
			}
		} else if in.Signature != nil {
			in.Signature.SignedAt = db.Time(now)
			if in.Signature.Strokes == nil {
				in.Signature.Strokes = [][][]float64{}
			}
			// A drawn one is of the person who decides, whatever the page says.
			if len(in.Signature.Strokes) > 0 {
				if err := tx.QueryRowContext(ctx, `SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = ?`, who.ID).Scan(&in.Signature.Name); err != nil {
					return err
				}
			}
			body, err := json.Marshal(in.Signature)
			if err != nil {
				return err
			}
			signed = string(body)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE audits SET status = ?, updated_at = ? WHERE id = ?`, status, db.Time(now), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE audit_approvals SET decision = ?1, decided_by = ?2, decided_name = (SELECT trim(first_name || ' ' || last_name) FROM users WHERE id = ?2), decided_at = ?3, comment = ?4, signed = ?5, report = ?6
			 WHERE audit_id = ?7 AND round = ?8`, in.Decision, who.ID, db.Time(now), in.Comment, signed, kept, id, round); err != nil {
			return err
		}
		if _, err := jobs.Cancel(ctx, tx, remindKey(id, round)); err != nil {
			return err
		}
		if report, err = ReportOf(ctx, tx, who.CompanyID, id); err != nil {
			return err
		}
		if next.release {
			if err := s.release(ctx, tx, who.CompanyID, report, now); err != nil {
				return err
			}
		}
		if !next.tell {
			return nil
		}
		auditor := approvals.Person{Person: access.Person{ID: m.auditor}}
		if err := tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, m.auditor).Scan(&auditor.Email); err != nil {
			return err
		}
		return tellAbout(ctx, tx, id, round, string(in.Decision), &auditor, now)
	})
	return report, err
}

// release has the PDF made and tells everybody who holds something back until an audit is finished for good.
func (s *Service) release(ctx context.Context, tx *sql.Tx, companyID string, report model.AuditReport, now time.Time) error {
	if err := jobs.Add(ctx, tx, ReportJob, ReportKey(report.ID), ReportPayload{companyID, report.ID}, now); err != nil {
		return err
	}
	for _, told := range s.released {
		if err := told(ctx, tx, companyID, report); err != nil {
			return err
		}
	}
	return nil
}

func checkDecision(in model.Decide, signs bool) error {
	switch {
	case in.Decision != model.DecisionApproved && in.Decision != model.DecisionSentBack:
		return refuse("decision", "Choose whether to approve it or to send it back.")
	case in.Decision == model.DecisionSentBack && scoring.Blank(in.Comment):
		return refuse("comment", "Write a comment before you send it back.")
	case utf8.RuneCountInString(in.Comment) > validation.MaxText:
		return refuse("comment", "The comment is too long. Use up to 10,000 characters.")
	case in.Decision == model.DecisionSentBack:
		return nil
	case in.Signature == nil && signs:
		return refuse("signature", "This audit needs your signature before it is approved.")
	case in.Signature != nil && !readable(*in.Signature):
		return refuse("signature", "The signature cannot be read. Sign again.")
	}
	return nil
}

// readable says whether a signature is drawn, or has a typed name in its place.
func readable(s model.Signature) bool {
	if len(s.Strokes) > 0 {
		return validation.ValidStrokes(s.Strokes)
	}
	return !scoring.Blank(s.Name) && utf8.RuneCountInString(s.Name) <= 200
}

// approvalOf returns what was asked and decided the round-th time that an audit was finished, and by whom. It is nil
// when nobody had to approve it then.
func approvalOf(ctx context.Context, q db.Queryer, id string, round int) (*model.Approval, string, error) {
	a := model.Approval{Round: round}
	var by, signed string
	err := q.QueryRowContext(ctx,
		`SELECT iif(p.decision IS NULL, coalesce(trim(u.first_name || ' ' || u.last_name), ''), ''), p.signature, coalesce(p.decision, ''), coalesce(p.decided_by, ''), p.decided_name, coalesce(p.decided_at, ''), p.comment, coalesce(p.signed, '')
		 FROM audit_approvals p LEFT JOIN users u ON u.id = p.asked_id WHERE p.audit_id = ? AND p.round = ?`, id, round).
		Scan(&a.AskedName, &a.Signs, &a.Decision, &by, &a.ByName, &a.At, &a.Comment, &signed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if signed != "" {
		if err := json.Unmarshal([]byte(signed), &a.Signed); err != nil {
			return nil, "", err
		}
	}
	return &a, by, nil
}

// Decided returns what was asked and decided the round-th time that an audit was finished.
func (s *Service) Decided(ctx context.Context, id string, round int) (model.Approval, error) {
	a, _, err := approvalOf(ctx, s.db.Read, id, round)
	if err == nil && a == nil {
		err = ErrNotFound
	}
	if err != nil {
		return model.Approval{}, err
	}
	return *a, nil
}

// Approving is what the page to approve an audit shows.
func (s *Service) Approving(ctx context.Context, who access.Person, id string) (model.Approving, error) {
	var out model.Approving
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	seen, err := Sees(ctx, tx, who, id)
	if err != nil {
		return out, err
	}
	if !seen {
		return out, ErrNotFound
	}
	if out.Report, err = ReportOf(ctx, tx, who.CompanyID, id); err != nil {
		return out, err
	}
	m, err := matterOf(ctx, tx, who.CompanyID, id)
	if err != nil {
		return out, err
	}
	out.Own, out.May = m.decides(who)
	out.Versions = []model.Version{}
	if !out.May {
		return out, nil
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT p.round, p.decided_name, p.decided_at, p.comment, json_extract(p.report, '$.auditor.name'), json_extract(p.report, '$.finishedAt')
		 FROM audit_approvals p WHERE p.audit_id = ? AND p.report IS NOT NULL ORDER BY p.round DESC`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v model.Version
		if err := rows.Scan(&v.Round, &v.ByName, &v.At, &v.Comment, &v.AuditorName, &v.FinishedAt); err != nil {
			return out, err
		}
		out.Versions = append(out.Versions, v)
	}
	return out, rows.Err()
}

// OwnApprovals returns the audits of a person that wait for a decision or were sent back, the last one first.
func OwnApprovals(ctx context.Context, q db.Queryer, who access.Person) ([]model.OwnApproval, error) {
	out := []model.OwnApproval{}
	// The two indexes hold only these few, which one condition for both would not find.
	for _, status := range []string{`'sent_back'`, `'waiting'`} {
		rows, err := q.QueryContext(ctx,
			`SELECT a.id, a.status, a.rounds, c.name, s.name, a.status = 'waiting' AND coalesce(p.asked_id = ?, 0), coalesce(p.decided_name, ''), coalesce(p.comment, '')
			 FROM audits a
			 JOIN checklist_versions v ON v.id = a.checklist_version_id
			 JOIN checklists c ON c.id = v.checklist_id
			 JOIN sites s ON s.id = a.site_id
			 LEFT JOIN audit_approvals p ON p.audit_id = a.id AND p.round = a.rounds
			 WHERE a.company_id = ? AND a.status = `+status+` AND a.archived_at IS NULL AND `+own+` ORDER BY p.decided_at DESC, a.id DESC`, who.ID, who.CompanyID, who.ID, who.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var o model.OwnApproval
			if err := rows.Scan(&o.ID, &o.Status, &o.Round, &o.ChecklistName, &o.SiteName, &o.May, &o.ByName, &o.Comment); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, o)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SentBack returns the whole of an audit that was sent back, for its auditor to go on with on any phone.
func (s *Service) SentBack(ctx context.Context, who access.Person, id string) (model.AuditSentBack, error) {
	var out model.AuditSentBack
	tx, err := s.db.Read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	stored, err := find(ctx, tx, who, id)
	if err != nil {
		return out, err
	}
	if stored.status != model.AuditStatusSentBack {
		return out, ErrNotFound
	}
	now, err := details(ctx, tx, id)
	if err != nil {
		return out, err
	}
	out.ChecklistVersionID, out.Rev, out.OccurrenceID = now.ChecklistVersionID, now.Rev, now.OccurrenceID
	out.AuditReport, err = reportOf(ctx, tx, who.CompanyID, id, true)
	return out, err
}

// Version returns the report of an audit as it was when it was sent back, for somebody who may decide about it.
func (s *Service) Version(ctx context.Context, who access.Person, id string, round int) (model.AuditReport, error) {
	var out model.AuditReport
	m, err := matterOf(ctx, s.db.Read, who.CompanyID, id)
	if err != nil {
		return out, err
	}
	if _, may := m.decides(who); !may {
		return out, ErrNotFound
	}
	var body string
	err = s.db.Read.QueryRowContext(ctx, `SELECT report FROM audit_approvals WHERE audit_id = ? AND round = ? AND report IS NOT NULL`, id, round).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		return out, err
	}
	out.Approval, _, err = approvalOf(ctx, s.db.Read, id, round)
	return out, err
}
