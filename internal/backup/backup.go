// Package backup keeps a daily copy of the database in the blob store for 30 days, and restores one.
package backup

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/lock"
	"github.com/Antala/rlp-backend/internal/store"
)

// ErrNoBackup is a restore of a day that has no backup.
var ErrNoBackup = errors.New("backup: no backup for that day")

// ErrCopyLeftOpen is a restore whose preparation left the restored copy open.
var ErrCopyLeftOpen = errors.New("backup: the restored copy was left open")

// ErrCopyReplaced is a restore whose copy was deleted or replaced while it was prepared.
var ErrCopyReplaced = errors.New("backup: the restored copy was replaced while it was prepared")

const prefix = "backups/"

// copyPattern names the restored copy, beside the database, until it replaces the database.
const copyPattern = ".restore-*.sqlite"

// backupPattern names the directory a backup writes its copy in, beside the database, until the copy is stored.
const backupPattern = ".backup-*"

// lockName is the file in a backup's directory that the backup holds for as long as it writes there.
const lockName = "lock"

// rename puts the restored copy in place of the database.
var rename = os.Rename

// Copier writes a consistent copy of the database to a new file.
type Copier interface {
	CopyTo(ctx context.Context, path string) error
}

func key(day string) string {
	return prefix + day + ".sqlite"
}

// dayOf is the day a backup key names, or false for any other key.
func dayOf(key string) (time.Time, bool) {
	name, found := strings.CutPrefix(key, prefix)
	if !found {
		return time.Time{}, false
	}
	name, found = strings.CutSuffix(name, ".sqlite")
	if !found {
		return time.Time{}, false
	}
	day, err := time.Parse(time.DateOnly, name)
	return day, err == nil
}

// Take stores a copy of the database as today's backup, replacing any taken earlier today.
// The copy is written to directory first, so directory must be writable and hold room for it.
func Take(ctx context.Context, rows Copier, blobs blob.Store, directory string, today time.Time) error {
	temporary, err := os.MkdirTemp(directory, backupPattern)
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	held, err := lock.Take(filepath.Join(temporary, lockName))
	if err != nil {
		return err
	}
	defer held.Close()

	copied := filepath.Join(temporary, "rlp.sqlite")
	if err := rows.CopyTo(ctx, copied); err != nil {
		return err
	}
	file, err := os.Open(copied)
	if err != nil {
		return err
	}
	defer file.Close()
	return blobs.Put(ctx, key(today.UTC().Format(time.DateOnly)), file)
}

// Prune deletes the backups taken 30 or more days before today, so that a withdrawal leaves every backup within 30 days.
func Prune(ctx context.Context, blobs blob.Store, today time.Time) error {
	keys, err := blobs.List(ctx, prefix)
	if err != nil {
		return err
	}
	oldest := today.UTC().Truncate(24*time.Hour).AddDate(0, 0, -29)

	for _, key := range keys {
		day, ok := dayOf(key)
		if !ok || !day.Before(oldest) {
			continue
		}
		if err := blobs.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// Days lists the days that have a backup, oldest first.
func Days(ctx context.Context, blobs blob.Store) ([]string, error) {
	keys, err := blobs.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	days := []string{}
	for _, key := range keys {
		if day, ok := dayOf(key); ok {
			days = append(days, day.Format(time.DateOnly))
		}
	}
	return days, nil
}

// Restore replaces the database at path, and its write-ahead log, with the backup of day, a date such as 2026-12-14.
// Nothing may have the database open, and nothing else may restore it or delete restored copies until Restore returns.
// The restored database holds no withdrawal made after its day until they are replayed.
// prepare is given the path of the restored copy before it replaces the database, and must close it before returning;
// when it fails, the database is left as it was.
func Restore(ctx context.Context, blobs blob.Store, day string, path string, prepare func(ctx context.Context, restored string) error) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return ErrNoBackup
	}
	backup, err := blobs.Open(ctx, key(day))
	if errors.Is(err, blob.ErrNotFound) {
		return ErrNoBackup
	}
	if err != nil {
		return err
	}
	defer backup.Close()

	temporary, err := os.CreateTemp(filepath.Dir(path), copyPattern)
	if err != nil {
		return err
	}
	defer removeDatabase(temporary.Name())
	if err := write(temporary, backup); err != nil {
		return err
	}
	// Hold the copy open while it is prepared, so that a file replacing it cannot be given its inode.
	held, err := os.Open(temporary.Name())
	if err != nil {
		return err
	}
	defer held.Close()
	written, err := held.Stat()
	if err != nil {
		return err
	}
	if err := prepare(ctx, temporary.Name()); err != nil {
		return err
	}
	// Opening a copy that something else deleted creates an empty database in its place.
	prepared, err := os.Stat(temporary.Name())
	if errors.Is(err, fs.ErrNotExist) || err == nil && !os.SameFile(written, prepared) {
		return ErrCopyReplaced
	}
	if err != nil {
		return err
	}
	// A copy still holding a write-ahead log would lose what prepare wrote to it when renamed.
	_, err = os.Stat(temporary.Name() + "-wal")
	if err == nil {
		return ErrCopyLeftOpen
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	// Move the replaced database's log into it, so that it stays whole whatever stops the rename.
	// A database too damaged for SQLite to read cannot take its log, and is replaced as it is.
	err = store.Checkpoint(ctx, path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, store.ErrDamaged) {
		return err
	}
	// A log left from the replaced database would be applied to the restored one.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return rename(temporary.Name(), path)
}

// RemoveInterrupted deletes the copies that a restore or a backup of the database at path left when it was killed part-way, which no withdrawal reaches.
// It leaves the copy of any backup still running. Nothing may be restoring the database.
func RemoveInterrupted(path string) error {
	copies, err := filepath.Glob(filepath.Join(filepath.Dir(path), copyPattern+"*"))
	if err != nil {
		return err
	}
	for _, leftover := range copies {
		if err := os.Remove(leftover); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(path), backupPattern))
	if err != nil {
		return err
	}
	for _, leftover := range backups {
		if err := removeUnheld(leftover); err != nil {
			return err
		}
	}
	return nil
}

// removeUnheld deletes a backup's copy unless the backup still holds it.
func removeUnheld(directory string) error {
	held, err := lock.Take(filepath.Join(directory, lockName))
	if errors.Is(err, lock.ErrHeld) || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer held.Close()
	return os.RemoveAll(directory)
}

func removeDatabase(path string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(path + suffix)
	}
}

func write(file *os.File, content io.Reader) error {
	if _, err := io.Copy(file, content); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
