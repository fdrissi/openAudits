package storage

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type answers func(r *http.Request) *http.Response

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) { return a(r), nil }

// What goes out for each way a provider wants to be asked. Nothing leaves: something stands in for the line.
func TestAddresses(t *testing.T) {
	var asked *http.Request
	before := secure
	secure = &http.Client{Transport: answers(func(r *http.Request) *http.Response {
		asked = r
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
	})}
	t.Cleanup(func() { secure = before })
	for want, o := range map[string]S3Options{
		"https://audit-photos.s3.eu-central-1.amazonaws.com/files/ab/x.jpg":      {Endpoint: "https://s3.eu-central-1.amazonaws.com", Region: "eu-central-1"},
		"https://audit-photos.s3.us-east-005.backblazeb2.com/a/b/files/ab/x.jpg": {Endpoint: "https://s3.us-east-005.backblazeb2.com", Region: "us-east-005", Folder: "a/b"},
		"https://audit-photos.0a1b.r2.cloudflarestorage.com/files/ab/x.jpg":      {Endpoint: "https://0a1b.r2.cloudflarestorage.com", Region: "auto"},
		"https://audit-photos.0a1b.eu.r2.cloudflarestorage.com/files/ab/x.jpg":   {Endpoint: "https://0a1b.eu.r2.cloudflarestorage.com", Region: "auto"},
		"https://audit-photos.fra1.digitaloceanspaces.com/files/ab/x.jpg":        {Endpoint: "https://fra1.digitaloceanspaces.com", Region: "us-east-1"},
		"https://s3.eu-central-2.wasabisys.com/audit-photos/files/ab/x.jpg":      {Endpoint: "https://s3.eu-central-2.wasabisys.com", Region: "eu-central-2", PathStyle: true},
		"https://photos.example.com:9000/audit-photos/files/ab/x.jpg":            {Endpoint: "https://photos.example.com:9000", Region: "us-east-1", PathStyle: true},
	} {
		o.Bucket, o.KeyID, o.Secret = "audit-photos", "TEST-KEY-ID-NOT-REAL", "test-secret-key-that-is-not-real"
		if err := NewS3(o).Put(t.Context(), "files/ab/x.jpg", strings.NewReader("a photo"), 7, "image/jpeg"); err != nil {
			t.Fatal(err)
		}
		address := asked.URL.Scheme + "://" + asked.URL.Host + asked.URL.Path
		if address != want || asked.Method != http.MethodPut || asked.ContentLength != 7 || asked.Header.Get("Content-Type") != "image/jpeg" {
			t.Errorf("%s %s with %d bytes, want %s", asked.Method, address, asked.ContentLength, want)
		}
		if scope := asked.Header.Get("Authorization"); !strings.Contains(scope, "/"+o.Region+"/s3/aws4_request") {
			t.Errorf("%s: signed for %s", want, scope)
		}
		for name := range asked.Header {
			if strings.HasPrefix(name, "X-Amz-Checksum") || name == "X-Amz-Sdk-Checksum-Algorithm" || name == "Content-Encoding" || name == "X-Amz-Trailer" {
				t.Errorf("%s: %s goes along, which not every provider knows", want, name)
			}
		}
	}
}
