package pdf

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// idle is how long Chrome stays open with nothing to print.
const idle = time.Minute

// FindChrome returns the browser to print with: the one that is named, or else the installed one. It returns
// nothing when there is none.
func FindChrome(named string) string {
	paths := []string{named}
	if named == "" {
		paths = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "google-chrome", "google-chrome-stable", "chromium", "chromium-browser"}
	}
	for _, path := range paths {
		if found, err := exec.LookPath(path); err == nil {
			return found
		}
	}
	return ""
}

// Chrome prints pages of this app and nothing else. It starts with an empty profile of its own when there is
// something to print, prints one page at a time, and closes after a while with nothing to do.
type Chrome struct {
	path string
	// origin is the only address it may read from.
	origin *url.URL

	mu      sync.Mutex
	browser context.Context // nil while Chrome is closed
	remove  context.CancelFunc
	timer   *time.Timer
	closed  bool
}

func NewChrome(path string, origin *url.URL) *Chrome {
	return &Chrome{path: path, origin: origin}
}

// Print opens an address of the app, waits until the page says that it is ready, and returns it as a PDF. whole is
// false when the page says that photos are missing.
func (c *Chrome) Print(ctx context.Context, address string) (file []byte, whole bool, err error) {
	err = c.visit(ctx, address, func(tab context.Context, state string) error {
		whole = state == "ready"
		file, err = chromedp.Run(tab, chromedp.PrintToPDF(chromedp.PDFPreferCSSPageSize(), chromedp.PDFPrintBackground(), chromedp.PDFOutlineAndTagged()))
		return err
	})
	return file, whole, err
}

// Draw opens an address of the app in a window of a size and returns what is on the page as a PNG. Where nothing is, it
// is see-through.
func (c *Chrome) Draw(ctx context.Context, address string, width, height int) (picture []byte, err error) {
	// A nought would not be sent at all, and Chrome takes this little for one.
	seeThrough := emulation.SetDefaultBackgroundColorOverrideParams{Color: &cdp.RGBA{A: 0.001}}
	err = c.visit(ctx, address, func(tab context.Context, _ string) error {
		picture, err = chromedp.Run(tab, chromedp.CaptureScreenshot())
		return err
	}, chromedp.EmulateViewport(int64(width), int64(height)), func(ctx context.Context, tab *chromedp.Target) (chromedp.Void, error) {
		_, err := cdp.Call(ctx, tab, emulation.SetDefaultBackgroundColorOverride, seeThrough)
		return chromedp.Void{}, err
	})
	return picture, err
}

// visit opens an address in a tab that is closed after it, when it is its turn, and does something with the page once
// that is ready. first is done before the page opens.
func (c *Chrome) visit(ctx context.Context, address string, then func(tab context.Context, state string) error, first ...chromedp.Action[chromedp.Void]) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("the app is stopping")
	}
	if c.browser == nil {
		if err := c.open(ctx); err != nil {
			return err
		}
	}
	c.timer.Stop()
	if err := c.page(ctx, address, then, first); err != nil {
		c.close() // so that a Chrome in a bad state is not used again
		return err
	}
	c.timer.Reset(idle)
	return nil
}

// Close closes Chrome for good.
func (c *Chrome) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.close()
}

func (c *Chrome) open(ctx context.Context) error {
	running, quit := context.WithCancel(context.Background())
	allocator, remove := chromedp.NewExecAllocator(running, append(slices.Clone(chromedp.DefaultExecAllocatorOptions[:]),
		chromedp.ExecPath(c.path),
		// Our own environment can hold secrets, which Chrome has no use for.
		chromedp.NoInheritEnv,
		chromedp.Env("HOME="+os.Getenv("HOME"), "PATH="+os.Getenv("PATH"), "TMPDIR="+os.TempDir()),
		chromedp.Flag("disable-component-update", true),
		chromedp.Flag("host-resolver-rules", "MAP * ~NOTFOUND , EXCLUDE "+c.origin.Hostname()),
	)...)
	browser, _ := chromedp.NewContext(allocator)
	inTime := context.AfterFunc(ctx, quit) // a job whose time is over does not wait for Chrome to start
	err := chromedp.Do(browser)
	if !inTime() {
		err = errors.Join(ctx.Err(), err)
	}
	if err != nil {
		remove()
		return err
	}
	c.browser, c.remove = browser, remove
	c.timer = time.AfterFunc(idle, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.close()
	})
	return nil
}

func (c *Chrome) close() {
	if c.browser == nil {
		return
	}
	c.timer.Stop()
	ctx, cancel := context.WithTimeout(c.browser, 5*time.Second)
	defer cancel()
	chromedp.Cancel(ctx) // asks Chrome to quit, and stops it when that takes too long
	c.remove()           // waits for the process and removes its profile
	c.browser = nil
}

func (c *Chrome) page(ctx context.Context, address string, then func(tab context.Context, state string) error, first []chromedp.Action[chromedp.Void]) error {
	tab, closeTab := chromedp.NewContext(c.browser, chromedp.WithNewBrowserContext())
	defer closeTab()
	defer context.AfterFunc(ctx, closeTab)()

	requests := chromedp.Events(tab, fetch.RequestPaused)
	if _, err := chromedp.Call(tab, fetch.Enable, fetch.EnableParams{}); err != nil {
		return errors.Join(ctx.Err(), err)
	}
	go func() {
		for request, err := range requests {
			if err != nil {
				return
			}
			c.answer(tab, request)
		}
	}()

	if err := chromedp.Do(tab, append(first, chromedp.Navigate(address))...); err != nil {
		return errors.Join(ctx.Err(), err)
	}
	state, err := chromedp.Run(tab, chromedp.Poll[string](`document.documentElement.dataset.print`, chromedp.WithPollingInterval(50*time.Millisecond)))
	if err != nil {
		return errors.Join(ctx.Err(), err)
	}
	if state != "ready" && state != "gaps" {
		return errors.New("the page could not be shown")
	}
	return errors.Join(ctx.Err(), then(tab, state))
}

// answer lets a request through when it is for this app, and fails any other one.
func (c *Chrome) answer(tab context.Context, r fetch.EventRequestPaused) {
	address, err := url.Parse(r.Request.URL)
	if err == nil && ((address.Scheme == c.origin.Scheme && address.Host == c.origin.Host) || address.Scheme == "data" || address.Scheme == "blob") {
		chromedp.Call(tab, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: r.RequestID})
		return
	}
	chromedp.Call(tab, fetch.FailRequest, fetch.FailRequestParams{RequestID: r.RequestID, ErrorReason: network.ErrorReasonBlockedByClient})
}
