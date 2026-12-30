package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"audit/internal/db"
)

// longestPassword keeps somebody from having the server work on a whole book.
const longestPassword = 200

// ErrSamePassword is for somebody who has to choose a new one and types the one they were given.
var ErrSamePassword = errors.New("choose another password than the one you have now")

// common is what many passwords are made of. With digits around it, one of them is guessed in no time.
var common = strings.Fields(`password passwort passw0rd passwd welcome welkom letmein changeme trustno iloveyou sunshine princess football baseball
	basketball superman batman dragon monkey master shadow michael jordan charlie computer internet samsung google facebook whatever freedom
	secret hello login admin administrator manager owner user guest test demo sample default system server audit audits auditor report reports
	company office work business summer winter spring autumn january february march april june july august september october november december
	monday tuesday wednesday thursday friday saturday sunday london england liverpool arsenal chelsea manchester love happy cheese chocolate
	pokemon starwars killer hunter mustang access qwerty qwertz azerty`)

// runs are the rows of a keyboard and what people count with.
var runs = []string{"abcdefghijklmnopqrstuvwxyz", "01234567890", "qwertyuiop", "asdfghjkl", "zxcvbnm", "qwertzuiop", "yxcvbnm", "azertyuiop", "qsdfghjklm", "wxcvbn", "1qaz2wsx3edc4rfv5tgb6yhn7ujm"}

// looks are the signs that stand for a letter in a password.
var looks = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// CheckNewPassword says what is wrong with a password that somebody chose. about is what others know: their name, their
// email and their company.
func CheckNewPassword(password string, about ...string) error {
	switch length := utf8.RuneCountInString(password); {
	case length < MinPassword:
		return fmt.Errorf("use at least %d characters for the password", MinPassword)
	case length > longestPassword:
		return fmt.Errorf("use %d characters at most for the password", longestPassword)
	}
	plain := onlyLetters(strings.ToLower(password), true)
	if repeats(plain) || counts(plain) {
		return errors.New("this password repeats or counts, so it is easy to guess. Use a few words that do not belong together")
	}
	var known []string
	for _, text := range about {
		known = append(known, strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })...)
	}
	// Once as it is typed, and once as a person reads the signs in it.
	for _, text := range []string{plain, looks.Replace(strings.ToLower(password))} {
		if mostly(text, known) {
			return errors.New("this password is mostly a name, an email or the company, so it is easy to guess. Use a few words that do not belong together")
		}
		if mostly(text, common) {
			return errors.New("this password is a common one, so it is easy to guess. Use a few words that do not belong together")
		}
	}
	return nil
}

// mostly says whether a text has some of these words and hardly another letter.
func mostly(text string, words []string) bool {
	left := without(text, words)
	return left != onlyLetters(text, false) && utf8.RuneCountInString(left) < MinPassword/2
}

// without takes some words out of a text, the longest first, and leaves its other letters.
func without(text string, words []string) string {
	words = slices.Clone(words)
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) })
	for _, word := range words {
		if utf8.RuneCountInString(word) >= 3 {
			text = strings.ReplaceAll(text, word, " ")
		}
	}
	return onlyLetters(text, false)
}

func onlyLetters(text string, orDigits bool) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || orDigits && unicode.IsDigit(r) {
			return r
		}
		return -1
	}, text)
}

// repeats says whether a text is a short piece again and again, or has only a few different letters.
func repeats(text string) bool {
	letters := []rune(text)
	different := map[rune]bool{}
	for _, r := range letters {
		different[r] = true
	}
	if len(different) < 5 {
		return true
	}
	for size := 1; size <= len(letters)/3; size++ {
		again := 0
		for i := size; i < len(letters); i++ {
			if letters[i] == letters[i-size] {
				again++
			}
		}
		if again == len(letters)-size {
			return true
		}
	}
	return false
}

// counts says whether most of a text goes along a row of the keyboard or the alphabet, in one direction.
func counts(text string) bool {
	letters, along := []rune(text), 0
	for i := 1; i < len(letters); i++ {
		pair, back := string(letters[i-1:i+1]), string([]rune{letters[i], letters[i-1]})
		if letters[i] == letters[i-1] || slices.ContainsFunc(runs, func(run string) bool { return strings.Contains(run, pair) || strings.Contains(run, back) }) {
			along++
		}
	}
	return along*4 >= (len(letters)-1)*3
}

// SetPassword gives a person another password, ends their links and signs them out everywhere but in the session of keep.
// given means that somebody else chose it, so that they have to choose one of their own first.
func SetPassword(ctx context.Context, tx *sql.Tx, userID, hash string, given bool, keep string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, new_password = ?, updated_at = ? WHERE id = ?`, hash, given, db.Time(now), userID); err != nil {
		return err
	}
	return EndAccess(ctx, tx, userID, keep)
}

// EndAccess ends the links of a person and all of their sessions but that of keep.
func EndAccess(ctx context.Context, tx *sql.Tx, userID, keep string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM password_links WHERE user_id = ?`, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash IS NOT ?`, userID, tokenHash(keep))
	return err
}

// CheckOwn checks the password of somebody who is signed in, for what needs it again, and gives the hash that it fits.
// Checking takes a while, so what needs it asks StillIn in its transaction. Wrong tries count as when signing in.
func (s *Service) CheckOwn(ctx context.Context, user User, password, address string) (hash string, err error) {
	email := s.fingerprint("email", user.Email)
	if err := s.countTry(ctx, email, s.fingerprint("address", address)); err != nil {
		return "", err
	}
	if err := s.db.Read.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, user.ID).Scan(&hash); err != nil {
		return "", err
	}
	right, err := CheckPassword(ctx, password, hash)
	if err != nil {
		return "", err
	}
	if !right {
		return "", ErrWrong
	}
	_, err = s.db.Write.ExecContext(ctx, `DELETE FROM sign_in_attempts WHERE email_hash = ?`, email)
	return hash, err
}

// StillIn returns ErrNotSignedIn when a person has another password than the one with this hash now, is disabled, or
// their session has ended.
func StillIn(ctx context.Context, tx *sql.Tx, userID, hash, token string) error {
	var still bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users u JOIN sessions s ON s.user_id = u.id WHERE u.id = ? AND u.password_hash = ? AND u.disabled_at IS NULL AND s.token_hash = ?)`,
		userID, hash, tokenHash(token)).Scan(&still)
	if err == nil && !still {
		return ErrNotSignedIn
	}
	return err
}

// ChangePassword gives somebody who is signed in the password that they chose. Every other session ends. Whoever was
// given one by somebody else has just signed in with it, and is not asked for it again.
func (s *Service) ChangePassword(ctx context.Context, user User, old, password, token, address string) error {
	var hash, company string
	if err := s.db.Read.QueryRowContext(ctx, `SELECT u.password_hash, c.name FROM users u JOIN companies c ON c.id = u.company_id WHERE u.id = ?`, user.ID).Scan(&hash, &company); err != nil {
		return err
	}
	if !user.NewPassword {
		var err error
		if hash, err = s.CheckOwn(ctx, user, old, address); err != nil {
			return err
		}
	}
	if err := CheckNewPassword(password, user.FirstName, user.LastName, user.Email, company); err != nil {
		return WeakError{err}
	}
	same, err := CheckPassword(ctx, password, hash)
	if err != nil {
		return err
	}
	if same {
		return WeakError{ErrSamePassword}
	}
	next, err := HashPassword(ctx, password)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		// Somebody else can have given them another one meanwhile, or ended their access.
		if err := StillIn(ctx, tx, user.ID, hash, token); err != nil {
			return err
		}
		return SetPassword(ctx, tx, user.ID, next, false, token, s.now())
	})
}

// WeakError is for a password that somebody chose and that is not taken, with the reason for them to read.
type WeakError struct{ error }

func (e WeakError) Unwrap() error { return e.error }
