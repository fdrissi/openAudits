package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"audit/internal/auth"
	"audit/internal/testkit"
)

// typing answers the questions of a command from a file instead of a person.
func typing(t *testing.T, lines ...string) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "typed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	before := os.Stdin
	os.Stdin = file
	t.Cleanup(func() { os.Stdin = before; file.Close() })
}

// printed returns what a command prints.
func printed(t *testing.T, command func()) string {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "printed")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	before := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = before }()
	command()
	text, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestOwner(t *testing.T) {
	const email, first, second = "me@company.example", "the first password", "the second password"
	ctx, database := t.Context(), testkit.Database(t)
	people := auth.New(database, "a secret for tests", time.Now)
	signIn := func(password string) (string, error) {
		token, _, err := people.SignIn(ctx, email, password, "192.0.2.1")
		return token, err
	}

	if err := owner(ctx, database, true); err == nil {
		t.Error("reset worked with no owner")
	}
	typing(t, email, "Robin", "Field", "short")
	if err := owner(ctx, database, false); err == nil {
		t.Error("a short password was taken")
	}
	typing(t, email, "Robin", "Field", first, second)
	if err := owner(ctx, database, false); err == nil {
		t.Error("two different passwords were taken")
	}
	t.Setenv("TZ", "Asia/Tokyo")
	typing(t, "Me@Company.example", "Robin", "Field", first, first)
	said := printed(t, func() {
		if err := owner(ctx, database, false); err != nil {
			t.Fatal(err)
		}
	})
	if want := "Owner added. You can sign in now. Your time zone is Asia/Tokyo, you can change it in Settings.\n"; !strings.HasSuffix(said, want) {
		t.Errorf("said %q at the end, want %q", said, want)
	}
	token, err := signIn(first)
	if err != nil {
		t.Fatal(err)
	}
	if me, _, err := people.Session(ctx, token); err != nil || me.TimeZone != "Asia/Tokyo" {
		t.Errorf("got the zone %q and %v, want Asia/Tokyo", me.TimeZone, err)
	}
	typing(t, "other@company.example", "Kim", "", first, first)
	if err := owner(ctx, database, false); err == nil {
		t.Error("a second owner was made")
	}

	for range 6 {
		signIn("not the password")
	}
	typing(t, second, second)
	if err := owner(ctx, database, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := people.Session(ctx, token); err != auth.ErrNotSignedIn {
		t.Errorf("the old session still works: %v", err)
	}
	if _, err := signIn(first); err != auth.ErrWrong {
		t.Errorf("the old password: %v", err)
	}
	if _, err := signIn(second); err != nil {
		t.Errorf("the new password: %v", err)
	}
}

func TestZoneFrom(t *testing.T) {
	const mac, linux = "/var/db/timezone/zoneinfo/Asia/Bangkok", "/usr/share/zoneinfo/America/Argentina/Ushuaia"
	for _, test := range []struct{ name, setting, link, text, want string }{
		{"TZ is a name", "Asia/Tokyo", mac, "Europe/Paris\n", "Asia/Tokyo"},
		{"TZ with a colon", ":Asia/Tokyo", mac, "", "Asia/Tokyo"},
		{"TZ is not there", "", mac, "", "Asia/Bangkok"},
		{"TZ is a rule", "CST6CDT,M3.2.0,M11.1.0", mac, "", "Asia/Bangkok"},
		{"TZ is a path", "/usr/share/zoneinfo/Asia/Tokyo", mac, "", "Asia/Bangkok"},
		{"TZ is the word that means this computer", "Local", mac, "", "Asia/Bangkok"},
		{"the link", "", linux, "Europe/Paris\n", "America/Argentina/Ushuaia"},
		{"a link from its own folder", "", "../usr/share/zoneinfo/Etc/UTC", "", "Etc/UTC"},
		{"the link goes elsewhere", "", "/etc/clock", "Europe/Paris\n", "Europe/Paris"},
		{"the link has no zone", "", "/usr/share/zoneinfo/Nowhere/Here", "Europe/Paris\n", "Europe/Paris"},
		{"only the text", "", "", "Europe/Paris\n", "Europe/Paris"},
		{"a text that is no zone", "Mars/Base", "", "here\n", "Europe/London"},
		{"nothing", "", "", "", "Europe/London"},
	} {
		if got := zoneFrom(test.setting, test.link, test.text); got != test.want {
			t.Errorf("%s: got %s, want %s", test.name, got, test.want)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"start"}, {"serve", "--port"}, {"owner", "--remove"}, {"backup"}, {"restore"}, {"backup", "a", "b"}, {"restore", "--force"}} {
		if err := run(t.Context(), args); err == nil || !strings.Contains(err.Error(), "Usage:") {
			t.Errorf("%v: got %v, want the usage", args, err)
		}
	}
}
