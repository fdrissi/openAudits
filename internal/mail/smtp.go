package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wneessen/go-mail/smtp"

	"audit/internal/model"
)

// Problem is why an email did not go. Reason is ours, in plain words: what the mail server said is only in the log.
type Problem struct {
	Step   string
	Reason string
	// Final means that trying again would end the same way.
	Final bool
	// Maybe means that the email was handed over whole, and that no answer came.
	Maybe bool
}

const (
	stepConnect = "Connecting"
	stepEncrypt = "Encryption"
	stepSignIn  = "Signing in"
	stepFrom    = "From address"
	stepAddress = "Address"
	stepEmail   = "Handing over the email"
)

const (
	// answerIn is how long the mail server may take to answer.
	answerIn = 30 * time.Second
	// handOverIn is for an email with a large PDF on a slow line.
	handOverIn = 5 * time.Minute
	// stopIn is how long an email that is being handed over may still take once the app is stopping.
	stopIn = 5 * time.Second
)

// server is a mail server with the password to it.
type server struct {
	model.MailServer
	password string
}

// line is an open connection to a mail server that let us in.
type line struct {
	conn   net.Conn
	client *smtp.Client
	log    *slog.Logger
	// hidden is what must not get into the log, also when the mail server says it back to us.
	hidden  []string
	release func() bool

	mu       sync.Mutex
	stopping bool
}

// dial connects, encrypts and signs in. go-mail can do these in one go, but then nobody can tell which one failed.
func (s *Service) dial(ctx context.Context, to server) (*line, *Problem) {
	l := &line{log: s.log, hidden: forms(to.UserName, to.password)}
	address := net.JoinHostPort(to.Server, strconv.Itoa(to.Port))
	dialer := net.Dialer{Timeout: answerIn}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, l.problem(stepConnect, "The mail server could not be reached.", err)
	}
	l.conn = conn
	// Without encryption the password and the report could be read on the way, so only within this computer.
	if remote, ok := conn.RemoteAddr().(*net.TCPAddr); to.Security == model.MailSecurityNone && (!ok || !remote.IP.IsLoopback()) {
		conn.Close()
		return nil, l.problem(stepEncrypt, "Without encryption only a mail server on this computer can be used.", nil)
	}
	l.release = context.AfterFunc(ctx, l.stop)
	if problem := s.greet(ctx, l, to); problem != nil {
		l.close()
		return nil, problem
	}
	return l, nil
}

func (s *Service) greet(ctx context.Context, l *line, to server) *Problem {
	l.limit(answerIn)
	encryption := &tls.Config{ServerName: to.Server, MinVersion: tls.VersionTLS12, RootCAs: s.roots}
	conn := l.conn
	if to.Security == model.MailSecurityTLS {
		secure := tls.Client(l.conn, encryption)
		if err := secure.HandshakeContext(ctx); err != nil {
			return l.encryptionProblem(err)
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, to.Server)
	if err != nil {
		return l.problem(stepConnect, "The mail server does not answer as one.", err)
	}
	l.client = client
	client.SkipSMTPUTF8(true) // every address and header is plain ASCII by then
	if err := client.Hello(s.helo); err != nil {
		return l.problem(stepConnect, "The mail server does not answer as one.", err)
	}
	if to.Security == model.MailSecurityStartTLS {
		if offered, _ := client.Extension("STARTTLS"); !offered {
			return l.problem(stepEncrypt, "The mail server offers no encryption, so nothing was sent.", nil)
		}
		if err := client.StartTLS(encryption); err != nil {
			return l.encryptionProblem(err)
		}
	}
	if to.UserName == "" {
		return nil
	}
	_, ways := client.Extension("AUTH")
	auth := signIn(strings.Fields(strings.ToUpper(ways)), to)
	if auth == nil {
		return l.problem(stepSignIn, "The mail server offers no way to sign in with a password.", nil)
	}
	if err := client.Auth(auth); err != nil {
		var answer *textproto.Error
		switch {
		case !errors.As(err, &answer):
			return l.problem(stepSignIn, "The connection to the mail server broke.", err)
		case answer.Code >= 500:
			return l.problem(stepSignIn, "The mail server refused the user name or password.", err)
		default:
			return l.problem(stepSignIn, "The mail server cannot sign us in right now.", err)
		}
	}
	return nil
}

// signIn picks how to give the password. By now the connection is encrypted, or stays within this computer.
func signIn(offered []string, to server) smtp.Auth {
	plain := to.Security == model.MailSecurityNone
	for _, way := range offered {
		switch way {
		case "PLAIN":
			return smtp.PlainAuth("", to.UserName, to.password, to.Server, plain)
		case "LOGIN":
			return smtp.LoginAuth(to.UserName, to.password, to.Server, plain)
		case "CRAM-MD5":
			return smtp.CRAMMD5Auth(to.UserName, to.password)
		}
	}
	return nil
}

func (l *line) encryptionProblem(err error) *Problem {
	var certificate *tls.CertificateVerificationError
	var name x509.HostnameError
	if errors.As(err, &certificate) || errors.As(err, &name) {
		return l.problem(stepEncrypt, "The certificate of the mail server is not valid for this address.", err)
	}
	return l.problem(stepEncrypt, "No safe connection to the mail server could be made.", err)
}

// send hands one email over for these addresses. It returns the problem of each address that did not get it, and
// whether the line can still be used. It says so per address because one that is refused must not stop the others,
// which is why this does not leave it to go-mail's own Send.
func (l *line) send(from string, to []string, email []byte, words []string) (problems map[string]*Problem, usable bool) {
	hidden := l.hidden
	defer func() { l.hidden = hidden }()
	l.hidden = append(words, l.hidden...)

	problems = map[string]*Problem{}
	all := func(addresses []string, p *Problem) {
		for _, address := range addresses {
			problems[address] = p
		}
	}
	l.limit(answerIn)
	if offered, size := l.client.Extension("SIZE"); offered {
		if most, err := strconv.Atoi(size); err == nil && most > 0 && len(email) > most {
			refused := l.problem(stepEmail, tooLarge, nil, "bytes", len(email), "most", most)
			refused.Final = true
			all(to, refused)
			return problems, true
		}
	}
	if err := l.client.Mail("<" + from + ">"); err != nil {
		reason := "The mail server cannot take emails right now."
		if code(err) >= 500 {
			reason = "The mail server refused the from address."
		}
		all(to, l.problem(stepFrom, reason, err))
		return problems, l.reset(err)
	}
	var taken []string
	for i, address := range to {
		l.limit(answerIn)
		err := l.client.Rcpt("<" + address + ">")
		if err == nil {
			taken = append(taken, address)
			continue
		}
		if code(err) == 0 || code(err) == 421 { // 421 is a mail server that hangs up
			broken := l.problem(stepAddress, "The connection to the mail server broke.", err)
			all(taken, broken)
			all(to[i:], broken)
			return problems, false
		}
		problems[address] = l.problem(stepAddress, "The mail server cannot take this address right now.", err)
		if code(err) >= 500 {
			problems[address].Reason, problems[address].Final = "The mail server refused this address.", true
		}
	}
	if len(taken) == 0 {
		return problems, l.reset(nil)
	}
	writer, err := l.client.Data()
	if err != nil {
		all(taken, l.emailProblem(err))
		return problems, l.reset(err)
	}
	l.limit(handOverIn)
	if _, err := writer.Write(email); err != nil {
		all(taken, l.problem(stepEmail, "The connection to the mail server broke.", err))
		return problems, false
	}
	if err := writer.Close(); err != nil {
		if code(err) == 0 {
			// The whole email was handed over and the answer is missing. Nobody can know whether the mail server
			// took it, so it is tried again: the Message-ID is the same, by which most of them see that it is one
			// email. Losing a report without a word would be worse than one that comes twice.
			lost := l.problem(stepEmail, "The connection broke before the mail server answered.", err)
			lost.Maybe = true
			all(taken, lost)
			return problems, false
		}
		all(taken, l.emailProblem(err))
		return problems, l.reset(err)
	}
	return problems, l.reset(nil)
}

const tooLarge = "The email is too large for the mail server."

func (l *line) emailProblem(err error) *Problem {
	p := l.problem(stepEmail, "The mail server cannot take the email right now.", err)
	switch code(err) {
	case 0:
		p.Reason = "The connection to the mail server broke."
	case 552:
		p.Reason, p.Final = tooLarge, true
	default:
		if code(err) >= 500 {
			p.Reason, p.Final = "The mail server refused the email.", true
		}
	}
	return p
}

// reset makes the line ready for the next email, and says whether it is.
func (l *line) reset(err error) bool {
	if err != nil && (code(err) == 0 || code(err) == 421) {
		return false
	}
	l.limit(answerIn)
	return l.client.Reset() == nil
}

func (l *line) close() {
	l.release()
	if l.client != nil {
		l.limit(stopIn)
		l.client.Quit()
	}
	l.conn.Close()
}

// limit gives the mail server this long, or less when the app is stopping.
func (l *line) limit(most time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopping {
		most = min(most, stopIn)
	}
	l.conn.SetDeadline(time.Now().Add(most))
}

func (l *line) stop() {
	l.mu.Lock()
	l.stopping = true
	l.mu.Unlock()
	l.limit(stopIn)
}

// problem writes what happened to the log, without the password and the email, and returns what people are told.
func (l *line) problem(step, reason string, err error, more ...any) *Problem {
	details := append([]any{"step", step, "reason", reason}, more...)
	if err != nil {
		text := hide(err.Error(), l.hidden)
		if step == stepSignIn && code(err) != 0 {
			text = "" // whatever a mail server says here can hold a part of what it was given
		}
		details = append(details, "code", code(err), "answer", text)
	}
	l.log.Warn("mail", details...)
	return &Problem{Step: step, Reason: reason}
}

// code is the number the mail server answered with, or 0 when it did not answer.
func code(err error) int {
	var answer *textproto.Error
	if errors.As(err, &answer) {
		return answer.Code
	}
	return 0
}

// forms lists the ways in which a password can come back to us.
func forms(userName, password string) []string {
	if password == "" {
		return nil
	}
	encode := base64.StdEncoding.EncodeToString
	return []string{
		encode(fmt.Appendf(nil, "\x00%s\x00%s", userName, password)), encode([]byte(password)), password,
	}
}

// hide takes the words out of a text, and keeps the rest short.
func hide(text string, words []string) string {
	for _, word := range words {
		if word = strings.TrimSpace(word); word != "" {
			text = strings.ReplaceAll(text, word, "***")
		}
	}
	const most = 300
	if short := []rune(text); len(short) > most {
		text = string(short[:most])
	}
	return text
}
