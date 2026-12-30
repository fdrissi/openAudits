package testkit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The keys that an S3Server takes. They are made up and open nothing else.
const (
	S3KeyID  = "TEST-KEY-ID-NOT-REAL"
	S3Secret = "test-secret-key-that-is-not-real/+"
)

// S3Fault is what an S3Server does wrong. The zero value is nothing.
type S3Fault struct {
	// Status and Code answer with an error. Location goes with a redirect.
	Status         int
	Code, Location string
	// Silent takes the request and says nothing until the other side gives up.
	Silent bool
	// Cut ends an answer half way, after saying how long it would be.
	Cut bool
	// Drip sends or takes the file in small pieces, with this long between them.
	Drip time.Duration
	// Other answers with this instead of the file.
	Other []byte
}

// S3Server is a small storage on this computer with one bucket. It checks every signature. Change its fields
// between Lock and Unlock.
type S3Server struct {
	URL string

	sync.Mutex
	Bucket, Region string
	KeyID, Secret  string
	// Files is what it keeps, by key.
	Files map[string][]byte
	// Requests lists the method and the key of each request.
	Requests []string
	// Fault says what goes wrong with a request.
	Fault func(method, key string) S3Fault
}

// pieceOf is the size of the pieces of a slow line.
const pieceOf = 64 << 10

func NewS3Server(t *testing.T) *S3Server {
	t.Helper()
	s := &S3Server{Bucket: "audit-photos", Region: "eu-central-1", KeyID: S3KeyID, Secret: S3Secret, Files: map[string][]byte{}}
	server := httptest.NewUnstartedServer(s)
	// Little waits here unseen, so that a slow server is slow for the other side as well.
	server.Config.ConnContext = func(ctx context.Context, conn net.Conn) context.Context {
		conn.(*net.TCPConn).SetReadBuffer(pieceOf)
		return ctx
	}
	server.Start()
	s.URL = server.URL
	t.Cleanup(server.Close)
	return s
}

// Keys returns the keys of the files it has.
func (s *S3Server) Keys() []string {
	s.Lock()
	defer s.Unlock()
	return slices.Sorted(maps.Keys(s.Files))
}

// Break sets what goes wrong from now on. Nil is nothing.
func (s *S3Server) Break(fault func(method, key string) S3Fault) {
	s.Lock()
	defer s.Unlock()
	s.Fault = fault
}

func (s *S3Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	bucket, region, keyID, secret, broken := s.Bucket, s.Region, s.KeyID, s.Secret, s.Fault
	s.Unlock()
	// Everything an error says holds the secret and the signature, as a careless provider might.
	refuse := func(status int, code string) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			fmt.Fprintf(w, `<?xml version="1.0"?><Error><Code>%s</Code><Message>%s %s</Message></Error>`, code, secret, r.Header.Get("Authorization"))
		}
	}
	inBucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	s.Lock()
	s.Requests = append(s.Requests, r.Method+" "+key)
	s.Unlock()

	var fault S3Fault
	if broken != nil {
		fault = broken(r.Method, key)
	}
	if fault.Silent {
		io.Copy(io.Discard, r.Body) // only after that the server notices that the other side is gone
		<-r.Context().Done()
		return
	}
	if fault.Status != 0 {
		if fault.Location != "" {
			w.Header().Set("Location", fault.Location)
		}
		refuse(fault.Status, fault.Code)
		return
	}

	// The body is read before anything is refused, as it is for a real provider with a small file.
	var body []byte
	if r.Method == http.MethodPut {
		var err error
		if body, err = read(r.Body, fault.Drip); err != nil {
			return
		}
		if r.ContentLength != int64(len(body)) {
			refuse(http.StatusLengthRequired, "MissingContentLength")
			return
		}
	}
	if status, code := s3Signed(r, body, region, keyID, secret); code != "" {
		refuse(status, code)
		return
	}
	if inBucket != bucket {
		refuse(http.StatusNotFound, "NoSuchBucket")
		return
	}

	s.Lock()
	file, found := s.Files[key]
	switch r.Method {
	case http.MethodPut:
		s.Files[key] = body
	case http.MethodDelete:
		delete(s.Files, key)
	}
	s.Unlock()
	switch r.Method {
	case http.MethodPut:
		w.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet, http.MethodHead:
		if !found {
			refuse(http.StatusNotFound, "NoSuchKey")
			return
		}
		if fault.Other != nil {
			file = fault.Other
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(file)))
		if r.Method == http.MethodHead {
			return
		}
		if fault.Cut {
			w.Write(file[:len(file)/2])
			return // the server closes the connection, because it promised more
		}
		for piece := range slices.Chunk(file, pieceOf) {
			w.Write(piece)
			if fault.Drip > 0 {
				w.(http.Flusher).Flush()
				time.Sleep(fault.Drip)
			}
		}
	default:
		refuse(http.StatusMethodNotAllowed, "MethodNotAllowed")
	}
}

func read(from io.Reader, drip time.Duration) ([]byte, error) {
	if drip == 0 {
		return io.ReadAll(from)
	}
	var all []byte
	piece := make([]byte, pieceOf)
	for {
		n, err := io.ReadFull(from, piece)
		all = append(all, piece[:n]...)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return all, nil
		}
		if err != nil {
			return nil, err
		}
		time.Sleep(drip)
	}
}

// s3Signed checks a signature the way the documentation of "AWS Signature Version 4" describes it, on its own and
// not with the client's code. It returns no code when the signature is right.
func s3Signed(r *http.Request, body []byte, region, keyID, secret string) (int, string) {
	given := map[string]string{}
	head, ok := strings.CutPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ")
	for part := range strings.SplitSeq(head, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		given[name] = value
	}
	scope := strings.Split(given["Credential"], "/")
	if !ok || len(scope) != 5 || scope[3] != "s3" || scope[4] != "aws4_request" {
		return http.StatusForbidden, "AccessDenied"
	}
	if scope[0] != keyID {
		return http.StatusForbidden, "InvalidAccessKeyId"
	}
	if scope[2] != region {
		return http.StatusBadRequest, "AuthorizationHeaderMalformed"
	}
	hash := func(text []byte) string { sum := sha256.Sum256(text); return hex.EncodeToString(sum[:]) }
	content := r.Header.Get("X-Amz-Content-Sha256")
	if content != "UNSIGNED-PAYLOAD" && content != hash(body) {
		return http.StatusBadRequest, "XAmzContentSHA256Mismatch"
	}
	var lines strings.Builder
	for name := range strings.SplitSeq(given["SignedHeaders"], ";") {
		value := strings.Join(r.Header.Values(name), ",")
		switch name {
		case "host":
			value = r.Host
		case "content-length":
			value = strconv.FormatInt(r.ContentLength, 10)
		}
		lines.WriteString(name + ":" + strings.TrimSpace(value) + "\n")
	}
	query, _ := url.ParseQuery(r.URL.RawQuery)
	request := strings.Join([]string{r.Method, r.URL.EscapedPath(), query.Encode(), lines.String(), given["SignedHeaders"], content}, "\n")
	at := r.Header.Get("X-Amz-Date")
	text := strings.Join([]string{"AWS4-HMAC-SHA256", at, strings.Join(scope[1:], "/"), hash([]byte(request))}, "\n")
	sign := func(key []byte, text string) []byte {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(text))
		return mac.Sum(nil)
	}
	key := []byte("AWS4" + secret)
	for _, part := range scope[1:] {
		key = sign(key, part)
	}
	if hex.EncodeToString(sign(key, text)) != given["Signature"] {
		return http.StatusForbidden, "SignatureDoesNotMatch"
	}
	return 0, ""
}
