// Package store keeps the uploaded rows in SQLite: who owns each, and who has withdrawn.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var migrations = readMigrations()

type DeviceID int64

// Result is what an upload changed, as the device API reports it.
type Result string

const (
	Stored    Result = "stored"
	Unchanged Result = "unchanged"
	Withdrawn Result = "withdrawn"
)

var (
	ErrOwnedElsewhere   = errors.New("store: owned by another device")
	ErrSpeakerUnknown   = errors.New("store: speaker unknown")
	ErrRecordingUnknown = errors.New("store: recording unknown")
	ErrSpeakerWithdrawn = errors.New("store: speaker withdrawn")
	ErrUnauthorised     = errors.New("store: unknown, used or expired credential")
	ErrRevoked          = errors.New("store: revoked device")
	ErrDeviceUnknown    = errors.New("store: no such device")
	ErrDamaged          = errors.New("store: damaged database")
)

type Store struct {
	database *sql.DB
}

// querier is a database or a transaction.
type querier interface {
	ExecContext(ctx context.Context, query string, arguments ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, arguments ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, arguments ...any) *sql.Row
}

func readMigrations() []string {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		panic(err)
	}
	statements := make([]string, len(names))
	for index, name := range names {
		content, err := migrationFiles.ReadFile(name)
		if err != nil {
			panic(err)
		}
		statements[index] = string(content)
	}
	return statements
}

// Open opens or creates the database at path and brings its schema up to date.
func Open(ctx context.Context, path string) (*Store, error) {
	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=secure_delete(1)&_pragma=temp_store(2)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	// One connection serialises every write, so no transaction meets SQLITE_BUSY.
	database.SetMaxOpenConns(1)

	if err := migrate(ctx, database); err != nil {
		database.Close()
		return nil, err
	}
	return &Store{database: database}, nil
}

func migrate(ctx context.Context, database *sql.DB) error {
	_, err := inTransaction(ctx, database, func(transaction *sql.Tx) (struct{}, error) {
		var version int
		if err := transaction.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return struct{}{}, err
		}
		for _, statement := range migrations[version:] {
			if _, err := transaction.ExecContext(ctx, statement); err != nil {
				return struct{}{}, err
			}
		}
		_, err := transaction.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations)))
		return struct{}{}, err
	})
	return err
}

func (store *Store) Close() error {
	return store.database.Close()
}

// ClearFreeSpace rewrites the database without its free pages and empties its log, so that neither file holds a row deleted earlier.
// It fails when a reader outlasts the busy timeout.
func (store *Store) ClearFreeSpace(ctx context.Context) error {
	if _, err := store.database.ExecContext(ctx, "VACUUM"); err != nil {
		return err
	}
	return emptyLog(ctx, store.database)
}

// Checkpoint moves what the write-ahead log of the database at path holds into the database file, and empties the log.
// It neither creates nor migrates the database, and nothing else may be writing to it.
// It fails with ErrDamaged when SQLite cannot read the file as a database.
func Checkpoint(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	database, err := sql.Open("sqlite", "file:"+path+"?mode=rw")
	if err != nil {
		return err
	}
	defer database.Close()

	err = emptyLog(ctx, database)
	var failure *sqlite.Error
	if errors.As(err, &failure) && (failure.Code()&0xff == sqlite3.SQLITE_NOTADB || failure.Code()&0xff == sqlite3.SQLITE_CORRUPT) {
		return fmt.Errorf("%w: %v", ErrDamaged, err)
	}
	if err != nil {
		return err
	}
	return database.Close()
}

// EmptyLog moves the write-ahead log into the database file and truncates the log.
// It fails when a reader outlasts the busy timeout.
func (store *Store) EmptyLog(ctx context.Context) error {
	return emptyLog(ctx, store.database)
}

// emptyLog moves the write-ahead log into the database file and truncates the log.
func emptyLog(ctx context.Context, database *sql.DB) error {
	var busy, logged, moved int
	if err := database.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &moved); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("store: the database is in use, so its log could not be emptied")
	}
	return nil
}

// inTransaction commits when work succeeds and rolls back otherwise.
func inTransaction[T any](ctx context.Context, database *sql.DB, work func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer transaction.Rollback()

	result, err := work(transaction)
	if err != nil {
		return zero, err
	}
	return result, transaction.Commit()
}

// inWithdrawal runs work as inTransaction does, then empties the log, whose earlier pages still hold the rows work deleted.
// A log that a reader keeps from emptying waits for the next EmptyLog, so that the committed withdrawal still succeeds.
func inWithdrawal[T any](ctx context.Context, database *sql.DB, work func(*sql.Tx) (T, error)) (T, error) {
	result, err := inTransaction(ctx, database, work)
	if err != nil {
		return result, err
	}
	_ = emptyLog(ctx, database)
	return result, nil
}

func day(date time.Time) string {
	return date.Format(time.DateOnly)
}
