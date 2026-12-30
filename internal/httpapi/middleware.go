package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/google/uuid"

	"audit/internal/auth"
	"audit/internal/model"
)

type entryKey struct{}

// logEntry gathers what the log says about one request. Bodies, cookies, headers and query strings are left
// out on purpose: they can hold passwords and answers.
type logEntry struct {
	userID string
	err    error
}

func (e *logEntry) fail(err error) { e.err = errors.Join(e.err, err) }

func entry(r *http.Request) *logEntry {
	return r.Context().Value(entryKey{}).(*logEntry)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// begun is whether a part of the answer has gone out already.
func begun(w http.ResponseWriter) bool {
	for {
		if out, ok := w.(*statusWriter); ok {
			return out.status != 0
		}
		inner, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = inner.Unwrap()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// noticeProxy says once in the log that requests come through another server, and keeps it for Connections. What the
// header says is not believed or written down.
func (s *server) noticeProxy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Forwarded")+r.Header.Get("X-Forwarded-For")+r.Header.Get("X-Real-Ip") != "" && s.proxied.CompareAndSwap(false, true) {
			s.log.Warn("Requests come through another server, a proxy. Wrong passwords and wrong links are counted by its address, so for everybody together: too many by one person stop everybody from signing in for up to 15 minutes.")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) proxy(w http.ResponseWriter, _ *http.Request, _ auth.User) error {
	return writeJSON(w, http.StatusOK, model.Proxy{Seen: s.proxied.Load()})
}

// logged gives every response an id that the log has too, and answers a crash like any other error.
func (s *server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, id, e := time.Now(), uuid.NewString(), &logEntry{}
		out := &statusWriter{ResponseWriter: w}
		out.Header().Set("X-Request-Id", id)
		r = r.WithContext(context.WithValue(r.Context(), entryKey{}, e))
		defer func() {
			if crash := recover(); crash != nil {
				if crash != http.ErrAbortHandler {
					e.fail(fmt.Errorf("crash: %v\n%s", crash, debug.Stack()))
				}
				if out.status == 0 {
					s.fail(out, r, errUnexpected)
				} else {
					defer panic(http.ErrAbortHandler) // so that half an answer does not pass for a whole one
				}
			}
			attrs := []slog.Attr{
				slog.String("id", id), slog.String("method", r.Method), slog.String("path", r.URL.Path),
				slog.Int("status", out.status), slog.Duration("took", time.Since(start)),
			}
			if e.userID != "" {
				attrs = append(attrs, slog.String("user", e.userID))
			}
			level := slog.LevelInfo
			if e.err != nil {
				level = slog.LevelError
				attrs = append(attrs, slog.String("error", e.err.Error()))
			}
			s.log.LogAttrs(r.Context(), level, "request", attrs...)
		}()
		next.ServeHTTP(out, r)
	})
}

func secureHeaders(next http.Handler) http.Handler {
	const policy = "default-src 'self'; img-src 'self' blob: data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

// sameOrigin refuses a change that another site asked the browser to make.
func (s *server) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != s.origin {
			s.fail(w, r, refuse(http.StatusForbidden, "wrong_origin", "Open the app at "+s.origin+" and try again."))
			return
		}
		next.ServeHTTP(w, r)
	})
}
