package actions_test

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"audit/internal/actions"
	"audit/internal/auth"
	"audit/internal/db"
	"audit/internal/model"
)

func (k *kit) link(action, email string) string {
	k.t.Helper()
	var token string
	if err := k.db.Tx(k.t.Context(), func(tx *sql.Tx) (err error) {
		if token, err = k.actions.NewLink(k.t.Context(), tx, action, email); err != nil {
			return err
		}
		return k.actions.LinkSent(k.t.Context(), tx, action, token)
	}); err != nil {
		k.t.Fatal(err)
	}
	return token
}

// opens says whether the link opens its action, and returns the session.
func (k *kit) opens(token, address string) (string, error) {
	session, id, err := k.actions.OpenLink(k.t.Context(), token, address)
	if err == nil && id != k.outsideHas {
		k.t.Errorf("opened %s", id)
	}
	return session, err
}

func TestLink(t *testing.T) {
	k := newKit(t)
	token := k.link(k.outsideHas, outside)
	if len(token) != 43 {
		t.Errorf("the token has %d characters", len(token))
	}
	session, err := k.opens(token, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	who, err := k.actions.ByLink(t.Context(), session, k.outsideHas)
	if err != nil || !reflect.DeepEqual(who, k.byLink) {
		t.Fatalf("%+v, %v", who, err)
	}
	if _, err := k.actions.ByLink(t.Context(), session, k.tomHas); !errors.Is(err, actions.ErrNoLink) {
		t.Errorf("the session opens another action: %v", err)
	}
	if _, err := k.actions.ByLink(t.Context(), token, k.outsideHas); !errors.Is(err, actions.ErrNoLink) {
		t.Errorf("the token itself is a session: %v", err)
	}
	// Neither of them is in the database, in any table.
	for _, secret := range []string{token, session} {
		for table, column := range map[string]string{"action_links": "token_hash", "action_link_sessions": "token_hash"} {
			if n := k.count(fmt.Sprintf(`SELECT count(*) FROM %s WHERE CAST(%s AS TEXT) = '%s'`, table, column, secret)); n != 0 {
				t.Errorf("%s holds a token", table)
			}
		}
	}
	k.now = k.now.Add(12*time.Hour - time.Second)
	if _, err := k.actions.ByLink(t.Context(), session, k.outsideHas); err != nil {
		t.Error(err)
	}
	k.now = k.now.Add(time.Second)
	if _, err := k.actions.ByLink(t.Context(), session, k.outsideHas); !errors.Is(err, actions.ErrNoLink) {
		t.Errorf("after 12 hours: %v", err)
	}
	if _, err := k.opens(token, "192.0.2.1"); err != nil {
		t.Errorf("opened again: %v", err)
	}
}

func TestLinkEnds(t *testing.T) {
	for name, tt := range map[string]struct {
		end   func(k *kit)
		after time.Duration
		works bool
	}{
		"nothing happens for a year":  {func(k *kit) {}, 365 * 24 * time.Hour, true},
		"a newer one, seven days ago": {func(k *kit) { k.link(k.outsideHas, outside) }, 7 * 24 * time.Hour, false},
		"a newer one, six days ago":   {func(k *kit) { k.link(k.outsideHas, outside) }, 6 * 24 * time.Hour, true},
		"closed 29 days ago":          {func(k *kit) { k.take(k.byLink, k.outsideHas, model.ActionStepFixed, nil) }, 29 * 24 * time.Hour, true},
		"closed 30 days ago":          {func(k *kit) { k.take(k.byLink, k.outsideHas, model.ActionStepFixed, nil) }, 30 * 24 * time.Hour, false},
		"another fixer":               {func(k *kit) { k.take(k.amara, k.outsideHas, model.ActionStepFixer, nil) }, 0, false},
		"another fixer and back": {func(k *kit) {
			k.take(k.amara, k.outsideHas, model.ActionStepFixer, nil)
			k.take(k.amara, k.outsideHas, model.ActionStepFixer, func(c *model.ActionChange) { c.FixerEmail = outside })
		}, 0, false},
		"the action fell away": {func(k *kit) { k.exec(`UPDATE actions SET archived_at = given_at WHERE id = ?`, k.outsideHas) }, 0, false},
	} {
		k := newKit(t)
		token := k.link(k.outsideHas, outside)
		session, err := k.opens(token, "192.0.2.1")
		if err != nil {
			t.Fatal(name, err)
		}
		k.exec(`UPDATE action_link_sessions SET expires_at = ?`, db.Time(k.now.Add(1000*24*time.Hour)))
		tt.end(k)
		k.now = k.now.Add(tt.after)
		// Also in a window that is open.
		if _, err := k.actions.ByLink(t.Context(), session, k.outsideHas); (err == nil) != tt.works || err != nil && !errors.Is(err, actions.ErrNoLink) {
			t.Errorf("%s: the open window got %v", name, err)
		}
		if _, err := k.opens(token, "192.0.2.1"); (err == nil) != tt.works || err != nil && !errors.Is(err, actions.ErrNoLink) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Ten wrong tokens from one address, then it has to wait. A right one is not counted, and other addresses go on.
func TestWrongTokens(t *testing.T) {
	k := newKit(t)
	token := k.link(k.outsideHas, outside)
	for n := range 10 {
		if _, err := k.opens(fmt.Sprint("wrong", n), "192.0.2.1"); !errors.Is(err, actions.ErrNoLink) {
			t.Fatalf("try %d: %v", n, err)
		}
		if _, err := k.opens(token, "192.0.2.1"); n < 9 && err != nil {
			t.Fatalf("a right one after %d wrong ones: %v", n+1, err)
		}
		k.now = k.now.Add(time.Minute)
	}
	var locked auth.LockedError
	for _, one := range []string{token, "wrong again"} {
		if _, err := k.opens(one, "192.0.2.1"); !errors.As(err, &locked) || locked.Wait != 5*time.Minute {
			t.Errorf("the eleventh: %v, wait %s", err, locked.Wait)
		}
	}
	if _, err := k.opens(token, "192.0.2.2"); err != nil {
		t.Errorf("from another address: %v", err)
	}
	k.now = k.now.Add(5 * time.Minute)
	if _, err := k.opens(token, "192.0.2.1"); err != nil {
		t.Errorf("after the wait: %v", err)
	}
}

// What somebody with a link reads: no other people, no audit, no address, no name of the new fixer.
func TestByLinkShowsNoNames(t *testing.T) {
	k := newKit(t)
	id := k.outsideHas
	k.exec(`UPDATE actions SET approval_required = 1 WHERE id = ?`, id)
	k.take(k.byLink, id, model.ActionStepFixed, nil)
	k.take(k.amara, id, model.ActionStepSendBack, nil)
	k.take(k.amara, id, model.ActionStepFixer, nil)
	who := k.byLink
	who.Email = "somebody-else@outside.example"
	k.take(who, id, model.ActionStepComment, nil)
	got, err := k.actions.Get(t.Context(), who, id)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got.Events {
		names = append(names, fmt.Sprintf("%s by %q", e.What, e.Who))
	}
	if got, want := strings.Join(names, ", "), `given by "A colleague of Priya Nair", fixed by "The fixer before you", send_back by "A colleague of Priya Nair", fixer by "A colleague of Priya Nair", comment by ""`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	text := fmt.Sprintf("%+v", got)
	for _, hidden := range []string{"Amara", "Tom", "northside", outside, "somebody-else", k.audit} {
		if strings.Contains(text, hidden) {
			t.Errorf("%s is in %s", hidden, text)
		}
	}
	if got.May.Approve || !got.May.Fix || !got.Events[4].Mine || got.Events[1].Mine {
		t.Errorf("%+v", got)
	}
}
