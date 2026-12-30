package testkit

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/model"
)

// HangUp is what MailServer.Answer returns to break the connection instead of answering.
const HangUp = "hang up"

// Mail is an email that a MailServer took.
type Mail struct {
	From string
	To   []string
	Data string
}

// MailServer is a small mail server on this computer that keeps what it gets. Change its fields between Lock and
// Unlock.
type MailServer struct {
	Host string
	Port int
	// Roots is who signed its certificate.
	Roots *x509.CertPool

	sync.Mutex
	Security model.MailSecurity
	// NoEncryption makes it leave out the offer of STARTTLS.
	NoEncryption bool
	// OldTLS makes it speak nothing newer than TLS 1.1.
	OldTLS bool
	// UserName and Password are asked for when there is a user name.
	UserName, Password string
	// SignIns lists what was given to sign in, and Said every other command.
	SignIns, Said []string
	Mails         []Mail
	// Extensions are lines to add to what it offers, such as SIZE 1000.
	Extensions []string
	// Answer stands in for the usual answer to a command when it returns something. The end of an email is ".".
	// It is called without the lock, so it can take its time.
	Answer func(command, argument string) string

	certificate tls.Certificate
}

func NewMailServer(t *testing.T, security model.MailSecurity) *MailServer {
	t.Helper()
	m := &MailServer{Host: "127.0.0.1", Security: security}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	about := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, about, about, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	m.Roots = x509.NewCertPool()
	m.Roots.AddCert(signed)
	m.certificate = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m.Port = listener.Addr().(*net.TCPAddr).Port
	var open sync.WaitGroup
	open.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			open.Go(func() {
				defer conn.Close()
				stop := time.AfterFunc(time.Minute, func() { conn.Close() })
				defer stop.Stop()
				m.talk(conn)
			})
		}
	})
	t.Cleanup(func() { listener.Close(); open.Wait() })
	return m
}

// Settings is how a company names this server.
func (m *MailServer) Settings() model.MailServer {
	return model.MailServer{
		Server: m.Host, Port: m.Port, Security: m.Security, UserName: m.UserName, FromName: "Northside audits", FromAddress: "audits@northside.example",
	}
}

// Took returns the emails it has so far.
func (m *MailServer) Took() []Mail {
	m.Lock()
	defer m.Unlock()
	return append([]Mail(nil), m.Mails...)
}

func (m *MailServer) talk(conn net.Conn) {
	m.Lock()
	security, noEncryption, userName, password, extensions := m.Security, m.NoEncryption, m.UserName, m.Password, m.Extensions
	encryption := &tls.Config{Certificates: []tls.Certificate{m.certificate}}
	if m.OldTLS {
		encryption.MinVersion, encryption.MaxVersion = tls.VersionTLS10, tls.VersionTLS11
	}
	m.Unlock()

	encrypted := security == model.MailSecurityTLS
	if encrypted {
		conn = tls.Server(conn, encryption)
	}
	in := bufio.NewReader(conn)
	say := func(text string) { fmt.Fprint(conn, text+"\r\n") }
	hear := func() (string, bool) {
		text, err := in.ReadString('\n')
		return strings.TrimRight(text, "\r\n"), err == nil
	}
	signIn := func(given string) {
		m.Lock()
		m.SignIns = append(m.SignIns, given)
		m.Unlock()
	}
	say("220 mail.example ready")
	var mail Mail
	for {
		text, ok := hear()
		if !ok {
			return
		}
		command, argument, _ := strings.Cut(text, " ")
		command = strings.ToUpper(command)
		if command != "AUTH" {
			m.Lock()
			m.Said = append(m.Said, text)
			m.Unlock()
		}
		if command == "RCPT" || command == "MAIL" {
			argument, _, _ = strings.Cut(argument[strings.Index(argument, "<")+1:], ">")
		}
		if special := m.answer(command, argument); special == HangUp {
			return
		} else if special != "" {
			say(special)
			continue
		}
		switch command {
		case "EHLO", "HELO":
			offers := append([]string{"mail.example", "8BITMIME"}, extensions...)
			if security == model.MailSecurityStartTLS && !encrypted && !noEncryption {
				offers = append(offers, "STARTTLS")
			}
			if userName != "" {
				offers = append(offers, "AUTH PLAIN")
			}
			for i, offer := range offers {
				between := "-"
				if i == len(offers)-1 {
					between = " "
				}
				say("250" + between + offer)
			}
		case "STARTTLS":
			say("220 go on")
			conn, encrypted = tls.Server(conn, encryption), true
			in = bufio.NewReader(conn)
		case "AUTH":
			given, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(argument, "PLAIN "))
			signIn(string(given))
			if string(given) != "\x00"+userName+"\x00"+password {
				say("535 5.7.8 no " + string(given[1:]) + " " + argument)
				continue
			}
			say("235 welcome")
		case "MAIL":
			mail = Mail{From: argument}
			say("250 ok")
		case "RCPT":
			mail.To = append(mail.To, argument)
			say("250 ok")
		case "DATA":
			say("354 go on")
			data, err := textproto.NewReader(in).ReadDotBytes()
			if err != nil {
				return
			}
			mail.Data = string(data)
			special := m.answer(".", mail.Data)
			if special == "" || special == HangUp {
				m.Lock()
				m.Mails = append(m.Mails, mail)
				m.Unlock()
			}
			switch special {
			case "":
				say("250 taken")
			case HangUp:
				return
			default:
				say(special)
			}
		case "RSET", "NOOP":
			mail = Mail{}
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("502 what?")
		}
	}
}

func (m *MailServer) answer(command, argument string) string {
	m.Lock()
	answer := m.Answer
	m.Unlock()
	if answer == nil {
		return ""
	}
	return answer(command, argument)
}
