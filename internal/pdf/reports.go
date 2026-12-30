// Package pdf makes the PDF of an audit that its auditor finished. Chrome opens the report page of our own client and prints it,
// so the screen and the paper show the same report.
package pdf

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/jobs"
	"audit/internal/model"
)

var (
	ErrInProgress = errors.New("the audit is not finished")
	// ErrNotReady means the PDF is being made.
	ErrNotReady = errors.New("the PDF is not ready")
	ErrFailed   = errors.New("the PDF could not be made")
	ErrNoChrome = errors.New("there is no Chrome to make the PDF with")
	// ErrGaps means that a photo could not be read from its storage.
	ErrGaps = errors.New("not every photo of the report could be read")
)

const (
	// maxFailures is after how many tries a person is told that it does not work. The last of them takes a PDF that
	// names the photos it could not read.
	maxFailures = 3
	// gapsLife is how long such a PDF is given out before the photos are asked for again.
	gapsLife = 5 * time.Minute
	// longest is how long one try may take, once it is its turn. The page waits up to 90 seconds for the photos.
	longest = 3 * time.Minute
)

// Print turns a page of the app into a PDF. whole is false when the page says in it that a photo could not be read.
type Print func(ctx context.Context, address string) (file []byte, whole bool, err error)

type Reports struct {
	db     *db.DB
	audits *audits.Service
	files  *files.Service
	queue  *jobs.Queue
	print  Print
	base   string
	dir    string
	now    func() time.Time
	tokens tokens
	making sync.Mutex // one PDF at a time, so that nobody makes one that is there by then
}

type Options struct {
	DB     *db.DB
	Audits *audits.Service
	Files  *files.Service
	Queue  *jobs.Queue
	// Print is nil when there is no Chrome.
	Print Print
	// Base is the address where our own Chrome reaches the app.
	Base string
	// Dir is where the files are kept.
	Dir string
	Now func() time.Time
}

// New also puts the making of the PDFs in the queue's hands.
func New(o Options) *Reports {
	r := &Reports{
		db: o.DB, audits: o.Audits, files: o.Files, queue: o.Queue, print: o.Print, base: o.Base, dir: o.Dir, now: o.Now,
		tokens: tokens{now: o.Now, grants: map[[sha256.Size]byte]grant{}},
	}
	o.Queue.HandleFor(audits.ReportJob, 2*longest, r.job) // it may have to wait for one other
	o.Queue.HandleFor(audits.GoneJob, 2*longest, r.gone)
	return r
}

// Open returns the PDF of an audit and the name to save it under. When it is not there yet it is queued. The one of an
// audit that waits for approval says so on every page.
func (r *Reports) Open(ctx context.Context, who access.Person, auditID string) (*os.File, string, error) {
	report, err := r.audits.Report(ctx, who, auditID)
	if err != nil {
		return nil, "", err
	}
	if report.Status != model.AuditStatusFinished && report.Status != model.AuditStatusWaiting {
		return nil, "", ErrInProgress
	}
	path, err := r.path(report)
	if err != nil {
		return nil, "", err
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		file, err = r.openGaps(path)
	}
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return file, fileName(report), err
	}
	if r.print == nil {
		return nil, "", ErrNoChrome
	}
	key := audits.ReportKey(auditID)
	err = r.db.Tx(ctx, func(tx *sql.Tx) error {
		return jobs.Add(ctx, tx, audits.ReportJob, key, audits.ReportPayload{CompanyID: who.CompanyID, AuditID: auditID}, r.now())
	})
	if err != nil {
		return nil, "", err
	}
	r.queue.Wake()
	_, failures, _, err := jobs.State(ctx, r.db.Read, key)
	if err != nil {
		return nil, "", err
	}
	if failures >= maxFailures {
		return nil, "", ErrFailed
	}
	return nil, "", ErrNotReady
}

// Whole returns the PDF of a finished audit with every photo in it, and makes it when it is not there. It is ErrGaps
// when a photo cannot be read now, whatever was found out before. An email is sent with this one, because it cannot be
// taken back.
func (r *Reports) Whole(ctx context.Context, companyID, auditID string) (*os.File, string, error) {
	report, err := r.audits.Report(ctx, access.App(companyID), auditID)
	if err != nil {
		return nil, "", err
	}
	if report.Status != model.AuditStatusFinished {
		return nil, "", ErrInProgress
	}
	file, err := r.whole(ctx, companyID, report)
	return file, fileName(report), err
}

// ForZip is the same for one of several files of a person, with a name that puts them in the order of their dates. It
// takes the one of an audit that waits for approval too: that one says so on every page.
func (r *Reports) ForZip(ctx context.Context, who access.Person, auditID string) (*os.File, string, error) {
	report, err := r.audits.Report(ctx, who, auditID)
	if err != nil {
		return nil, "", err
	}
	if report.Status != model.AuditStatusFinished && report.Status != model.AuditStatusWaiting {
		return nil, "", ErrInProgress
	}
	file, err := r.whole(ctx, who.CompanyID, report)
	return file, report.Date + ", " + SafeName(report.Site.Name) + ", " + SafeName(report.ChecklistName), err
}

func (r *Reports) whole(ctx context.Context, companyID string, report model.AuditReport) (*os.File, error) {
	path, err := r.path(report)
	if err != nil {
		return nil, err
	}
	for range maxFailures {
		var gaps []byte
		if gaps, err = r.make(ctx, companyID, report.ID, path); gaps != nil {
			return nil, ErrGaps
		}
		if err == nil {
			return os.Open(path)
		}
		if ctx.Err() != nil || errors.Is(err, ErrNoChrome) {
			return nil, err
		}
	}
	return nil, errors.Join(ErrFailed, err)
}

// make puts the whole PDF in its place, unless it is there. One with photos missing is returned instead.
func (r *Reports) make(ctx context.Context, companyID, auditID, path string) (gaps []byte, err error) {
	r.making.Lock()
	defer r.making.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil, nil
	}
	if r.print == nil {
		return nil, ErrNoChrome
	}
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	// The browser never sends what is after the #, so the token stays out of every log.
	body, whole, err := r.print(ctx, r.base+"/print/"+auditID+"#"+r.tokens.add(companyID, auditID, false))
	if err != nil {
		return nil, err
	}
	if !whole {
		return body, nil
	}
	if err := write(path, body); err != nil {
		return nil, err
	}
	os.Remove(gapsPath(path))
	return nil, nil
}

// gone is the job that deletes every PDF of an audit that was deleted for good.
func (r *Reports) gone(_ context.Context, payload []byte) error {
	var p audits.GonePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if !audits.ValidID(p.AuditID) {
		return audits.ErrNotFound
	}
	// One can still be on its way.
	r.making.Lock()
	defer r.making.Unlock()
	paths, err := filepath.Glob(filepath.Join(r.dir, p.AuditID+"-*.pdf"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// openGaps opens the PDF with photos missing, for as long as it counts.
func (r *Reports) openGaps(path string) (*os.File, error) {
	about, err := os.Stat(gapsPath(path))
	if err != nil {
		return nil, err
	}
	if r.now().Sub(about.ModTime()) >= gapsLife {
		return nil, fs.ErrNotExist
	}
	return os.Open(gapsPath(path))
}

// Printing returns the report that a token of our own Chrome gives access to, with a token for its photos.
func (r *Reports) Printing(ctx context.Context, token, auditID string) (report model.AuditReport, photos string, err error) {
	companyID, ok := r.tokens.take(token, auditID, false)
	if !ok {
		return report, "", audits.ErrNotFound
	}
	report, err = r.audits.Report(ctx, access.App(companyID), auditID)
	return printed(report), r.tokens.add(companyID, auditID, true), err
}

// PrintingPhoto returns a copy of a file of the report that is being printed.
func (r *Reports) PrintingPhoto(ctx context.Context, token, auditID, fileID, copy string) (files.Content, error) {
	companyID, ok := r.tokens.take(token, auditID, true)
	if !ok {
		return files.Content{}, audits.ErrNotFound
	}
	return r.files.OpenFor(ctx, companyID, auditID, fileID, copy)
}

// PrintingLogo returns a logo of the report that is being printed.
func (r *Reports) PrintingLogo(ctx context.Context, token, auditID, logoID string) (kind string, logo []byte, err error) {
	companyID, ok := r.tokens.take(token, auditID, true)
	if !ok {
		return "", nil, audits.ErrNotFound
	}
	report, err := r.audits.Report(ctx, access.App(companyID), auditID)
	if err != nil {
		return "", nil, err
	}
	if !slices.Contains(audits.Logos(report), logoID) {
		return "", nil, audits.ErrNotFound
	}
	return companies.Logo(ctx, r.db.Read, companyID, logoID)
}

func (r *Reports) job(ctx context.Context, payload []byte) error {
	var p audits.ReportPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if r.print == nil {
		return nil // Open queues it again once there is a Chrome
	}
	report, err := r.audits.Report(ctx, access.App(p.CompanyID), p.AuditID)
	if err != nil {
		return err
	}
	path, err := r.path(report)
	if err != nil {
		return err
	}
	gaps, err := r.make(ctx, p.CompanyID, p.AuditID, path)
	if err != nil {
		return err
	}
	// Somebody can decide about the audit while its PDF is being made. The new report has another one.
	if report, err = r.audits.Report(ctx, access.App(p.CompanyID), p.AuditID); err != nil {
		return err
	}
	now, err := r.path(report)
	if err != nil {
		return err
	}
	if now != path {
		return jobs.Again{At: r.now()}
	}
	if gaps == nil {
		return nil
	}
	_, failures, _, err := jobs.State(ctx, r.db.Read, audits.ReportKey(p.AuditID))
	if err != nil {
		return err
	}
	if failures < maxFailures-1 {
		return ErrGaps
	}
	if err := write(gapsPath(path), gaps); err != nil {
		return err
	}
	return os.Chtimes(gapsPath(path), time.Time{}, r.now())
}

// gapsPath is where the PDF is kept that names the photos it could not read, apart from the whole one.
func gapsPath(path string) string {
	return strings.TrimSuffix(path, ".pdf") + "-gaps.pdf"
}

// printed is what a PDF shows of a report. Who is asked can change while it waits, and a report can go to the archive and
// come back, so neither is in it. One without a design stays as it is, so that a PDF from before there were any is found.
func printed(report model.AuditReport) model.AuditReport {
	if report.Design != nil {
		report = audits.Showing(report)
	}
	report.Archived = nil
	if report.Approval != nil {
		shown := *report.Approval
		shown.AskedName = ""
		report.Approval = &shown
	}
	return report
}

// path is where the PDF of this content belongs. Other content is another file.
func (r *Reports) path(report model.AuditReport) (string, error) {
	body, err := json.Marshal(printed(report))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return filepath.Join(r.dir, report.ID+"-"+hex.EncodeToString(sum[:8])+".pdf"), nil
}

// write puts the whole file in place at once, so that nobody ever gets half of one.
func write(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "making-*") // only for this user
	if err != nil {
		return err
	}
	_, err = file.Write(body)
	if err = errors.Join(err, file.Close()); err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		os.Remove(file.Name())
	}
	return err
}

// SafeName leaves out the characters that a system does not take in a file name.
func SafeName(text string) string {
	text = strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsMark(c) || unicode.IsDigit(c) || strings.ContainsRune(" -_,'()&", c) {
			return c
		}
		return ' '
	}, text)
	words := []rune(strings.Join(strings.Fields(text), " "))
	return strings.TrimSpace(string(words[:min(len(words), 60)]))
}

// fileName names the download after the checklist, the site and the date.
func fileName(report model.AuditReport) string {
	return SafeName(report.ChecklistName) + ", " + SafeName(report.Site.Name) + ", " + report.Date + ".pdf"
}
