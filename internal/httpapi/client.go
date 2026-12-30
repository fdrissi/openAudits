package httpapi

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

type clientFile struct {
	body, zipped []byte
	kind, cache  string
}

// client serves the built web client from memory. Text is compressed once, at the start.
type client map[string]clientFile

func newClient(files fs.FS) (client, error) {
	c := client{}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		file := clientFile{body: body, kind: mime.TypeByExtension(path.Ext(name)), cache: "no-cache"}
		if path.Ext(name) == ".webmanifest" {
			file.kind = "application/manifest+json" // not every computer knows it
		}
		if strings.HasPrefix(name, "assets/") {
			// Vite puts a hash of the content in these names, so a name never changes its content.
			file.cache = "public, max-age=31536000, immutable"
		}
		if path.Ext(name) == ".html" {
			file.cache = "no-store"
		}
		switch path.Ext(name) {
		case ".html", ".js", ".css", ".svg", ".json", ".webmanifest":
			if file.zipped, err = zip(body); err != nil {
				return err
			}
		}
		c["/"+name] = file
		return nil
	})
	return c, err
}

func zip(body []byte) ([]byte, error) {
	var out bytes.Buffer
	w, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(body); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (c client) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "This address can only be read.", http.StatusMethodNotAllowed)
		return
	}
	file, ok := c[r.URL.Path]
	if !ok && path.Ext(r.URL.Path) != "" {
		// A file of another version, perhaps. The page in its place would be kept as if it were that file.
		http.Error(w, "There is no file at this address.", http.StatusNotFound)
		return
	}
	if !ok {
		// The client works out what to show for its own addresses. A link that works without signing in opens a small
		// page of its own.
		page := "/index.html"
		for _, own := range []string{"/fix", "/approve"} {
			if r.URL.Path == own || strings.HasPrefix(r.URL.Path, own+"/") {
				page = own + ".html"
				w.Header().Set("Referrer-Policy", "no-referrer")
			}
		}
		file, ok = c[page]
	}
	if !ok {
		http.Error(w, "The web client is not built. Run make build, or make dev and open the address it prints.", http.StatusNotFound)
		return
	}
	h, body := w.Header(), file.body
	h.Set("Content-Type", file.kind)
	h.Set("Cache-Control", file.cache)
	if file.zipped != nil {
		h.Set("Vary", "Accept-Encoding")
		if takesGzip(r) {
			h.Set("Content-Encoding", "gzip")
			body = file.zipped
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodGet {
		w.Write(body) // fails only when the person has left
	}
}
