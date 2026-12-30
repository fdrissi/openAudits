package pdf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"audit/internal/model"
)

func TestTokens(t *testing.T) {
	now := time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC)
	store := tokens{now: func() time.Time { return now }, grants: map[[sha256.Size]byte]grant{}}

	token := store.add("company", "audit", false)
	if company, ok := store.take(token, "audit", false); !ok || company != "company" {
		t.Error("a new token does not work")
	}
	if _, ok := store.take(token, "audit", false); ok {
		t.Error("a token works twice")
	}

	token = store.add("company", "audit", false)
	if _, ok := store.take(token, "another audit", false); ok {
		t.Error("a token works for another audit")
	}
	if _, ok := store.take(token, "audit", false); ok {
		t.Error("a token works after it was tried on another audit")
	}

	token = store.add("company", "audit", false)
	now = now.Add(2 * time.Minute)
	if _, ok := store.take(token, "audit", false); ok {
		t.Error("a token works after 2 minutes")
	}
	store.add("company", "late", false)
	now = now.Add(2*time.Minute - time.Second)
	fresh := store.add("company", "audit", false)
	if _, ok := store.take(fresh, "audit", false); !ok || len(store.grants) != 1 {
		t.Errorf("%d tokens are kept", len(store.grants))
	}
	// The one for the photos works as long as the page needs it, and for nothing else.
	photos := store.add("company", "audit", true)
	for range 3 {
		if company, ok := store.take(photos, "audit", true); !ok || company != "company" {
			t.Error("a token for photos does not work every time")
		}
	}
	if _, ok := store.take(photos, "another audit", true); ok {
		t.Error("a token for photos works for another audit")
	}
	if _, ok := store.take(photos, "audit", false); ok {
		t.Error("a token for photos gives the report")
	}
	if _, ok := store.take(store.add("company", "audit", false), "audit", true); ok {
		t.Error("a token for the report gives photos")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := store.take(photos, "audit", true); ok {
		t.Error("a token for photos works after 2 minutes")
	}
	for _, wrong := range []string{"", "nonsense"} {
		if _, ok := store.take(wrong, "audit", false); ok {
			t.Errorf("the token %q works", wrong)
		}
	}
}

func TestFileName(t *testing.T) {
	for _, c := range []struct{ checklist, site, want string }{
		{"Food safety", "Harbour Street", "Food safety, Harbour Street, 2027-01-12.pdf"},
		{"../../etc/passwd", `C:\CON<>|?*"`, "etc passwd, C CON, 2027-01-12.pdf"},
		{"Hygiène №1\r\nX-Evil: 1", "Île\u202e fdp.exe", "Hygiène 1 X-Evil 1, Île fdp exe, 2027-01-12.pdf"},
		{strings.Repeat("é", 200), "S", strings.Repeat("é", 60) + ", S, 2027-01-12.pdf"},
	} {
		if got := fileName(model.AuditReport{ChecklistName: c.checklist, Site: model.Site{Name: c.site}, Date: "2027-01-12"}); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// chrome returns the installed browser, which may read from server only.
func chrome(t *testing.T, server *httptest.Server) *Chrome {
	t.Helper()
	path := FindChrome("")
	if path == "" {
		t.Skip("Google Chrome is not installed, so nothing can be printed here")
	}
	origin, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := NewChrome(path, origin)
	t.Cleanup(c.Close)
	return c
}

func TestPrint(t *testing.T) {
	var foreign, own atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { foreign.Add(1) }))
	defer elsewhere.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" && len(r.Cookies()) > 0 {
			t.Error("Chrome kept a cookie from the page before")
		}
		w.Header().Set("Content-Type", "text/html")
		http.SetCookie(w, &http.Cookie{Name: "left", Value: "behind"})
		switch r.URL.Path {
		case "/own.png":
			own.Add(1)
		case "/failed":
			fmt.Fprint(w, `<html data-print="failed">`)
		case "/gaps":
			fmt.Fprint(w, `<!doctype html><html data-print="gaps"><p>A page</p>`)
		case "/away":
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		case "/page":
			fmt.Fprintf(w, `<!doctype html><p>A page</p><img src="/own.png"><img src="%[1]s/a.png"><iframe src="%[1]s/b"></iframe><script>
				Promise.allSettled([fetch('%[1]s/c', {mode: 'no-cors'}), fetch('https://example.com/', {mode: 'no-cors'})])
					.then((all) => { document.documentElement.dataset.print = all.every((one) => one.status === 'rejected') ? 'ready' : 'leak' })</script>`, elsewhere.URL)
		}
	}))
	defer server.Close()

	c := chrome(t, server)
	for _, path := range []string{"/page", "/page", "/gaps"} {
		file, whole, err := c.Print(t.Context(), server.URL+path)
		if err != nil {
			t.Fatal(err)
		}
		if whole != (path == "/page") {
			t.Errorf("%s is whole: %t", path, whole)
		}
		if !bytes.HasPrefix(file, []byte("%PDF-")) {
			t.Errorf("got %d bytes that are not a PDF", len(file))
		}
	}
	if own.Load() == 0 || foreign.Load() != 0 {
		t.Errorf("%d requests to the app, %d to another address", own.Load(), foreign.Load())
	}
	for _, path := range []string{"/failed", "/away"} {
		if _, _, err := c.Print(t.Context(), server.URL+path); err == nil {
			t.Errorf("%s was printed", path)
		}
	}
	if foreign.Load() != 0 {
		t.Error("a redirect took Chrome to another address")
	}
	// A page that never gets ready ends with the time that the job has.
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, _, err := c.Print(ctx, server.URL+"/never"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a page that never gets ready: %v", err)
	}
	// It also says so when the time is over before Chrome is open, and before it has a page.
	over, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	c.Close()
	c = chrome(t, server)
	for _, state := range []string{"closed", "open"} {
		if _, _, err := c.Print(over, server.URL+"/gaps"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("no time left with Chrome %s: %v", state, err)
		}
		if _, _, err := c.Print(t.Context(), server.URL+"/gaps"); err != nil {
			t.Errorf("after that, with Chrome %s: %v", state, err)
		}
	}
}

func TestDraw(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html data-print="ready"><style>body { margin: 0 } div { position: absolute; inset: 0 50% 50% 0; background: #C2410C }</style><div></div>`)
	}))
	defer server.Close()
	c := chrome(t, server)
	// Larger than any screen, and a small one after it.
	for _, size := range []image.Point{{4000, 3000}, {40, 30}} {
		file, err := c.Draw(t.Context(), server.URL, size.X, size.Y)
		if err != nil {
			t.Fatal(err)
		}
		picture, err := png.Decode(bytes.NewReader(file))
		if err != nil {
			t.Fatal(err)
		}
		if picture.Bounds().Size() != size {
			t.Fatalf("a picture of %v is %v", size, picture.Bounds().Size())
		}
		drawn, empty := color.NRGBAModel.Convert(picture.At(size.X/4, size.Y/4)), color.NRGBAModel.Convert(picture.At(size.X*3/4, size.Y*3/4))
		if drawn != (color.NRGBA{0xC2, 0x41, 0x0C, 0xFF}) || empty != (color.NRGBA{}) {
			t.Errorf("at %v it is %v where something is and %v where nothing is", size, drawn, empty)
		}
	}
	// It prints after that as before.
	if file, _, err := c.Print(t.Context(), server.URL); err != nil || !bytes.HasPrefix(file, []byte("%PDF-")) {
		t.Errorf("printing after drawing gives %d bytes and %v", len(file), err)
	}
}

func TestCloseLeavesNoChrome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html data-print="ready"><p>A page</p>`)
	}))
	defer server.Close()
	c := chrome(t, server)
	if _, _, err := c.Print(t.Context(), server.URL); err != nil {
		t.Fatal(err)
	}
	process := chromedp.FromContext(c.browser).Browser.Process()
	if err := process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("Chrome is not running after printing: %v", err)
	}
	c.Close()
	if err := process.Signal(syscall.Signal(0)); err == nil {
		t.Error("Chrome is still running")
	}
	if _, _, err := c.Print(t.Context(), server.URL); err == nil {
		t.Error("Chrome was opened again after closing")
	}
}
