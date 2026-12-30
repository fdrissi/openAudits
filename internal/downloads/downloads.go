// Package downloads makes the files that nobody should wait for: a zip with the PDFs of several reports or with
// photos, and an export that is too large to send at once. A file is only for the person who asked, for one day.
package downloads

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/pdf"
	"audit/internal/photos"
	"audit/internal/sheets"
)

const (
	pdfsJob   = "download-pdfs"
	photosJob = "download-photos"
	exportJob = "download-export"
	goneJob   = "download-gone"

	// Life is how long a file is there.
	Life = 24 * time.Hour
	// longest is how long the making of one may take: 200 PDFs with many photos, on a slow computer.
	longest = 2 * time.Hour
	// maxFailures is after how many tries a person is told that it does not work.
	maxFailures = 3
	// AtOnce is how many rows an export can have that somebody waits for. A longer one is made by a job.
	AtOnce = 5000
	// MaxRows is how many rows fit on a sheet in Excel, with the headings.
	MaxRows = 1_048_575

	// LessAccess is what somebody is told about a file that they could open before.
	LessAccess = "What you may see changed since this file was made. Make it again."
)

var (
	ErrNotFound = errors.New("there is no such file")
	// ErrBusy means that the last one of this kind is still being made.
	ErrBusy = errors.New("one file of this kind at a time")
	// ErrLessAccess means that the person may see less, or something else, since the file was made.
	ErrLessAccess = errors.New("the access of this person changed since")
	ErrTooMany    = errors.New("too many reports or photos for one file")
	ErrTooLong    = errors.New("too many rows for one file")
	ErrNothing    = errors.New("there is nothing to put in the file")

	// errStopped is for one that somebody took back while it was being made.
	errStopped = errors.New("the file is not wanted any more")
)

type payload struct {
	ID string `json:"id"`
}

type Service struct {
	db     *db.DB
	audits *audits.Service
	pdfs   *pdf.Reports
	photos *photos.Service
	log    *slog.Logger
	dir    string
	now    func() time.Time
}

type Options struct {
	DB     *db.DB
	Audits *audits.Service
	PDFs   *pdf.Reports
	Photos *photos.Service
	Queue  *jobs.Queue
	Log    *slog.Logger
	// Dir is where the files are. Nothing else is in it.
	Dir string
	Now func() time.Time
}

// New also puts the making and the deleting in the queue's hands. What was left half done when the app stopped goes now.
func New(o Options) (*Service, error) {
	s := &Service{db: o.DB, audits: o.Audits, pdfs: o.PDFs, photos: o.Photos, log: o.Log, dir: o.Dir, now: o.Now}
	halves, err := filepath.Glob(filepath.Join(o.Dir, "making-*"))
	if err != nil {
		return nil, err
	}
	for _, path := range halves {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	o.Queue.HandleFor(pdfsJob, longest, s.job)
	o.Queue.HandleFor(photosJob, longest, s.job)
	o.Queue.HandleFor(exportJob, longest, s.job)
	o.Queue.Handle(goneJob, s.gone)
	o.Audits.OnDelete(s.withdraw)
	return s, nil
}

// Rows is how many rows an export has at most.
func Rows(size model.ExportSize, what model.ExportWhat) int {
	if what == model.ExportWhatAnswers {
		return size.Answers
	}
	return size.Audits
}

func jobOf(kind model.DownloadKind) string {
	switch kind {
	case model.DownloadKindPDFs:
		return pdfsJob
	case model.DownloadKindPhotos:
		return photosJob
	}
	return exportJob
}

func jobKey(id string) string  { return "download:" + id }
func goneKey(id string) string { return goneJob + ":" + id }

const columns = `id, kind, coalesce(json_extract(request, '$.what'), ''), status, total, done, left_out, problem, name, size, coalesce(until, ''), created_at`

// scan reads the columns, and what was asked for after them into more.
func scan(row interface{ Scan(...any) error }, more ...any) (model.Download, error) {
	var d model.Download
	var left string
	if err := row.Scan(append([]any{&d.ID, &d.Kind, &d.What, &d.Status, &d.Total, &d.Done, &left, &d.Problem, &d.Name, &d.Size, &d.Until, &d.CreatedAt}, more...)...); err != nil {
		return d, err
	}
	return d, json.Unmarshal([]byte(left), &d.LeftOut)
}

// Ask queues a file. The same id again gives back the one that is there.
func (s *Service) Ask(ctx context.Context, who access.Person, id string, in model.DownloadRequest) (model.Download, error) {
	var out model.Download
	if !audits.ValidID(id) {
		return out, ErrNotFound
	}
	in.IDs = slices.DeleteFunc(slices.Clone(in.IDs), twice())
	total := len(in.IDs)
	if in.Kind == model.DownloadKindExport {
		size, err := s.audits.ExportSize(ctx, who, *in.Filter)
		if err != nil {
			return out, err
		}
		if Rows(size, in.What) > MaxRows {
			return out, ErrTooLong
		}
		total = size.Audits
	} else if total > audits.MaxTogether {
		return out, ErrTooMany
	}
	if total == 0 {
		return out, ErrNothing
	}
	request, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	err = access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT user_id FROM downloads WHERE id = ?`, id).Scan(&owner)
		if err == nil && owner != who.ID {
			return ErrNotFound
		}
		if errors.Is(err, sql.ErrNoRows) {
			var busy bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM downloads WHERE user_id = ? AND kind = ? AND status = 'waiting')`, who.ID, in.Kind).Scan(&busy); err != nil {
				return err
			}
			if busy {
				return ErrBusy
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO downloads (id, company_id, user_id, kind, request, total, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, who.CompanyID, who.ID, in.Kind, string(request), total, db.Time(s.now())); err != nil {
				return err
			}
			err = jobs.Add(ctx, tx, jobOf(in.Kind), jobKey(id), payload{id}, s.now())
		}
		if err != nil {
			return err
		}
		out, err = scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM downloads WHERE id = ?`, id))
		return err
	})
	return out, err
}

// twice says of each id whether it came before.
func twice() func(string) bool {
	seen := map[string]bool{}
	return func(id string) bool {
		again := seen[id]
		seen[id] = true
		return again
	}
}

// List returns the files of a person, newest first. One that they may not open any more counts as failed.
func (s *Service) List(ctx context.Context, who access.Person) ([]model.Download, error) {
	rows, err := s.db.Read.QueryContext(ctx, `SELECT `+columns+`, status = 'ready' AND access <> (SELECT `+access.Column+` FROM users u WHERE u.id = user_id) FROM downloads WHERE user_id = ? AND (until IS NULL OR until > ?) ORDER BY created_at DESC, id DESC`, who.ID, db.Time(s.now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []model.Download{}
	for rows.Next() {
		var less bool
		d, err := scan(rows, &less)
		if err != nil {
			return nil, err
		}
		if less {
			d.Status, d.Problem = model.DownloadStatusFailed, LessAccess
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// Open returns a file that is ready and its name.
func (s *Service) Open(ctx context.Context, who access.Person, id string) (*os.File, string, error) {
	var name, then, now string
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT d.name, d.access, `+access.Column+` FROM downloads d JOIN users u ON u.id = d.user_id WHERE d.id = ? AND d.user_id = ? AND d.status = 'ready' AND d.until > ?`, id, who.ID, db.Time(s.now())).
		Scan(&name, &then, &now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if then != now {
		return nil, "", ErrLessAccess
	}
	file, err := os.Open(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", ErrNotFound
	}
	return file, name, err
}

// Remove takes one off the list. One that is being made stops soon after.
func (s *Service) Remove(ctx context.Context, who access.Person, id string) error {
	return access.Tx(ctx, s.db, who, nil, func(tx *sql.Tx, who access.Person) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM downloads WHERE id = ? AND user_id = ?`, id, who.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return err // a second time it is gone already
		}
		if _, err := jobs.Cancel(ctx, tx, jobKey(id)); err != nil {
			return err
		}
		return s.goes(ctx, tx, id, s.now())
	})
}

// goes has the file deleted at a time that may be earlier than the one before.
func (s *Service) goes(ctx context.Context, tx *sql.Tx, id string, at time.Time) error {
	if err := jobs.Add(ctx, tx, goneJob, goneKey(id), payload{id}, at); err != nil {
		return err
	}
	return jobs.Hurry(ctx, tx, goneKey(id), at)
}

func (s *Service) path(id string) string { return filepath.Join(s.dir, id) }

// gone is the job that deletes a file. The row of one that failed stays for its day, so that the person sees why.
func (s *Service) gone(ctx context.Context, body []byte) error {
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return err
	}
	if !audits.ValidID(p.ID) {
		return ErrNotFound
	}
	if err := os.Remove(s.path(p.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var until string
	err := s.db.Read.QueryRowContext(ctx, `SELECT until FROM downloads WHERE id = ? AND status = 'failed' AND until > ?`, p.ID, db.Time(s.now())).Scan(&until)
	if err == nil {
		at, err := db.ParseTime(until)
		if err != nil {
			return err
		}
		return jobs.Again{At: at}
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = s.db.Write.ExecContext(ctx, `DELETE FROM downloads WHERE id = ? AND status <> 'waiting'`, p.ID)
	return err
}

// withdraw ends the files that can have an audit in them that is being deleted for good.
func (s *Service) withdraw(ctx context.Context, tx *sql.Tx, companyID, auditID string) error {
	rows, err := tx.QueryContext(ctx,
		`UPDATE downloads SET status = 'failed', problem = 'A report in this file was deleted for good since. Make the file again.', size = 0
		 WHERE company_id = ?1 AND status = 'ready' AND CASE kind
		   WHEN 'export' THEN 1
		   WHEN 'pdfs' THEN ?2 IN (SELECT value FROM json_each(request, '$.ids'))
		   ELSE EXISTS (SELECT 1 FROM json_each(request, '$.ids') j JOIN files f ON f.id = j.value WHERE f.audit_id = ?2) END
		 RETURNING id`, companyID, auditID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.goes(ctx, tx, id, s.now()); err != nil {
			return err
		}
	}
	return nil
}

// job makes one file.
func (s *Service) job(ctx context.Context, body []byte) error {
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return err
	}
	err := s.make(ctx, p.ID)
	if err == nil || errors.Is(err, errStopped) {
		return nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return err // the app is stopping, and begins this one again after the next start
	}
	_, failures, _, stateErr := jobs.State(ctx, s.db.Read, jobKey(p.ID))
	if stateErr != nil || failures < maxFailures-1 {
		return errors.Join(err, stateErr)
	}
	s.log.Error("download", "id", p.ID, "error", err)
	return s.fail(context.WithoutCancel(ctx), p.ID, "The file could not be made. Try it again later.", nil)
}

func (s *Service) make(ctx context.Context, id string) error {
	var request, asOf, zone string
	who := access.Person{}
	err := s.db.Read.QueryRowContext(ctx, `SELECT d.company_id, d.user_id, u.time_zone, d.request, `+access.Column+` FROM downloads d JOIN users u ON u.id = d.user_id WHERE d.id = ? AND d.status = 'waiting'`, id).
		Scan(&who.CompanyID, &who.ID, &zone, &request, &asOf)
	if errors.Is(err, sql.ErrNoRows) {
		return errStopped
	}
	if err != nil {
		return err
	}
	var in model.DownloadRequest
	if err := json.Unmarshal([]byte(request), &in); err != nil {
		return err
	}
	of := s.reports()
	if in.Kind == model.DownloadKindPhotos {
		of = s.pictures()
	}
	// What they may do can have changed since they asked.
	who, err = access.Now(ctx, s.db.Read, who)
	if errors.Is(err, access.ErrDisabled) {
		return s.fail(ctx, id, "You may not see these "+of.these+" any more.", nil)
	}
	if err != nil {
		return err
	}

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(s.dir, "making-*") // only for this user
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // it is gone from here once it is in its place
	defer file.Close()
	began := s.now()
	day := " " + began.In(companies.ZoneOf(zone, time.UTC)).Format(time.DateOnly)
	name, left := "Reports"+day, []model.LeftOut{}
	if in.Kind != model.DownloadKindExport {
		if left, err = s.zip(ctx, id, who, in.IDs, of, file); errors.Is(err, errEmpty) {
			return s.fail(ctx, id, of.none, left)
		}
		name = of.name + day + ".zip"
	} else {
		if in.What == model.ExportWhatAnswers {
			name = "Answers" + day
		}
		name += "." + in.Type
		err = s.audits.Export(ctx, who, *in.Filter, in.What, sheets.Kind(in.Type), file, func(done, total int) error { return s.progress(ctx, id, done, total) })
	}
	if err != nil {
		return err
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	body, err := json.Marshal(left)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		// One that went for good meanwhile may be in it.
		var gone bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM deleted_audits WHERE company_id = ? AND deleted_at >= ? AND (? = 'export' OR id IN (SELECT value FROM json_each(?, '$.ids'))))
			   OR ? = 'photos' AND EXISTS (SELECT 1 FROM json_each(?, '$.ids') j WHERE j.value NOT IN (SELECT value ->> 'id' FROM json_each(?)) AND NOT EXISTS (SELECT 1 FROM files WHERE id = j.value AND archived_at IS NULL))`,
			who.CompanyID, db.Time(began), in.Kind, request, in.Kind, request, string(body)).Scan(&gone); err != nil {
			return err
		}
		if gone {
			return jobs.Again{At: s.now()}
		}
		until := s.now().Add(Life)
		result, err := tx.ExecContext(ctx, `UPDATE downloads SET status = 'ready', done = total, left_out = ?, name = ?, size = ?, access = ?, until = ? WHERE id = ? AND status = 'waiting'`,
			string(body), name, size, asOf, db.Time(until), id)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return cmp.Or(err, errStopped)
		}
		if err := s.goes(ctx, tx, id, until); err != nil {
			return err
		}
		return os.Rename(file.Name(), s.path(id))
	})
}

// progress keeps how far it is, and stops the work when nobody wants the file any more.
func (s *Service) progress(ctx context.Context, id string, done, total int) error {
	result, err := s.db.Write.ExecContext(ctx, `UPDATE downloads SET done = ?, total = ? WHERE id = ? AND status = 'waiting'`, done, total, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, errStopped)
	}
	return nil
}

func (s *Service) fail(ctx context.Context, id, problem string, left []model.LeftOut) error {
	if left == nil {
		left = []model.LeftOut{}
	}
	body, err := json.Marshal(left)
	if err != nil {
		return err
	}
	until := s.now().Add(Life)
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE downloads SET status = 'failed', problem = ?, left_out = ?, until = ? WHERE id = ? AND status = 'waiting'`, problem, string(body), db.Time(until), id); err != nil {
			return err
		}
		return s.goes(ctx, tx, id, until)
	})
}

// missing is the name of the text in the zip that says what is not in it.
const missing = "Not in this file.txt"

// errEmpty means that a zip would have nothing in it.
var errEmpty = errors.New("nothing could be put in the file")

// contents is what a zip is of.
type contents struct {
	// name is what the zip is called, and none is said when there is nothing to put in it.
	name, ending, none string
	// these are several of them in a sentence, and one is one of them.
	these, one string
	// open gives one of them, with its name.
	open func(ctx context.Context, who access.Person, id string) (io.ReadCloser, string, error)
	// nameFor names one that is left out. It is empty for one that this person does not see.
	nameFor func(ctx context.Context, who access.Person, id string) (string, error)
}

func (s *Service) reports() contents {
	return contents{
		name: "Reports", ending: ".pdf", none: "None of the PDFs could be made.", these: "reports", one: "A report",
		open: func(ctx context.Context, who access.Person, id string) (io.ReadCloser, string, error) {
			return s.pdfs.ForZip(ctx, who, id)
		},
		nameFor: func(ctx context.Context, who access.Person, id string) (string, error) {
			return audits.NameFor(ctx, s.db.Read, who, id)
		},
	}
}

func (s *Service) pictures() contents {
	return contents{
		name: "Photos", ending: ".jpg", none: "None of the photos could be put in the file.", these: "photos", one: "A photo",
		open: func(ctx context.Context, who access.Person, id string) (io.ReadCloser, string, error) {
			photo, name, err := s.photos.Open(ctx, who, id)
			return io.NopCloser(bytes.NewReader(photo)), name, err
		},
		nameFor: s.photos.NameFor,
	}
}

// zip puts the PDFs or the photos one after the other into a file. One that cannot be made is left out with the reason.
func (s *Service) zip(ctx context.Context, id string, who access.Person, ids []string, of contents, out io.Writer) ([]model.LeftOut, error) {
	left := []model.LeftOut{}
	file, taken := zip.NewWriter(out), map[string]bool{strings.ToLower(missing): true}
	add := func(oneID string) error {
		content, name, err := of.open(ctx, who, oneID)
		if err != nil {
			return err
		}
		defer content.Close()
		one := name + of.ending
		for n := 2; taken[strings.ToLower(one)]; n++ {
			one = fmt.Sprintf("%s (%d)%s", name, n, of.ending)
		}
		taken[strings.ToLower(one)] = true
		entry, err := file.CreateHeader(&zip.FileHeader{Name: one, Method: zip.Store, Modified: s.now()}) // neither gets smaller
		if err != nil {
			return err
		}
		_, err = io.Copy(entry, content)
		return err
	}
	for i, oneID := range ids {
		if err := s.progress(ctx, id, i, len(ids)); err != nil {
			return nil, err
		}
		err := add(oneID)
		reason := reasonOf(err)
		if err != nil && reason == "" {
			return nil, err
		}
		if err != nil {
			name, err := of.nameFor(ctx, who, oneID)
			if err != nil {
				return nil, err
			}
			left = append(left, model.LeftOut{ID: oneID, Name: name, Reason: reason})
		}
	}
	if len(left) == len(ids) {
		return left, errEmpty
	}
	if len(left) > 0 {
		var text strings.Builder
		fmt.Fprintf(&text, "\ufeffThese %s are not in this file:\r\n\r\n", of.these)
		for _, one := range left {
			fmt.Fprintf(&text, "%s: %s\r\n", cmp.Or(one.Name, of.one), one.Reason)
		}
		entry, err := file.CreateHeader(&zip.FileHeader{Name: missing, Method: zip.Deflate, Modified: s.now()})
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(entry, text.String()); err != nil {
			return nil, err
		}
	}
	return left, file.Close()
}

// reasonOf says in plain words why one PDF or photo is not there. It is empty for an error that is about more than
// this one.
func reasonOf(err error) string {
	switch {
	case errors.Is(err, pdf.ErrInProgress):
		return "It is not finished."
	case errors.Is(err, pdf.ErrGaps):
		return "A photo of it could not be read, so its PDF would not be whole. Try it again later."
	case errors.Is(err, pdf.ErrFailed):
		return "The PDF could not be made. Try it again later."
	case errors.Is(err, pdf.ErrNoChrome):
		return "Google Chrome makes the PDF, and it is not on the server."
	}
	return cmp.Or(photos.Reason(err), audits.Reason(err))
}
