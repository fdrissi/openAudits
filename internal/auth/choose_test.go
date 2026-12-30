package auth_test

import (
	"strings"
	"testing"

	"audit/internal/auth"
	"audit/internal/testkit"
)

func TestNewPasswords(t *testing.T) {
	about := []string{"Anneliese", "Oyelaran", "anneliese@northside-foods.example", "Northside Foods"}
	for password, says := range map[string]string{
		"":                                    "at least 12",
		"eleven sign":                         "at least 12",
		strings.Repeat("ab1 longer than", 20): "200 characters at most",
		"aaaaaaaaaaaaaa":                      "repeats",
		"abcabcabcabcabc":                     "repeats",
		"boat7 boat7 boat7":                   "repeats",
		"12345678901234":                      "counts",
		"qwertyuiop12345":                     "counts",
		"abcdefghijklmn":                      "counts",
		"zyxwvutsrqpon":                       "counts",
		"1qaz2wsx3edc4":                       "counts",
		"Anneliese2026!":                      "mostly a name",
		"4nn3l1ese-1984":                      "mostly a name",
		"northsidefoods1":                     "mostly a name",
		"Oyelaran Anneliese":                  "mostly a name",
		"password2026":                        "common",
		"P4ssw0rd!!2026":                      "common",
		"welcome-audit-99":                    "common",
		"SummerSunshine1":                     "common",
		"Password12345":                       "common",
		"x9$Kd2!vQm7z":                        "",
		"481-93-7720-56":                      "",
		"Anneliese rows past green barns":     "",
		"smørrebrød og kaffe":                 "",
		"привет желтый трамвай": "",
		testkit.Password: "",
	} {
		err := auth.CheckNewPassword(password, about...)
		if got := ""; err != nil {
			got = err.Error()
			if says == "" || !strings.Contains(got, says) {
				t.Errorf("%q: %q, not %q", password, got, says)
			}
		} else if says != "" {
			t.Errorf("%q was taken", password)
		}
	}
}
