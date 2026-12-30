package httpapi

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

// worthZipping is the size from which on compressing saves a packet.
const worthZipping = 1 << 10

func takesGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

// zipped compresses the JSON and CSV answers for a client that takes gzip. Photos, PDFs and Excel files are
// compressed already.
func zipped(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := &zipWriter{ResponseWriter: w, wanted: takesGzip(r)}
		next.ServeHTTP(out, r)
		if out.zip != nil {
			out.zip.Close() // fails only when the person has left
		}
	})
}

type zipWriter struct {
	http.ResponseWriter
	wanted, begun bool
	zip           *gzip.Writer
}

func (w *zipWriter) WriteHeader(status int) {
	if !w.begun {
		w.begun = true
		h := w.Header()
		kind, _, _ := strings.Cut(h.Get("Content-Type"), ";")
		if kind == "application/json" || kind == "text/csv" {
			h.Add("Vary", "Accept-Encoding")
			// One without a length is put together while it goes out, because it can be long.
			size, err := strconv.Atoi(h.Get("Content-Length"))
			if w.wanted && (err != nil || size >= worthZipping) {
				h.Set("Content-Encoding", "gzip")
				h.Del("Content-Length")
				w.zip = gzip.NewWriter(w.ResponseWriter)
			}
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *zipWriter) Write(b []byte) (int, error) {
	if !w.begun {
		w.WriteHeader(http.StatusOK)
	}
	if w.zip != nil {
		return w.zip.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *zipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
