// Package db opens the database and brings it up to date.
package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"

	"audit/internal/model"
	"audit/internal/scoring"
	"audit/migrations"
)

// DB is one SQLite file. SQLite takes one writer at a time, so writes queue here on one connection
// instead of failing as busy, and reads never wait for them.
type DB struct {
	Write *sql.DB
	Read  *sql.DB
}

// Queryer is what a query needs: a pool or a transaction.
type Queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const readers = 8

func init() {
	// SQLite's own lower() leaves letters such as É alone, so a search uses this one.
	sqlite.MustRegisterDeterministicScalarFunction("fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, _ := args[0].(string)
		return strings.ToLower(text), nil
	})
	// For rows that the database makes itself.
	sqlite.MustRegisterScalarFunction("new_id", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		id, err := uuid.NewV7()
		return id.String(), err
	})
	sqlite.MustRegisterDeterministicScalarFunction("judged", 2, judged)
}

// judged takes the content of a checklist and the answers by question, both as JSON, and returns a list with an entry for
// every question that was asked: its id, that of its section, and 1 or 0 for passed, failed, not applicable and critical.
func judged(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	var content model.Content
	var answers model.Answers
	for i, into := range []any{&content, &answers} {
		text, _ := args[i].(string)
		if err := json.Unmarshal([]byte(text), into); err != nil {
			return nil, err
		}
	}
	is := func(yes bool) int {
		if yes {
			return 1
		}
		return 0
	}
	rows := [][]any{}
	for _, j := range scoring.Each(content, answers) {
		rows = append(rows, []any{j.QuestionID, j.SectionID, is(j.How == scoring.Passed), is(j.How == scoring.Failed), is(j.How == scoring.NotApplicable), is(j.Critical)})
	}
	body, err := json.Marshal(rows)
	return string(body), err
}

// Open opens the database in dir, making both when they are missing. The folder is for this user only.
func Open(ctx context.Context, dir string) (*DB, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("make the data folder: %w", err)
	}
	path, err := filepath.Abs(filepath.Join(dir, "audit.db"))
	if err != nil {
		return nil, err
	}
	// recursive_triggers makes INSERT OR REPLACE fire the delete trigger that protects published versions.
	pragmas := []string{"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(NORMAL)", "foreign_keys(1)", "recursive_triggers(1)"}
	open := func(query url.Values, connections int) (*sql.DB, error) {
		address := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}
		pool, err := sql.Open("sqlite", address.String())
		if err != nil {
			return nil, err
		}
		pool.SetMaxOpenConns(connections)
		pool.SetMaxIdleConns(connections)
		if err := pool.PingContext(ctx); err != nil {
			pool.Close()
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
		return pool, nil
	}
	write, err := open(url.Values{"_pragma": pragmas, "_txlock": {"immediate"}}, 1)
	if err != nil {
		return nil, err
	}
	read, err := open(url.Values{"_pragma": append(pragmas, "query_only(1)")}, readers)
	if err != nil {
		write.Close()
		return nil, err
	}
	return &DB{Write: write, Read: read}, nil
}

// Migrate applies every change the database does not have yet and returns how many there were.
func (d *DB) Migrate(ctx context.Context) (int, error) {
	provider, err := goose.NewProvider(goose.DialectSQLite3, d.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return 0, err
	}
	applied, err := provider.Up(ctx)
	if err != nil {
		return 0, fmt.Errorf("migrate: %w", err)
	}
	return len(applied), nil
}

// Versions returns the newest change that the database has, and the newest that this program knows.
func (d *DB) Versions(ctx context.Context) (has, knows int64, err error) {
	provider, err := goose.NewProvider(goose.DialectSQLite3, d.Write, migrations.Files, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return 0, 0, err
	}
	return provider.GetVersions(ctx)
}

// CopyTo writes the whole database as it is at this moment to a new file at path. Others can read and write it meanwhile.
func (d *DB) CopyTo(ctx context.Context, path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	conn, err := d.Read.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driver any) error {
		copying, err := driver.(interface {
			NewBackup(address string) (*sqlite.Backup, error)
		}).NewBackup((&url.URL{Scheme: "file", Path: path}).String())
		if err != nil {
			return err
		}
		_, err = copying.Step(-1) // all pages at once, in one read
		return errors.Join(err, copying.Finish())
	})
}

// Tx runs work in one write transaction: all of it is kept, or none.
func (d *DB) Tx(ctx context.Context, work func(tx *sql.Tx) error) error {
	tx, err := d.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) Close() error {
	return errors.Join(d.Read.Close(), d.Write.Close())
}

const timeLayout = "2006-01-02T15:04:05.000Z"

// Time writes a time the way every table holds it.
func Time(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// List writes ids down for json_each.
func List(ids []string) string {
	if len(ids) == 0 {
		return `[]`
	}
	body, _ := json.Marshal(ids) // a list of texts cannot fail
	return string(body)
}

// ParseTime reads a time a table holds.
func ParseTime(s string) (time.Time, error) {
	return time.Parse(timeLayout, s)
}
