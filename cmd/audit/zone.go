package main

import (
	"os"
	"strings"

	"audit/internal/validation"
)

// zoneHere returns the time zone of this computer, or that of London when it does not say.
func zoneHere() string {
	link, _ := os.Readlink("/etc/localtime")
	text, _ := os.ReadFile("/etc/timezone")
	return zoneFrom(os.Getenv("TZ"), link, string(text))
}

// zoneFrom looks at the setting TZ, at where the link /etc/localtime goes and at the text of /etc/timezone, in this order.
func zoneFrom(setting, link, text string) string {
	_, linked, _ := strings.Cut(link, "zoneinfo/")
	// TZ may have a colon in front.
	for _, name := range []string{strings.TrimPrefix(setting, ":"), linked, strings.TrimSpace(text)} {
		if validation.ValidTimeZone(name) {
			return name
		}
	}
	return "Europe/London"
}
