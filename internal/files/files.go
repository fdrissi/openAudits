// Package files takes in the bytes of photos and other files, and gives them back. What they belong to, and
// whether they may change, is up to package audits.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/pictures"
	"audit/internal/storages"
)

var (
	// ErrMismatch means that what arrived is not what the phone said it sent. It sends it again.
	ErrMismatch = errors.New("the file did not arrive whole")
	// ErrBusy means that the same file is being taken in right now, from an earlier try.
	ErrBusy = errors.New("this file is being taken in already")
)

// atOnce is how many files are opened at the same time. The others wait, so that lists stay fast.
const atOnce = 2

type Service struct {
	db       *db.DB
	storages *storages.Service
	now      func() time.Time
	incoming string
	slots    chan struct{}
	// The files that are being taken in. One id at a time, so that a try that fails never deletes the copies of
	// one that worked.
	mu   sync.Mutex
	busy map[string]bool
}

type Options struct {
	DB       *db.DB
	Storages *storages.Service
	// Dir is the folder of the app's data. A file that is arriving is in there until it is whole.
	Dir string
	Now func() time.Time
}

// New clears what an earlier run left half received.
func New(o Options) (*Service, error) {
	incoming := filepath.Join(o.Dir, "incoming")
	if err := errors.Join(os.RemoveAll(incoming), os.MkdirAll(incoming, 0o700)); err != nil {
		return nil, err
	}
	return &Service{db: o.DB, storages: o.Storages, now: o.Now, incoming: incoming, slots: make(chan struct{}, atOnce), busy: map[string]bool{}}, nil
}

// pictureKind is the kind of an example picture. A phone never sends one.
const pictureKind model.FileKind = "picture"

// file is what the database knows before its content arrives.
type file struct {
	kind     model.FileKind
	name     string
	size     int64
	sha256   string
	stored   bool
	finished bool // by its auditor, whether somebody has to approve it or not
}

// waiting returns a file that somebody may send the content of. It is of an audit or an action that is still there. For
// one of an action it was asked before whose it is.
func (s *Service) waiting(ctx context.Context, q db.Queryer, who access.Person, id string) (file, error) {
	var f file
	var auditID string
	err := q.QueryRowContext(ctx,
		`SELECT f.kind, f.name, f.size, f.sha256, f.stored_at IS NOT NULL, coalesce(a.status IN ('waiting', 'finished'), 0), coalesce(a.id, '')
		 FROM files f LEFT JOIN audits a ON a.id = f.audit_id
		 WHERE f.id = ? AND f.company_id = ? AND f.archived_at IS NULL AND (a.id IS NOT NULL OR f.action_id IS NOT NULL)`, id, who.CompanyID).
		Scan(&f.kind, &f.name, &f.size, &f.sha256, &f.stored, &f.finished, &auditID)
	if errors.Is(err, sql.ErrNoRows) {
		return f, audits.ErrNotFound
	}
	if err != nil || auditID == "" {
		return f, err
	}
	return f, audits.Writes(ctx, q, who, auditID, s.now())
}

// Receive takes in the content of a file whose details are there already, and returns the file as it is then.
// length is what the request says about its size, or -1. A second time it does nothing.
func (s *Service) Receive(ctx context.Context, who access.Person, id string, length int64, hash string, body io.Reader) (model.AuditFile, error) {
	if !s.begin(id) {
		return model.AuditFile{}, ErrBusy
	}
	defer s.end(id)
	f, err := s.waiting(ctx, s.db.Read, who, id)
	if err != nil {
		return model.AuditFile{}, err
	}
	if hash != f.sha256 || (length >= 0 && length != f.size) {
		return model.AuditFile{}, ErrMismatch
	}
	if !f.stored {
		if f.finished {
			return model.AuditFile{}, audits.ErrFinished
		}
		if err := s.receive(ctx, who, id, f, body); err != nil {
			return model.AuditFile{}, err
		}
	}
	return audits.File(ctx, s.db.Read, who.CompanyID, id)
}

func (s *Service) begin(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[id] {
		return false
	}
	s.busy[id] = true
	return true
}

func (s *Service) end(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.busy, id)
}

func (s *Service) receive(ctx context.Context, who access.Person, id string, f file, body io.Reader) error {
	temporary, err := os.CreateTemp(s.incoming, "")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	sum := sha256.New()
	// One byte more than it should be is enough to know that it is wrong.
	got, err := io.Copy(io.MultiWriter(temporary, sum), io.LimitReader(body, f.size+1))
	if err != nil {
		var tooSlow interface{ Timeout() bool }
		if ctx.Err() != nil || errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &tooSlow) && tooSlow.Timeout()) {
			return ErrMismatch // the line broke
		}
		return err
	}
	if got != f.size || hex.EncodeToString(sum.Sum(nil)) != f.sha256 {
		return ErrMismatch
	}

	made, err := s.make(ctx, f, temporary.Name())
	if err != nil {
		return err
	}
	return s.keep(ctx, who, id, f, made)
}

// make opens the photo and makes its sizes, when it is its turn.
func (s *Service) make(ctx context.Context, f file, path string) (made, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
	}
	// Both can be ready at once, and then select takes any of them. From here on the photo is kept.
	if ctx.Err() != nil {
		return made{}, ctx.Err()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return made{}, err
	}
	return copies(f, data)
}

type madeCopy struct {
	name, extension, contentType string
	body                         []byte
}

type made struct {
	width, height int
	copies        []madeCopy
}

func copies(f file, data []byte) (made, error) {
	if f.kind == model.FileKindAttachment {
		contentType, ok := documentType(f.name, data)
		if !ok {
			return made{}, refuse("This file cannot be added. Use a PDF, Word, Excel, CSV or text file.")
		}
		return made{copies: []madeCopy{{pictures.Full, "bin", contentType, data}}}, nil
	}
	picture, err := pictures.Make(data)
	switch {
	case errors.Is(err, pictures.ErrTooLarge):
		return made{}, refuse("This photo has too many pixels. Use one of up to 50 megapixels.")
	case errors.Is(err, pictures.ErrUnreadable):
		return made{}, refuse("This is not a photo that can be opened. Use a JPEG, PNG, WebP or HEIC photo.")
	case err != nil:
		return made{}, err
	}
	out := made{width: picture.Width, height: picture.Height}
	for _, c := range picture.Copies {
		out.copies = append(out.copies, madeCopy{c.Name, "jpg", "image/jpeg", c.Body})
	}
	return out, nil
}

func refuse(message string) error {
	return &audits.Refusal{First: message, Fields: map[string]string{"content": message}}
}

// keep puts the copies in the storage and then says so in the database. When the file was taken away in the
// meantime, the copies go again.
func (s *Service) keep(ctx context.Context, who access.Person, id string, f file, m made) error {
	// The phone may give up on a slow storage. What it sent is kept all the same, and its next try finds it.
	ctx = context.WithoutCancel(ctx)
	storageID, err := storages.Active(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return err
	}
	copies := m.incoming(id)
	return s.storages.Put(ctx, who.CompanyID, storageID, copies, false, func(tx *sql.Tx) error {
		who, err := access.Now(ctx, tx, who)
		if err != nil {
			return err
		}
		now, err := s.waiting(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if now.finished {
			return audits.ErrFinished
		}
		if now.sha256 != f.sha256 {
			return ErrMismatch
		}
		at := db.Time(s.now())
		if _, err := tx.ExecContext(ctx,
			`UPDATE files SET type = ?, width = ?, height = ?, storage_id = ?, stored_at = ?, updated_at = ? WHERE id = ?`,
			m.copies[0].contentType, m.width, m.height, storageID, at, at, id); err != nil {
			return err
		}
		return addCopies(ctx, tx, id, storageID, copies)
	})
}

// incoming gives each copy its place in a storage.
func (m made) incoming(id string) []storages.Incoming {
	var out []storages.Incoming
	for _, c := range m.copies {
		sum := sha256.Sum256(c.body)
		out = append(out, storages.Incoming{
			Copy: storages.Copy{Name: c.name, Key: storages.Key(id, c.name, c.extension), Type: c.contentType, Size: int64(len(c.body)), SHA256: hex.EncodeToString(sum[:])},
			Body: bytes.NewReader(c.body),
		})
	}
	return out
}

func addCopies(ctx context.Context, tx *sql.Tx, id, storageID string, copies []storages.Incoming) error {
	for _, c := range copies {
		if _, err := tx.ExecContext(ctx, `INSERT INTO file_copies (file_id, copy, storage_id, key, type, size, sha256) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, c.Name, storageID, c.Key, c.Type, c.Size, c.SHA256); err != nil {
			return err
		}
	}
	return nil
}

// AddPicture keeps the example picture of a question. The question holds its id.
func (s *Service) AddPicture(ctx context.Context, tx *sql.Tx, companyID, userID, questionID, id, name string, data []byte) error {
	m, err := copies(file{kind: pictureKind, name: name}, data)
	if err != nil {
		return err
	}
	copies := m.incoming(id)
	storageID, err := s.storages.PutIn(ctx, tx, companyID, copies)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	return s.addPicture(ctx, tx, companyID, userID, questionID, id, name, storageID, hex.EncodeToString(sum[:]), len(data), m, copies)
}

// SavePicture takes in an example picture that a browser made the id of. A second time it does nothing. It stays for
// good, because a published checklist can hold it.
func (s *Service) SavePicture(ctx context.Context, companyID, userID, id, name, hash string, data []byte) error {
	if !audits.ValidID(id) {
		return audits.ErrNotFound
	}
	if !s.begin(id) {
		return ErrBusy
	}
	defer s.end(id)
	sum := sha256.Sum256(data)
	if hash != hex.EncodeToString(sum[:]) {
		return ErrMismatch
	}
	var owner, kind, kept string
	err := s.db.Read.QueryRowContext(ctx, `SELECT company_id, kind, sha256 FROM files WHERE id = ?`, id).Scan(&owner, &kind, &kept)
	switch {
	case err == nil && (owner != companyID || kind != string(pictureKind)):
		return audits.ErrNotFound
	case err == nil && kept != hash:
		return ErrMismatch
	case err == nil:
		return nil
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if name = strings.TrimSpace(name); name == "" || utf8.RuneCountInString(name) > maxPictureName {
		name = "Example picture"
	}
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	m, err := copies(file{kind: pictureKind, name: name}, data)
	<-s.slots
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	storageID, err := storages.Active(ctx, s.db.Read, companyID)
	if err != nil {
		return err
	}
	copies := m.incoming(id)
	return s.storages.Put(ctx, companyID, storageID, copies, false, func(tx *sql.Tx) error {
		return s.addPicture(ctx, tx, companyID, userID, "", id, name, storageID, hash, len(data), m, copies)
	})
}

const maxPictureName = 200

func (s *Service) addPicture(ctx context.Context, tx *sql.Tx, companyID, userID, questionID, id, name, storageID, hash string, size int, m made, copies []storages.Incoming) error {
	at := db.Time(s.now())
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO files (id, company_id, kind, question_id, name, type, size, sha256, width, height, taken_at, storage_id, stored_at, created_by, rev, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		id, companyID, pictureKind, questionID, name, m.copies[0].contentType, size, hash, m.width, m.height, at, storageID, at, userID, at, at); err != nil {
		return err
	}
	return addCopies(ctx, tx, id, storageID, copies)
}

// Content is a copy of a file, to send to someone.
type Content struct {
	io.ReadCloser
	Kind model.FileKind
	Name string
	Type string
	Size int64
}

// Open returns one copy of a file of this company, for somebody who may see it. The caller closes it.
func (s *Service) Open(ctx context.Context, companyID, id, copy string) (Content, error) {
	return s.open(ctx, `f.archived_at IS NULL AND f.id = ? AND f.company_id = ? AND c.copy = ?`, id, companyID, copy)
}

// OpenFor does the same for a file of one audit only.
func (s *Service) OpenFor(ctx context.Context, companyID, auditID, id, copy string) (Content, error) {
	return s.open(ctx, `f.archived_at IS NULL AND f.id = ? AND f.company_id = ? AND c.copy = ? AND f.audit_id = ?`, id, companyID, copy, auditID)
}

// OpenKept does the same for a file of a version that was sent back, also when the auditor took it away since.
func (s *Service) OpenKept(ctx context.Context, companyID, auditID, id, copy string) (Content, error) {
	return s.open(ctx, `f.kept = 1 AND f.id = ? AND f.company_id = ? AND c.copy = ? AND f.audit_id = ?`, id, companyID, copy, auditID)
}

func (s *Service) open(ctx context.Context, where string, args ...any) (Content, error) {
	var c Content
	var companyID string
	var at storages.Stored
	err := s.db.Read.QueryRowContext(ctx,
		`SELECT f.kind, f.name, f.company_id, c.type, c.size, c.sha256, c.key, c.storage_id FROM files f JOIN file_copies c ON c.file_id = f.id WHERE `+where, args...).
		Scan(&c.Kind, &c.Name, &companyID, &c.Type, &c.Size, &at.SHA256, &at.Key, &at.StorageID)
	if errors.Is(err, sql.ErrNoRows) {
		return c, audits.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	at.Size = c.Size
	// The company of the file has to be that of the storage too.
	c.ReadCloser, err = s.storages.Open(ctx, companyID, at.StorageID, at.Copy)
	return c, err
}

// Drop is the job that deletes the copies of files that were taken away. What is deleted is forgotten at once, so a
// next try carries on with the rest.
func (s *Service) Drop(ctx context.Context, payload []byte) error {
	var p audits.DropPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	var all []storages.Stored
	for _, id := range p.FileIDs {
		copies, err := s.archivedCopies(ctx, p.CompanyID, id)
		if err != nil {
			return err
		}
		all = append(all, copies...)
	}
	return s.storages.Delete(ctx, p.CompanyID, all, func(c storages.Stored) error {
		_, err := s.db.Write.ExecContext(ctx, `DELETE FROM file_copies WHERE file_id = ? AND copy = ? AND storage_id = ? AND key = ?`, c.FileID, c.Name, c.StorageID, c.Key)
		return err
	})
}

func (s *Service) archivedCopies(ctx context.Context, companyID, id string) ([]storages.Stored, error) {
	rows, err := s.db.Read.QueryContext(ctx,
		`SELECT c.copy, c.storage_id, c.key FROM file_copies c JOIN files f ON f.id = c.file_id WHERE f.id = ? AND f.company_id = ? AND f.archived_at IS NOT NULL AND f.kept = 0`, id, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var copies []storages.Stored
	for rows.Next() {
		c := storages.Stored{FileID: id}
		if err := rows.Scan(&c.Name, &c.StorageID, &c.Key); err != nil {
			return nil, err
		}
		copies = append(copies, c)
	}
	return copies, rows.Err()
}
