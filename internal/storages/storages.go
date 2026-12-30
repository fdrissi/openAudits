// Package storages knows which places a company keeps its files in, and which of them has a file: the folder on this
// computer, and the buckets its owner added.
package storages

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/storage"
	"audit/internal/vault"
)

// localID is the row of the folder on this computer. It belongs to no company, and each can use it.
const localID = "local"

// readsAtOnce is how many files are fetched from buckets at the same time. The others wait, so that a slow
// provider does not take all the memory and lines there are.
const readsAtOnce = 8

// dropJob deletes copies that no file has in the end.
const dropJob = "drop-copies"

// longestPut is how long copies may take to arrive. After it they are taken for lost and deleted.
const longestPut = 6 * time.Hour

type Service struct {
	db      *db.DB
	queue   *jobs.Queue
	log     *slog.Logger
	now     func() time.Time
	vault   vault.Vault
	local   *storage.Local
	fetched string
	reads   chan struct{}
	wait    time.Duration
}

type Options struct {
	DB *db.DB
	// Queue is nil in a command that ends before a job could run.
	Queue *jobs.Queue
	Log   *slog.Logger
	Now   func() time.Time
	// Secret is APP_SECRET. Saved secret keys are encrypted with a key that comes from it.
	Secret string
	// Dir is the folder of the app's data. The local files go in there.
	Dir string
	// Wait is how long a bucket may take to answer. Zero means the usual time.
	Wait time.Duration
}

// New opens the local folder, clears what an earlier run was fetching, and puts its jobs in the queue's hands.
func New(o Options) (*Service, error) {
	v, err := vault.New(o.Secret)
	if err != nil {
		return nil, err
	}
	fetched := filepath.Join(o.Dir, "fetched")
	if err := errors.Join(os.RemoveAll(fetched), os.MkdirAll(fetched, 0o700)); err != nil {
		return nil, err
	}
	local, err := storage.OpenLocal(filepath.Join(o.Dir, "storage"))
	if err != nil {
		return nil, err
	}
	s := &Service{
		db: o.DB, queue: o.Queue, log: o.Log, now: o.Now, vault: v, local: local, fetched: fetched, reads: make(chan struct{}, readsAtOnce), wait: o.Wait,
	}
	if o.Queue != nil {
		o.Queue.Handle(dropJob, s.drop)
		o.Queue.HandleFor(moveJob, time.Hour, s.move)
	}
	return s, nil
}

func (s *Service) Close() error { return s.local.Close() }

// row is a storage as the database has it.
type row struct {
	model.Storage
	secret  []byte
	retired bool
}

const rowColumns = `s.id, s.provider, s.name, s.settings, s.secret, s.active, s.retired_at IS NOT NULL`

// settings is what is not secret about a bucket.
type settings struct {
	model.StoragePlace
	KeyID string `json:"keyId"`
}

func scanRow(scan func(...any) error) (row, error) {
	var r row
	var kept string
	if err := scan(&r.ID, &r.Provider, &r.Name, &kept, &r.secret, &r.Active, &r.retired); err != nil {
		return r, err
	}
	var is settings
	err := json.Unmarshal([]byte(kept), &is)
	r.StoragePlace, r.KeyID = is.StoragePlace, is.KeyID
	return r, err
}

// find returns a storage that this company may use, also one that it has removed.
func find(ctx context.Context, q db.Queryer, companyID, id string) (row, error) {
	r, err := scanRow(q.QueryRowContext(ctx, `SELECT `+rowColumns+` FROM storages s WHERE s.id = ? AND (s.company_id IS NULL OR s.company_id = ?)`, id, companyID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return r, audits.ErrNotFound
	}
	return r, err
}

// open returns what reads and writes the files of a storage of this company.
func (s *Service) open(ctx context.Context, q db.Queryer, companyID, id string) (storage.Storage, error) {
	r, err := find(ctx, q, companyID, id)
	if err != nil {
		return nil, err
	}
	if r.retired {
		return nil, audits.ErrNotFound
	}
	if r.ID == localID {
		return s.local, nil
	}
	secret, err := s.vault.Open(r.secret, companyID, r.ID)
	if errors.Is(err, vault.ErrLost) {
		return nil, &storage.Problem{Kind: storage.Lost}
	}
	return s.bucket(r.StoragePlace, r.KeyID, secret), err
}

func (s *Service) bucket(at model.StoragePlace, keyID, secret string) *storage.S3 {
	return storage.NewS3(storage.S3Options{
		Endpoint: at.Endpoint, Region: at.Region, Bucket: at.Bucket, Folder: at.Folder, PathStyle: at.PathStyle, KeyID: keyID, Secret: secret, Wait: s.wait,
	})
}

// Active says where new files of this company go.
func Active(ctx context.Context, q db.Queryer, companyID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM storages WHERE company_id = ? AND active = 1`, companyID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return localID, nil
	}
	return id, err
}

// Copy is one copy of a file, and where it is.
type Copy struct {
	Name, Key, Type string
	Size            int64
	SHA256          string
}

// Open returns a copy of a file from the storage that has it. From a bucket it comes whole and checked, or not at
// all: a line that breaks never leaves half a photo.
func (s *Service) Open(ctx context.Context, companyID, storageID string, c Copy) (io.ReadCloser, error) {
	from, err := s.open(ctx, s.db.Read, companyID, storageID)
	if err != nil {
		return nil, err
	}
	if from == s.local {
		return from.Get(ctx, c.Key)
	}
	file, err := s.fetch(ctx, from, c)
	if err != nil {
		return nil, err // and not a nil file in an interface
	}
	return file, nil
}

// fetch reads a copy into a file without a name, which is gone when it is closed, and checks that it is what was
// stored.
func (s *Service) fetch(ctx context.Context, from storage.Storage, c Copy) (file *os.File, err error) {
	select {
	case s.reads <- struct{}{}:
		defer func() { <-s.reads }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	content, err := from.Get(ctx, c.Key)
	if err != nil {
		return nil, err
	}
	defer content.Close()
	file, err = os.CreateTemp(s.fetched, "")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			file.Close()
		}
	}()
	if err := os.Remove(file.Name()); err != nil {
		return nil, err
	}
	sum := sha256.New()
	got, err := io.Copy(io.MultiWriter(file, sum), io.LimitReader(content, c.Size+1))
	if err != nil {
		return nil, err
	}
	if got != c.Size || hex.EncodeToString(sum.Sum(nil)) != c.SHA256 {
		return nil, &storage.Problem{Step: storage.Reading, Kind: storage.Changed}
	}
	_, err = file.Seek(0, io.SeekStart)
	return file, err
}

// Key is where a copy is kept. It holds the id of the file and nothing a person typed, and is never used twice, so
// that deleting a copy that was not needed cannot delete another. The end of an id differs from file to file, and its
// start does not, so the end makes the folders.
func Key(id, copy, extension string) string {
	return fmt.Sprintf("files/%s/%s/%s-%s.%s", id[len(id)-2:], id, copy, rand.Text(), extension)
}

// Incoming is a copy that is not stored yet.
type Incoming struct {
	Copy
	Body io.ReadSeeker
}

// Put stores copies and then has record say so in the database, in one transaction. When either fails the copies are
// deleted again, if need be later. readBack also compares what the storage has with what was sent.
func (s *Service) Put(ctx context.Context, companyID, storageID string, copies []Incoming, readBack bool, record func(tx *sql.Tx) error) (err error) {
	to, err := s.open(ctx, s.db.Read, companyID, storageID)
	if err != nil {
		return err
	}
	left := leftovers{CompanyID: companyID, StorageID: storageID}
	for _, c := range copies {
		left.Keys = append(left.Keys, c.Key)
	}
	// The job is there first, so that nothing is left behind when this program stops half way. A storage with such a
	// job cannot be removed.
	job := dropJob + ":" + rand.Text()
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := s.open(ctx, tx, companyID, storageID); err != nil {
			return err
		}
		return jobs.Add(ctx, tx, dropJob, job, left, s.now().Add(longestPut))
	})
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			s.giveUp(ctx, job, left, err)
		}
	}()
	for _, c := range copies {
		if err := to.Put(ctx, c.Key, c.Body, c.Size, c.Type); err != nil {
			return err
		}
	}
	if readBack {
		for _, c := range copies {
			file, err := s.fetch(ctx, to, c.Copy)
			if errors.Is(err, storage.ErrNotFound) {
				return &storage.Problem{Step: storage.Reading, Kind: storage.Changed}
			}
			if err != nil {
				return err
			}
			file.Close()
		}
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		waits, err := jobs.Cancel(ctx, tx, job)
		if err != nil {
			return err
		}
		if !waits {
			return errors.New("the copies took too long to arrive, and are deleted")
		}
		return record(tx)
	})
}

// leftovers are copies that may be in a storage without a file that has them.
type leftovers struct {
	CompanyID string   `json:"companyId"`
	StorageID string   `json:"storageId"`
	Keys      []string `json:"keys"`
}

// giveUp deletes the copies of a file that did not get in. Where the storage does not work the job does it later.
func (s *Service) giveUp(ctx context.Context, job string, left leftovers, why error) {
	// Also when the request has ended: nothing else knows about these copies.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var problem *storage.Problem
	deleted := !errors.As(why, &problem) && s.dropAll(ctx, left) == nil
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		if deleted {
			_, err := jobs.Cancel(ctx, tx, job)
			return err
		}
		return jobs.Hurry(ctx, tx, job, s.now())
	})
	if err != nil {
		s.log.Error("copies that are not used stay a while longer", "job", job, "error", err)
	}
	if s.queue != nil {
		s.queue.Wake()
	}
}

func (s *Service) drop(ctx context.Context, payload []byte) error {
	var left leftovers
	if err := json.Unmarshal(payload, &left); err != nil {
		return err
	}
	return s.dropAll(ctx, left)
}

// dropAll deletes the copies that no file has.
func (s *Service) dropAll(ctx context.Context, left leftovers) error {
	from, err := s.open(ctx, s.db.Read, left.CompanyID, left.StorageID)
	if err != nil {
		return err
	}
	for _, key := range left.Keys {
		var used bool
		if err := s.db.Read.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM file_copies WHERE storage_id = ? AND key = ?)`, left.StorageID, key).Scan(&used); err != nil {
			return err
		}
		if used {
			continue
		}
		if err := from.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// PutIn stores copies as a part of a transaction, which waits for it. It is for the sample data only.
func (s *Service) PutIn(ctx context.Context, tx *sql.Tx, companyID string, copies []Incoming) (storageID string, err error) {
	storageID, err = Active(ctx, tx, companyID)
	if err != nil {
		return "", err
	}
	to, err := s.open(ctx, tx, companyID, storageID)
	if err != nil {
		return "", err
	}
	for _, c := range copies {
		if err := to.Put(ctx, c.Key, c.Body, c.Size, c.Type); err != nil {
			return "", err
		}
	}
	return storageID, nil
}

// Stored is a copy of a file with the storage that has it.
type Stored struct {
	Copy
	FileID, StorageID string
}

// Delete deletes copies of files that were taken away, and has forget take each out of the database. A storage that
// does not work does not keep the others waiting.
func (s *Service) Delete(ctx context.Context, companyID string, copies []Stored, forget func(Stored) error) error {
	broken := map[string]error{}
	for _, c := range copies {
		if broken[c.StorageID] != nil {
			continue
		}
		from, err := s.open(ctx, s.db.Read, companyID, c.StorageID)
		if err == nil {
			err = from.Delete(ctx, c.Key)
		}
		if err != nil {
			broken[c.StorageID] = fmt.Errorf("storage %s: %w", c.StorageID, err)
			continue
		}
		if err := forget(c); err != nil {
			return err
		}
	}
	var all []error
	for _, err := range broken {
		all = append(all, err)
	}
	return errors.Join(all...)
}
