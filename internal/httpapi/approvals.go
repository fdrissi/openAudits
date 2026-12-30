package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/companies"
	"audit/internal/model"
)

func roundOf(r *http.Request) (int, error) {
	round, err := strconv.Atoi(r.PathValue("round"))
	if err != nil || round < 1 {
		return 0, errNotFound
	}
	return round, nil
}

func (s *server) getApproving(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.approving(r.Context(), user.Who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) approving(ctx context.Context, who access.Person, id string) (model.Approving, error) {
	out, err := s.audits.Approving(ctx, who, id)
	if err == nil {
		out.Recipients, err = s.mail.Held(ctx, who.CompanyID, id)
	}
	return out, err
}

func (s *server) decide(w http.ResponseWriter, r *http.Request, user auth.User) error {
	round, err := roundOf(r)
	if err != nil {
		return err
	}
	out, err := s.decided(w, r, user.Who, round)
	return answer(w, out, err)
}

// decided takes a decision and returns what it is now.
func (s *server) decided(w http.ResponseWriter, r *http.Request, who access.Person, round int) (model.Approval, error) {
	var in model.Decide
	if err := readJSON(w, r, &in); err != nil {
		return model.Approval{}, err
	}
	id := r.PathValue("id")
	if _, err := s.audits.Decide(r.Context(), who, id, round, in); err != nil {
		return model.Approval{}, err
	}
	s.queue.Wake()
	return s.audits.Decided(r.Context(), id, round)
}

func (s *server) getSentBack(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.audits.SentBack(r.Context(), user.Who, r.PathValue("id"))
	if err == nil {
		out.Plan, err = s.schedule.Of(r.Context(), user.Who.CompanyID, out.ID)
	}
	return answer(w, out, err)
}

func (s *server) getVersion(w http.ResponseWriter, r *http.Request, user auth.User) error {
	round, err := roundOf(r)
	if err != nil {
		return err
	}
	out, err := s.audits.Version(r.Context(), user.Who, r.PathValue("id"), round)
	return answer(w, out, err)
}

func (s *server) openVersionFile(w http.ResponseWriter, r *http.Request, user auth.User) error {
	round, err := roundOf(r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if _, err := s.audits.Version(r.Context(), user.Who, id, round); err != nil {
		return auditError(err)
	}
	content, err := s.files.OpenKept(r.Context(), user.Who.CompanyID, id, r.PathValue("fileId"), r.PathValue("copy"))
	return send(w, r, content, err)
}

// approveCookie holds the session of a link to approve an audit, only for the addresses of that audit.
const approveCookie = "approve"

var errNoApproveLink = refuse(http.StatusNotFound, "no_link", "This link does not work any more. Sign in to see which audits wait for you.")

func (s *server) openApprove(w http.ResponseWriter, r *http.Request) error {
	var in model.FixLink
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	address, err := addressOf(r)
	if err != nil {
		return err
	}
	var session string
	var out model.ApproveOpened
	err = s.auth.TryLink(r.Context(), address, func(tx *sql.Tx) (bool, error) {
		var err error
		session, out, err = s.audits.OpenLink(r.Context(), tx, in.Token)
		if errors.Is(err, audits.ErrNoLink) {
			return false, nil
		}
		return err == nil, err
	})
	var locked auth.LockedError
	switch {
	case errors.Is(err, auth.ErrNoLink):
		return errNoApproveLink
	case errors.As(err, &locked):
		return tooManyTries(w, locked)
	case err != nil:
		return err
	}
	if session != "" {
		http.SetCookie(w, &http.Cookie{
			Name: approveCookie, Value: session, Path: "/api/approve/" + out.AuditID, MaxAge: int(audits.LinkSession / time.Second),
			HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode,
		})
	}
	return writeJSON(w, http.StatusOK, out)
}

// approver is who opened a link, for which time that the audit was finished, and whether it still waits.
type approver struct {
	access.Person
	round int
	open  bool
}

// byApproveLink passes on only requests from a window that opened a link to approve the audit in the address. When
// somebody else is signed in in this browser the link is not theirs.
func (s *server) byApproveLink(h func(http.ResponseWriter, *http.Request, approver) error) guarded {
	return s.anyone(func(w http.ResponseWriter, r *http.Request) error {
		cookie, err := r.Cookie(approveCookie)
		if err != nil {
			return errNoApproveLink
		}
		var who approver
		who.Person, who.round, who.open, err = s.audits.ByLink(r.Context(), cookie.Value, r.PathValue("id"))
		if errors.Is(err, audits.ErrNoLink) {
			return errNoApproveLink
		}
		if err != nil {
			return err
		}
		user, _, err := s.auth.Session(r.Context(), sessionToken(r))
		if err == nil && user.ID != who.ID {
			return refuse(http.StatusForbidden, "other_person", "This link is for somebody else than the person who is signed in here. Sign out to use it, or decide in the app if you may.")
		}
		if err != nil && !errors.Is(err, auth.ErrNotSignedIn) {
			return err
		}
		return h(w, r, who)
	})
}

func (s *server) showApproving(w http.ResponseWriter, r *http.Request, who approver) error {
	id := r.PathValue("id")
	if !who.open {
		return s.tooLate(r, id, who.round)
	}
	out, err := s.approving(r.Context(), who.Person, id)
	out.Versions, out.Report = []model.Version{}, audits.Showing(out.Report)
	out.Report.Changes = nil
	return answer(w, out, err)
}

func (s *server) decideByLink(w http.ResponseWriter, r *http.Request, who approver) error {
	round, err := roundOf(r)
	if err != nil || round != who.round {
		return errNotFound
	}
	out, err := s.decided(w, r, who.Person, round)
	if late := (*audits.DecidedError)(nil); errors.As(err, &late) {
		return s.tooLate(r, r.PathValue("id"), round)
	}
	return answer(w, out, err)
}

func (s *server) tooLate(r *http.Request, id string, round int) error {
	late, err := s.audits.DecidedOverLink(r.Context(), id, round)
	if err != nil {
		return auditError(err)
	}
	return auditError(late)
}

func (s *server) openApprovePhoto(w http.ResponseWriter, r *http.Request, who approver) error {
	if !who.open {
		return errNoApproveLink
	}
	report, err := s.audits.Report(r.Context(), who.Person, r.PathValue("id"))
	if err != nil {
		return auditError(err)
	}
	if !slices.ContainsFunc(audits.Showing(report).Files, func(f model.AuditFile) bool { return f.ID == r.PathValue("fileId") }) {
		return errNotFound
	}
	content, err := s.files.OpenFor(r.Context(), who.CompanyID, r.PathValue("id"), r.PathValue("fileId"), r.PathValue("copy"))
	return send(w, r, content, err)
}

func (s *server) openApproveLogo(w http.ResponseWriter, r *http.Request, who approver) error {
	if !who.open {
		return errNoApproveLink
	}
	report, err := s.audits.Report(r.Context(), who.Person, r.PathValue("id"))
	if err != nil {
		return auditError(err)
	}
	if !slices.Contains(audits.Logos(report), r.PathValue("logoId")) {
		return errNotFound
	}
	kind, logo, err := companies.Logo(r.Context(), s.db.Read, who.CompanyID, r.PathValue("logoId"))
	return sendLogo(w, kind, logo, err)
}
