package mail

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	gomail "github.com/wneessen/go-mail"

	"audit/internal/model"
	"audit/internal/scoring"
	"audit/internal/validation"
)

// email is one message, before it is written out. Addresses in bcc are not part of it: nothing in it may tell
// that they get it.
type email struct {
	id      string
	from    model.MailServer
	to, cc  []string
	subject string
	body    body
	pdf     io.ReadSeeker
	pdfName string
	at      time.Time
}

// body is what an email says, once as text and once as simple HTML.
type body struct {
	message    string
	highlights *highlights
	items      []item
	after      string // comes after the items
	link       string
	// linkText says why there is a link.
	linkText string
}

// item is one of several things that an email is about, each with a link of its own.
type item struct {
	Title string
	Lines []string
	// Link can be empty, for somebody who cannot open it. LinkName is what it says in the page.
	Link, LinkName string
}

type highlights struct {
	Score, Result, Counts string
	Failed                []string
}

var page = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="en">
<body style="margin:0;padding:16px;font-family:Helvetica,Arial,sans-serif;font-size:16px;line-height:24px;color:#1B2430">
{{if .Message}}{{range .Lines}}<p style="margin:0">{{if .}}{{.}}{{else}}&nbsp;{{end}}</p>
{{end}}{{end}}{{with .Highlights}}<div style="margin:16px 0 0;padding:12px 16px;border:1px solid #DDE1E6;background:#F6F7F8">
<p style="margin:0;font-weight:bold">{{.Score}}. {{.Result}}</p>
<p style="margin:0">{{.Counts}}</p>
{{range .Failed}}<p style="margin:4px 0 0">{{.}}</p>
{{end}}</div>
{{end}}{{range .Items}}<div style="margin:16px 0 0;padding:12px 16px;border:1px solid #DDE1E6">
<p style="margin:0;font-weight:bold">{{.Title}}</p>
{{range .Lines}}<p style="margin:0">{{if .}}{{.}}{{else}}&nbsp;{{end}}</p>
{{end}}{{if .Link}}<p style="margin:4px 0 0"><a href="{{.Link}}" style="color:#1F3A5F">{{.LinkName}}</a></p>
{{end}}</div>
{{end}}{{range .After}}<p style="margin:16px 0 0">{{.}}</p>
{{end}}{{if .Link}}<p style="margin:16px 0 0">{{.LinkText}}<br><a href="{{.Link}}" style="color:#1F3A5F;word-break:break-all">{{.Link}}</a></p>
{{end}}</body>
</html>
`))

func (b body) text() string {
	var out strings.Builder
	if b.message != "" {
		out.WriteString(b.message + "\n")
	}
	if h := b.highlights; h != nil {
		fmt.Fprintf(&out, "\n%s. %s\n%s\n", h.Score, h.Result, h.Counts)
		for _, failed := range h.Failed {
			out.WriteString(failed + "\n")
		}
	}
	for _, i := range b.items {
		fmt.Fprintf(&out, "\n%s\n%s\n", i.Title, strings.Join(i.Lines, "\n"))
		if i.Link != "" {
			out.WriteString(i.Link + "\n")
		}
	}
	if b.after != "" {
		out.WriteString("\n" + b.after + "\n")
	}
	if b.link != "" {
		fmt.Fprintf(&out, "\n%s\n%s\n", b.linkText, b.link)
	}
	return strings.TrimPrefix(out.String(), "\n")
}

func (b body) html() (string, error) {
	var out strings.Builder
	err := page.Execute(&out, map[string]any{
		"Message": b.message, "Lines": strings.Split(b.message, "\n"), "Highlights": b.highlights, "Link": b.link, "LinkText": b.linkText,
		"Items": b.items, "After": strings.FieldsFunc(b.after, func(c rune) bool { return c == '\n' }),
	})
	return out.String(), err
}

// write puts the email in the form it travels in.
func (e email) write() ([]byte, error) {
	msg := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	if err := msg.FromFormat(oneLine(e.from.FromName), e.from.FromAddress); err != nil {
		return nil, err
	}
	if e.from.ReplyTo != "" {
		if err := msg.ReplyTo(e.from.ReplyTo); err != nil {
			return nil, err
		}
	}
	if len(e.to) > 0 {
		if err := msg.To(e.to...); err != nil {
			return nil, err
		}
	}
	if len(e.cc) > 0 {
		if err := msg.Cc(e.cc...); err != nil {
			return nil, err
		}
	}
	if len(e.to)+len(e.cc) == 0 {
		// The usual way to say that who gets it is not told, for somebody in bcc.
		msg.SetGenHeaderPreformatted("To", "undisclosed-recipients:;")
	}
	msg.Subject(oneLine(e.subject))
	msg.SetMessageIDWithValue(e.id)
	msg.SetDateWithValue(e.at)
	html, err := e.body.html()
	if err != nil {
		return nil, err
	}
	msg.SetBodyString(gomail.TypeTextPlain, e.body.text())
	msg.AddAlternativeString(gomail.TypeTextHTML, html)
	if e.pdf != nil {
		msg.AttachReadSeeker(oneLine(e.pdfName), e.pdf, gomail.WithFileContentType("application/pdf"))
	}
	var out bytes.Buffer
	_, err = msg.WriteTo(&out)
	return out.Bytes(), err
}

// oneLine makes one line of a text, so that nothing in a name or a subject can start another header.
func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(c rune) bool {
		return unicode.IsControl(c) || c == '\u2028' || c == '\u2029'
	}), " ")
}

// lines keeps the line breaks of a text and drops every other control character.
func lines(text string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text))
}

// messageID is the same every time for this send and address, so that a mail server and the person's own mailbox
// can see that a second copy is the same email. address is empty for an email to everybody.
func messageID(sendID, address, from string) string {
	sum := sha256.Sum256([]byte(sendID + "\n" + strings.ToLower(address)))
	return hex.EncodeToString(sum[:16]) + from[strings.LastIndexByte(from, '@'):]
}

func highlightsOf(report model.AuditReport) *highlights {
	h := highlights{Score: validation.ScoreText(report.Outcome.Score), Result: "No critical failures"}
	switch report.Outcome.Result {
	case model.ResultFailed:
		h.Result = "This audit failed"
	case model.ResultNone:
		h.Result = "Nothing scored"
	}
	h.Counts = fmt.Sprintf("%d passed, %d failed", report.Outcome.Passed, report.Outcome.Failed)
	if report.Design != nil && !report.Design.Failures {
		return &h
	}
	for _, f := range failedOf(report) {
		h.Failed = append(h.Failed, f.String())
	}
	return &h
}

// failed is a question that failed, with the number it has in the report.
type failed struct {
	number  int
	q       model.Question
	comment string
}

func (f failed) String() string { return fmt.Sprintf("%d. %s", f.number, oneLine(f.q.Text)) }

func failedOf(report model.AuditReport) []failed {
	answers := map[string]model.AuditAnswer{}
	for _, a := range report.Answers {
		answers[a.QuestionID] = a
	}
	var list []failed
	number := 0
	for _, section := range report.Content.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				if !q.Active {
					continue
				}
				number++ // the way the report numbers them
				if how, _, _ := scoring.Judge(q, answers[q.ID].Value); how == scoring.Failed {
					list = append(list, failed{number, q, answers[q.ID].Comment})
				}
			}
		}
	}
	return list
}

// keep writes an email to a file, for when there is no mail server. The same email is the same file.
func keep(dir, id string, content []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "making-*") // only for this user
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(content); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	name, _, _ := strings.Cut(id, "@")
	return os.Rename(file.Name(), filepath.Join(dir, name+".eml"))
}
