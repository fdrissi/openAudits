// Package httpapi answers the browser: the JSON API under /api and the built client for the rest.
package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/checklists"
	"audit/internal/db"
	"audit/internal/downloads"
	"audit/internal/files"
	"audit/internal/jobs"
	"audit/internal/mail"
	"audit/internal/messages"
	"audit/internal/pdf"
	"audit/internal/photos"
	"audit/internal/results"
	"audit/internal/schedule"
	"audit/internal/setup"
	"audit/internal/storages"
)

type server struct {
	db         *db.DB
	auth       *auth.Service
	audits     *audits.Service
	actions    *actions.Service
	files      *files.Service
	storages   *storages.Service
	reports    *pdf.Reports
	downloads  *downloads.Service
	mail       *mail.Service
	setup      *setup.Service
	checklists *checklists.Service
	schedule   *schedule.Service
	messages   *messages.Service
	results    *results.Service
	photos     *photos.Service
	queue      *jobs.Queue
	log        *slog.Logger
	now        func() time.Time
	origin     string
	secure     bool
	// proxied is whether a request since the start came through another server.
	proxied atomic.Bool
}

type Options struct {
	DB         *db.DB
	Auth       *auth.Service
	Audits     *audits.Service
	Actions    *actions.Service
	Files      *files.Service
	Storages   *storages.Service
	Reports    *pdf.Reports
	Downloads  *downloads.Service
	Mail       *mail.Service
	SetUp      *setup.Service
	Checklists *checklists.Service
	Schedule   *schedule.Service
	Messages   *messages.Service
	Results    *results.Service
	Photos     *photos.Service
	Queue      *jobs.Queue
	Log        *slog.Logger
	Now        func() time.Time
	// Origin is the address people open the app at, such as https://audits.example.com.
	Origin string
	// Secure keeps the cookie to https.
	Secure bool
	// Client is the built web client.
	Client fs.FS
}

// New returns the whole app as one handler.
func New(o Options) (http.Handler, error) {
	s := &server{
		db: o.DB, auth: o.Auth, audits: o.Audits, actions: o.Actions, files: o.Files, storages: o.Storages, reports: o.Reports, downloads: o.Downloads, mail: o.Mail, setup: o.SetUp, checklists: o.Checklists, schedule: o.Schedule, messages: o.Messages, results: o.Results, photos: o.Photos, queue: o.Queue,
		log: o.Log, now: o.Now, origin: o.Origin, secure: o.Secure,
	}
	client, err := newClient(o.Client)
	if err != nil {
		return nil, err
	}

	api := http.NewServeMux()
	for _, route := range s.routes() {
		api.Handle(route.pattern, route.guarded)
	}
	api.Handle("/api/", s.handle(func(http.ResponseWriter, *http.Request) error { return errNotFound }))

	root := http.NewServeMux()
	root.Handle("/api/", zipped(s.sameOrigin(api)))
	root.Handle("/", client)
	return s.logged(s.noticeProxy(secureHeaders(root))), nil
}

func (s *server) health(w http.ResponseWriter, r *http.Request) error {
	if err := s.db.Read.PingContext(r.Context()); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
