package httpapi

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"audit/internal/auth"
	"audit/internal/model"
	"audit/internal/validation"
)

const cookieName = "session"

func (s *server) signIn(w http.ResponseWriter, r *http.Request) error {
	var in model.SignIn
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	fields := map[string]string{}
	if auth.CheckEmail(in.Email) != nil {
		fields["email"] = "Enter your email address"
	}
	if in.Password == "" {
		fields["password"] = "Enter your password"
	}
	if len(fields) > 0 {
		return refuseFields(fields)
	}

	address, err := addressOf(r)
	if err != nil {
		return err
	}
	token, user, err := s.auth.SignIn(r.Context(), in.Email, in.Password, address)
	var locked auth.LockedError
	switch {
	case errors.Is(err, auth.ErrWrong):
		return refuse(http.StatusUnauthorized, "wrong_sign_in", "That email and password do not match. Check them and try again.")
	case errors.Is(err, auth.ErrEnded):
		ended := refuse(http.StatusForbidden, "access_ended", "Your access to this app has ended. Ask the owner of the app in your company if you need it again.")
		ended.PersonID = user.ID
		return ended
	case errors.As(err, &locked):
		return tooManyTries(w, locked)
	case err != nil:
		return err
	}
	// Signing in again on the same browser replaces the session it had.
	if err := s.auth.SignOut(r.Context(), sessionToken(r)); err != nil {
		return err
	}
	entry(r).userID = user.ID
	s.setCookie(w, token)
	return writeJSON(w, http.StatusOK, user.Me)
}

// addressOf is where a request comes from, for counting wrong tries. The address that a forwarding header names is not
// used: whoever sends a request can write anything there.
func addressOf(r *http.Request) (string, error) {
	address, _, err := net.SplitHostPort(r.RemoteAddr)
	return address, err
}

func tooManyTries(w http.ResponseWriter, locked auth.LockedError) error {
	return waitFor(w, locked, "Too many wrong tries. Try again in ")
}

func waitFor(w http.ResponseWriter, locked auth.LockedError, why string) error {
	w.Header().Set("Retry-After", strconv.Itoa(int((locked.Wait+time.Second-1)/time.Second)))
	return refuse(http.StatusTooManyRequests, "too_many_tries", why+inWords(locked.Wait)+".")
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) error {
	if err := s.auth.SignOut(r.Context(), sessionToken(r)); err != nil {
		return err
	}
	http.SetCookie(w, s.cookie("", -1))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) me(w http.ResponseWriter, _ *http.Request, user auth.User) error {
	return writeJSON(w, http.StatusOK, user.Me)
}

// saveMe keeps what a person sets for themselves. Sent twice it does the same.
func (s *server) saveMe(w http.ResponseWriter, r *http.Request, user auth.User) error {
	var in model.Settings
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	in.FirstName, in.LastName = strings.TrimSpace(in.FirstName), strings.TrimSpace(in.LastName)
	if in.Signature == nil {
		in.Signature = [][][]float64{}
	}
	fields := map[string]string{}
	if in.FirstName == "" || utf8.RuneCountInString(in.FirstName) > 100 {
		fields["firstName"] = "Enter your first name, up to 100 characters"
	}
	if utf8.RuneCountInString(in.LastName) > 100 {
		fields["lastName"] = "Enter a last name of up to 100 characters"
	}
	if !validation.ValidTimeZone(in.TimeZone) {
		fields["timeZone"] = "Choose a time zone from the list"
	}
	if !slices.Contains([]model.PhotoQuality{model.PhotoQualitySmall, model.PhotoQualityStandard, model.PhotoQualityFull}, in.PhotoQuality) {
		fields["photoQuality"] = "Choose a photo quality from the list"
	}
	if len(in.Signature) > 0 && !validation.ValidStrokes(in.Signature) {
		fields["signature"] = "Draw your signature again"
	}
	if len(fields) > 0 {
		return refuseFields(fields)
	}
	out, err := s.auth.SaveSettings(r.Context(), user.ID, in)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

func (s *server) setCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, s.cookie(token, int(auth.SessionLife/time.Second)))
}

func (s *server) cookie(token string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode}
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// inWords rounds a wait up to whole minutes.
func inWords(wait time.Duration) string {
	minutes := int((wait + time.Minute - 1) / time.Minute)
	if minutes == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", minutes)
}
