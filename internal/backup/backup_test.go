package backup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/lock"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

var today = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

type fixture struct {
	directory string
	rows      *store.Store
	blobs     *blob.FS
	device    store.DeviceID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	directory := t.TempDir()
	rows := open(t, filepath.Join(directory, "rlp.sqlite"))
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("token hash"), today)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{directory: directory, rows: rows, blobs: blob.NewFS(filepath.Join(directory, "blobs")), device: device}
}

func open(t *testing.T, path string) *store.Store {
	t.Helper()
	rows, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })
	return rows
}

// givenSpeaker stores a made-up speaker and returns their id.
func (f fixture) givenSpeaker(t *testing.T) string {
	t.Helper()
	speaker := recordtest.Speaker()
	if _, err := f.rows.PutSpeaker(context.Background(), f.device, speaker, today); err != nil {
		t.Fatal(err)
	}
	return speaker.Speaker
}

func (f fixture) keys(t *testing.T) []string {
	t.Helper()
	keys, err := f.blobs.List(context.Background(), "backups/")
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func (f fixture) put(t *testing.T, key string) {
	t.Helper()
	if err := f.blobs.Put(context.Background(), key, bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
}

func holds(t *testing.T, rows *store.Store, speaker string) bool {
	t.Helper()
	contents, err := rows.Contents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(contents.Speakers, func(held store.SpeakerContent) bool { return held.Row.Speaker == speaker })
}

// keep prepares a restored copy by leaving it as it is.
func keep(context.Context, string) error { return nil }

func TestTakeStoresTodaysCopyOfTheDatabase(t *testing.T) {
	f := newFixture(t)
	speaker := f.givenSpeaker(t)

	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t); !slices.Equal(keys, []string{"backups/2026-12-15.sqlite"}) {
		t.Fatalf("backups = %v, want today's", keys)
	}
	restored := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := Restore(context.Background(), f.blobs, "2026-12-15", restored, keep); err != nil {
		t.Fatal(err)
	}
	if !holds(t, open(t, restored), speaker) {
		t.Error("the backup does not hold the speaker")
	}
}

func TestTakeLeavesNoCopyBehind(t *testing.T) {
	f := newFixture(t)

	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(f.directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "blobs" && !slices.Contains([]string{"rlp.sqlite", "rlp.sqlite-wal", "rlp.sqlite-shm"}, entry.Name()) {
			t.Errorf("left %s behind", entry.Name())
		}
	}
}

func TestTakeTwiceInADayReplacesTheFirst(t *testing.T) {
	f := newFixture(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	speaker := f.givenSpeaker(t)

	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}

	restored := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := Restore(context.Background(), f.blobs, "2026-12-15", restored, keep); err != nil {
		t.Fatal(err)
	}
	if !holds(t, open(t, restored), speaker) {
		t.Error("the second backup did not replace the first")
	}
}

func TestPruneDeletesBackupsThirtyDaysOld(t *testing.T) {
	f := newFixture(t)
	f.put(t, "backups/2026-11-14.sqlite")
	f.put(t, "backups/2026-11-15.sqlite")
	f.put(t, "backups/2026-11-16.sqlite")
	f.put(t, "backups/2026-12-15.sqlite")

	if err := Prune(context.Background(), f.blobs, today); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t); !slices.Equal(keys, []string{"backups/2026-11-16.sqlite", "backups/2026-12-15.sqlite"}) {
		t.Errorf("backups = %v, want those from the last 30 days", keys)
	}
}

func TestPruneLeavesWhatItDidNotName(t *testing.T) {
	f := newFixture(t)
	f.put(t, "backups/notes.txt")

	if err := Prune(context.Background(), f.blobs, today); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t); !slices.Equal(keys, []string{"backups/notes.txt"}) {
		t.Errorf("backups = %v, want notes.txt kept", keys)
	}
}

func TestDaysListsEachBackupOldestFirst(t *testing.T) {
	f := newFixture(t)
	f.put(t, "backups/2026-12-15.sqlite")
	f.put(t, "backups/2026-12-14.sqlite")
	f.put(t, "backups/notes.txt")

	days, err := Days(context.Background(), f.blobs)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(days, []string{"2026-12-14", "2026-12-15"}) {
		t.Errorf("days = %v, want 2026-12-14 and 2026-12-15", days)
	}
}

func TestRestoreReplacesTheDatabaseAndDiscardsItsLog(t *testing.T) {
	f := newFixture(t)
	backedUp := f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	current, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	current.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(path+suffix, []byte("stale"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := Restore(context.Background(), f.blobs, "2026-12-15", path, keep); err != nil {
		t.Fatal(err)
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s kept: %v", suffix, err)
		}
	}
	if !holds(t, open(t, path), backedUp) {
		t.Error("the restored database does not hold the backed-up speaker")
	}
}

func TestRestoreOfAMissingDayLeavesTheDatabase(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := os.WriteFile(path, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := Restore(context.Background(), f.blobs, "2026-12-14", path, keep)

	if !errors.Is(err, ErrNoBackup) {
		t.Errorf("error = %v, want ErrNoBackup", err)
	}
	if content, _ := os.ReadFile(path); string(content) != "current" {
		t.Error("the database was changed")
	}
}

func TestRestoreRefusesADayThatIsNotADate(t *testing.T) {
	f := newFixture(t)

	err := Restore(context.Background(), f.blobs, "../rlp", filepath.Join(t.TempDir(), "rlp.sqlite"), keep)

	if !errors.Is(err, ErrNoBackup) {
		t.Errorf("error = %v, want ErrNoBackup", err)
	}
}

func TestRestorePreparesTheCopyBeforeItReplacesTheDatabase(t *testing.T) {
	f := newFixture(t)
	backedUp := f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := os.WriteFile(path, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepare := func(ctx context.Context, restored string) error {
		if content, _ := os.ReadFile(path); string(content) != "current" {
			t.Error("the database was replaced before the copy was prepared")
		}
		rows, err := store.Open(ctx, restored)
		if err != nil {
			return err
		}
		defer rows.Close()
		return rows.ReplayWithdrawal(ctx, backedUp, today)
	}

	if err := Restore(context.Background(), f.blobs, "2026-12-15", path, prepare); err != nil {
		t.Fatal(err)
	}

	if holds(t, open(t, path), backedUp) {
		t.Error("what the copy was prepared with is not in the restored database")
	}
}

func TestRestoreWhoseCopyCannotBePreparedLeavesTheDatabase(t *testing.T) {
	f := newFixture(t)
	f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := os.WriteFile(path, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("made-up failure")

	err := Restore(context.Background(), f.blobs, "2026-12-15", path, func(context.Context, string) error { return refused })

	if !errors.Is(err, refused) {
		t.Errorf("error = %v, want the preparation's", err)
	}
	if content, _ := os.ReadFile(path); string(content) != "current" {
		t.Error("the database was replaced")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".restore-*")); len(leftovers) != 0 {
		t.Errorf("left behind: %v", leftovers)
	}
}

func TestRestoreRefusesACopyItsPreparationLeftOpen(t *testing.T) {
	f := newFixture(t)
	f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := os.WriteFile(path, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	leaveOpen := func(ctx context.Context, restored string) error {
		rows, err := store.Open(ctx, restored)
		if err != nil {
			return err
		}
		t.Cleanup(func() { rows.Close() })
		return rows.ReplayWithdrawal(ctx, "spk-000000", today)
	}

	err := Restore(context.Background(), f.blobs, "2026-12-15", path, leaveOpen)

	if !errors.Is(err, ErrCopyLeftOpen) {
		t.Errorf("error = %v, want ErrCopyLeftOpen", err)
	}
	if content, _ := os.ReadFile(path); string(content) != "current" {
		t.Error("the database was replaced")
	}
}

func TestRestoreRefusesACopyReplacedWhileItWasPrepared(t *testing.T) {
	f := newFixture(t)
	f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	if err := os.WriteFile(path, []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	replace := func(ctx context.Context, restored string) error {
		if err := os.Remove(restored); err != nil {
			return err
		}
		rows, err := store.Open(ctx, restored)
		if err != nil {
			return err
		}
		return rows.Close()
	}

	err := Restore(context.Background(), f.blobs, "2026-12-15", path, replace)

	if !errors.Is(err, ErrCopyReplaced) {
		t.Errorf("error = %v, want ErrCopyReplaced", err)
	}
	if content, _ := os.ReadFile(path); string(content) != "current" {
		t.Error("the database was replaced")
	}
}

func TestRemoveInterruptedDeletesOnlyARestoresCopy(t *testing.T) {
	directory := t.TempDir()
	kept := []string{"rlp.sqlite", "rlp.sqlite-wal", "rlp.sqlite-shm", ".other", "restore-1.sqlite"}
	removed := []string{".restore-1.sqlite", ".restore-1.sqlite-wal", ".restore-1.sqlite-shm"}
	for _, name := range append(slices.Clone(kept), removed...) {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := RemoveInterrupted(filepath.Join(directory, "rlp.sqlite")); err != nil {
		t.Fatal(err)
	}

	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(directory, name)); err != nil {
			t.Errorf("%s deleted: %v", name, err)
		}
	}
	for _, name := range removed {
		if _, err := os.Stat(filepath.Join(directory, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s kept: %v", name, err)
		}
	}
}

// givenInterruptedBackup leaves in directory the copy a backup killed part-way would, and returns its path.
func givenInterruptedBackup(t *testing.T, directory string) string {
	t.Helper()
	copied, err := os.MkdirTemp(directory, ".backup-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copied, "rlp.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return copied
}

func TestRemoveInterruptedDeletesABackupsCopy(t *testing.T) {
	directory := t.TempDir()
	copied := givenInterruptedBackup(t, directory)

	if err := RemoveInterrupted(filepath.Join(directory, "rlp.sqlite")); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(copied); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the backup's copy was kept: %v", err)
	}
}

func TestRemoveInterruptedLeavesABackupsCopyStillBeingWritten(t *testing.T) {
	directory := t.TempDir()
	copied := givenInterruptedBackup(t, directory)
	held, err := lock.Take(filepath.Join(copied, lockName))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	if err := RemoveInterrupted(filepath.Join(directory, "rlp.sqlite")); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(copied, "rlp.sqlite")); err != nil {
		t.Errorf("the copy being written was deleted: %v", err)
	}
}

// removingCopier removes interrupted copies while it writes its own, as a server starting during a backup would.
type removingCopier struct {
	rows     Copier
	database string
}

func (c removingCopier) CopyTo(ctx context.Context, path string) error {
	if err := c.rows.CopyTo(ctx, path); err != nil {
		return err
	}
	return RemoveInterrupted(c.database)
}

func TestTakeKeepsItsCopyFromRemoveInterrupted(t *testing.T) {
	f := newFixture(t)
	copier := removingCopier{rows: f.rows, database: filepath.Join(f.directory, "rlp.sqlite")}

	if err := Take(context.Background(), copier, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t); !slices.Equal(keys, []string{"backups/2026-12-15.sqlite"}) {
		t.Fatalf("backups = %v, want today's", keys)
	}
}

// givenDatabaseWithLog leaves at path a database whose made-up speaker is held only in its write-ahead log, as a killed server would, and returns the speaker's id.
func givenDatabaseWithLog(t *testing.T, path string) string {
	t.Helper()
	running := filepath.Join(t.TempDir(), "rlp.sqlite")
	rows := open(t, running)
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("token hash"), today)
	if err != nil {
		t.Fatal(err)
	}
	speaker := recordtest.Speaker()
	if _, err := rows.PutSpeaker(context.Background(), device, speaker, today); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal"} {
		content, err := os.ReadFile(running + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+suffix, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	withoutLog := filepath.Join(t.TempDir(), "rlp.sqlite")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(withoutLog, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if holds(t, open(t, withoutLog), speaker.Speaker) {
		t.Fatal("the speaker is in the database file, not only in its log")
	}
	return speaker.Speaker
}

func TestRestoreWhoseRenameFailsLeavesTheDatabaseWithWhatItsLogHeld(t *testing.T) {
	f := newFixture(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	logged := givenDatabaseWithLog(t, path)
	failed := errors.New("made-up rename failure")
	rename = func(string, string) error { return failed }
	t.Cleanup(func() { rename = os.Rename })

	err := Restore(context.Background(), f.blobs, "2026-12-15", path, keep)

	if !errors.Is(err, failed) {
		t.Errorf("error = %v, want the rename's", err)
	}
	if !holds(t, open(t, path), logged) {
		t.Error("the database lost what its log held")
	}
}

func TestRestoreReplacesADatabaseTooDamagedToRead(t *testing.T) {
	f := newFixture(t)
	backedUp := f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	open(t, path).Close()
	damaged, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := damaged.WriteAt(bytes.Repeat([]byte{0xff}, 100), 0); err != nil {
		t.Fatal(err)
	}
	if err := damaged.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-wal", []byte("made-up log"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Restore(context.Background(), f.blobs, "2026-12-15", path, keep); err != nil {
		t.Fatal(err)
	}

	if !holds(t, open(t, path), backedUp) {
		t.Error("the restored database does not hold the backed-up speaker")
	}
}

func TestRestoreRefusesWhileTheDatabaseIsBeingRead(t *testing.T) {
	f := newFixture(t)
	backedUp := f.givenSpeaker(t)
	if err := Take(context.Background(), f.rows, f.blobs, f.directory, today); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	logged := givenDatabaseWithLog(t, path)
	reader, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	reading, err := reader.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var tables int
	if err := reading.QueryRow("SELECT count(*) FROM sqlite_master").Scan(&tables); err != nil {
		t.Fatal(err)
	}

	err = Restore(context.Background(), f.blobs, "2026-12-15", path, keep)

	if err == nil {
		t.Error("restore succeeded, want it refused while the database is read")
	}
	if _, err := os.Stat(path + "-wal"); err != nil {
		t.Errorf("the log was removed: %v", err)
	}
	reading.Rollback()
	reader.Close()
	rows := open(t, path)
	if !holds(t, rows, logged) || holds(t, rows, backedUp) {
		t.Error("the database was replaced")
	}
}
