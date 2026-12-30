package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"audit/internal/actions"
	"audit/internal/auth"
	"audit/internal/model"
)

func who(user auth.User) actions.Who {
	return actions.Who{Person: user.Who, Email: user.Email}
}

func (s *server) listActions(w http.ResponseWriter, r *http.Request, user auth.User) error {
	filter, err := filterOf(r)
	if err != nil {
		return err
	}
	from := 0
	if text := r.URL.Query().Get("from"); text != "" {
		if from, err = strconv.Atoi(text); err != nil || from < 0 || from > 10_000_000 {
			return errNoList
		}
	}
	out, err := s.actions.List(r.Context(), who(user), filter, from)
	return answer(w, out, err)
}

var errNoList = refuse(http.StatusBadRequest, "bad_request", "The app asked for a list the server does not have. Reload and try again.")

// filterOf reads which actions a request is about. The list, the reminders and the export all use it.
func filterOf(r *http.Request) (actions.Filter, error) {
	query := r.URL.Query()
	filter := actions.Filter{
		Tab: model.ActionTab(query.Get("tab")), Mine: query.Get("mine") == "1", Search: query.Get("search"),
		SiteID: query.Get("site"), Fixer: query.Get("fixer"), Priority: query.Get("priority"),
	}
	if !slices.Contains([]model.ActionTab{model.ActionTabAll, model.ActionTabOverdue, model.ActionTabOpen, model.ActionTabWaiting, model.ActionTabDone}, filter.Tab) {
		return filter, errNoList
	}
	return filter, nil
}

func (s *server) actionChoices(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.actions.Choices(r.Context(), who(user))
	return answer(w, out, err)
}

// openActions are the ids behind "Select every open action".
func (s *server) openActions(w http.ResponseWriter, r *http.Request, user auth.User) error {
	filter, err := filterOf(r)
	if err != nil {
		return err
	}
	out, err := s.actions.OpenOnes(r.Context(), who(user), filter)
	return answer(w, out, err)
}

func (s *server) exportActions(w http.ResponseWriter, r *http.Request, user auth.User) error {
	kind, err := sheetKind(r)
	if err != nil {
		return err
	}
	filter, err := filterOf(r)
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(user.TimeZone)
	if err != nil {
		zone = time.UTC
	}
	sheetHeaders(w, "Actions "+s.now().In(zone).Format(time.DateOnly), kind)
	return s.actions.Export(r.Context(), who(user), filter, kind, w)
}

// manyIDs has room for the ids of as many actions as one reminder can be about.
const manyIDs = 2 << 20

func (s *server) askReminder(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ReminderAsk
	if err := readJSONUpTo(w, r, manyIDs, &in); err != nil {
		return err
	}
	out, err := s.actions.Ask(r.Context(), who(user), in.Actions)
	return answer(w, out, err)
}

func (s *server) sendReminder(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.ReminderSend
	if err := readJSONUpTo(w, r, manyIDs, &in); err != nil {
		return err
	}
	out, err := s.actions.Remind(r.Context(), who(user), r.PathValue("id"), in)
	if err == nil {
		s.queue.Wake()
	}
	return answer(w, out, err)
}

// myActions is what a phone keeps for when it is offline.
func (s *server) myActions(w http.ResponseWriter, r *http.Request, user auth.User) error {
	out, err := s.actions.Mine(r.Context(), who(user))
	if err != nil {
		return err
	}
	return writeTagged(w, r, out)
}

func (s *server) getAction(w http.ResponseWriter, r *http.Request, user auth.User) error {
	return s.showAction(w, r, who(user))
}

func (s *server) changeAction(w http.ResponseWriter, r *http.Request, user auth.User) error {
	return s.takeStep(w, r, who(user))
}

func (s *server) showAction(w http.ResponseWriter, r *http.Request, who actions.Who) error {
	out, err := s.actions.Get(r.Context(), who, r.PathValue("id"))
	return answer(w, out, err)
}

func (s *server) takeStep(w http.ResponseWriter, r *http.Request, who actions.Who) error {
	var in model.ActionChange
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	out, err := s.actions.Change(r.Context(), who, r.PathValue("id"), r.PathValue("changeId"), in)
	if err == nil {
		s.queue.Wake() // for the emails about it
	}
	return answer(w, out, err)
}

// fixCookie holds the session of a link. It is only for the addresses of one action, so that it never meets the
// session of a person who signed in, and two links can be open in one browser.
const fixCookie = "fix"

var errNoLink = refuse(http.StatusNotFound, "no_link", "This link does not work any more. Ask the person who gave you the action for a new one.")

func (s *server) openFix(w http.ResponseWriter, r *http.Request) error {
	var in model.FixLink
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	address, err := addressOf(r)
	if err != nil {
		return err
	}
	session, actionID, err := s.actions.OpenLink(r.Context(), in.Token, address)
	var locked auth.LockedError
	switch {
	case errors.Is(err, actions.ErrNoLink):
		return errNoLink
	case errors.As(err, &locked):
		return tooManyTries(w, locked)
	case err != nil:
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: fixCookie, Value: session, Path: "/api/fix/" + actionID, MaxAge: int(actions.LinkSession / time.Second),
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode,
	})
	return writeJSON(w, http.StatusOK, model.FixOpened{ActionID: actionID})
}

func (s *server) saveFixPhoto(w http.ResponseWriter, r *http.Request, who actions.Who) error {
	var in model.FileDetails
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	in.ActionID = r.PathValue("id")
	out, err := s.actions.SavePhoto(r.Context(), who, r.PathValue("fileId"), in)
	return answer(w, out, err)
}

func (s *server) receiveFixPhoto(w http.ResponseWriter, r *http.Request, who actions.Who) error {
	if err := s.actions.OwnPhoto(r.Context(), who, r.PathValue("id"), r.PathValue("fileId")); err != nil {
		return auditError(err)
	}
	return s.receive(w, r, who.Person, r.PathValue("fileId"))
}

func (s *server) removeFixPhoto(w http.ResponseWriter, r *http.Request, who actions.Who) error {
	return s.removed(w, s.actions.RemovePhoto(r.Context(), who, r.PathValue("id"), r.PathValue("fileId")))
}

func (s *server) openFixPhoto(w http.ResponseWriter, r *http.Request, who actions.Who) error {
	if err := s.actions.SeesPhoto(r.Context(), who, r.PathValue("id"), r.PathValue("fileId")); err != nil {
		return auditError(err)
	}
	content, err := s.files.Open(r.Context(), who.CompanyID, r.PathValue("fileId"), r.PathValue("copy"))
	return send(w, r, content, err)
}
