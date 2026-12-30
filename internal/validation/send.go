package validation

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"audit/internal/model"
	"audit/internal/scoring"
)

// The limits of one send. web/src/send.ts holds the same rules, and the cases in testdata keep the two equal.
const (
	MaxRecipients = 50
	MaxSubject    = 200
	MaxMessage    = 5_000
)

// address takes what every mail server takes: no quotes, no display name, and nothing that could end a header.
var address = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+(\\.[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+)*" +
	`@([A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?\.)+[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$`)

// ValidAddress says whether a report can be mailed to this.
func ValidAddress(email string) bool {
	return len(email) <= 254 && strings.IndexByte(email, '@') <= 64 && address.MatchString(email)
}

// UsualRecipients is who usually gets a report: the people of the site and those of the checklist, everybody once.
func UsualRecipients(d model.Delivery, site []model.Recipient) []model.Recipient {
	all, there := []model.Recipient{}, map[string]bool{}
	add := func(r model.Recipient) {
		if key := strings.ToLower(r.Email); !there[key] {
			there[key] = true
			all = append(all, r)
		}
	}
	for _, list := range []struct {
		kind   model.RecipientKind
		emails []string
	}{{model.RecipientTo, d.To}, {model.RecipientCc, d.Cc}, {model.RecipientBcc, d.Bcc}} {
		for _, r := range site {
			if d.SiteRecipients && r.Kind == list.kind {
				add(r)
			}
		}
		for _, email := range list.emails {
			add(model.Recipient{Kind: list.kind, Email: email})
		}
	}
	return all
}

// SendProblems says what is wrong with a send, by field.
func SendProblems(send model.SaveSend) map[string]string {
	problems := map[string]string{}
	if len(send.Recipients) == 0 {
		problems["recipients"] = "Choose who gets it."
	}
	if problem := RecipientProblem(send.Recipients); problem != "" {
		problems["recipients"] = problem
	}
	if problem := SubjectProblem(send.Subject); problem != "" {
		problems["subject"] = problem
	}
	if problem := MessageProblem(send.Message); problem != "" {
		problems["message"] = problem
	}
	return problems
}

// RecipientProblem looks for an email that is not one, and for one that is there twice.
func RecipientProblem(recipients []model.Recipient) string {
	seen := map[string]bool{}
	for _, r := range recipients {
		key := strings.ToLower(r.Email)
		switch {
		case !ValidAddress(r.Email):
			return "Type a full email, like name@example.com."
		case seen[key]:
			return "That email is already in the list."
		}
		seen[key] = true
	}
	if len(recipients) > MaxRecipients {
		return "Send it to 50 people at most."
	}
	return ""
}

func SubjectProblem(subject string) string {
	switch {
	case scoring.Blank(subject):
		return "Write a subject."
	case utf8.RuneCountInString(subject) > MaxSubject:
		return "Use 200 characters or fewer."
	}
	return ""
}

func MessageProblem(message string) string {
	if utf8.RuneCountInString(message) > MaxMessage {
		return "Use 5,000 characters or fewer."
	}
	return ""
}

// Filling is what the words in square brackets stand for.
type Filling struct {
	Checklist string `json:"checklist"`
	Site      string `json:"site"`
	Date      string `json:"date"`
	Score     *int   `json:"score"`
	Person    string `json:"person"`
}

// Fill puts the values in the place of [checklist], [site], [date], [score] and [person], once: a site that is
// called "[person]" keeps its name.
func Fill(text string, with Filling) string {
	date := with.Date
	if day, err := time.Parse(time.DateOnly, with.Date); err == nil {
		date = day.Format("2 January 2006")
	}
	return strings.NewReplacer("[checklist]", with.Checklist, "[site]", with.Site, "[date]", date,
		"[score]", ScoreText(with.Score), "[person]", with.Person).Replace(text)
}

func ScoreText(score *int) string {
	if score == nil {
		return "No score"
	}
	return strconv.Itoa(*score) + "%"
}
