package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

func backupPath(env environment, day string) string {
	return filepath.Join(env["RLP_DATA"], "blobs", "backups", day+".sqlite")
}

func today() string {
	return time.Now().UTC().Format(time.DateOnly)
}

// givenHeldSpeaker stores a made-up speaker from a new device, closing the database again, and returns the speaker's id.
func givenHeldSpeaker(t *testing.T, env environment) string {
	t.Helper()
	rows, err := store.Open(context.Background(), filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte(recordtest.SpeakerID()), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	speaker := recordtest.Speaker()
	if _, err := rows.PutSpeaker(context.Background(), device, speaker, time.Now()); err != nil {
		t.Fatal(err)
	}
	return speaker.Speaker
}

func withdrawnSpeakers(t *testing.T, env environment) []string {
	t.Helper()
	rows, err := store.Open(context.Background(), filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	withdrawn, err := rows.WithdrawnSpeakers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return withdrawn
}

func TestBackupStoresTodaysCopy(t *testing.T) {
	env := newEnvironment(t)

	status, _, errorOutput := runCommand(t, env, "backup")

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	if _, err := os.Stat(backupPath(env, today())); err != nil {
		t.Errorf("no backup for today: %v", err)
	}
}

func TestBackupDeletesBackupsThirtyDaysOld(t *testing.T) {
	env := newEnvironment(t)
	old := backupPath(env, time.Now().UTC().AddDate(0, 0, -30).Format(time.DateOnly))
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}

	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("a 30-day-old backup is kept: %v", err)
	}
}

func TestRestoreReplaysWithdrawalsMadeSinceTheBackup(t *testing.T) {
	env := newEnvironment(t)
	speaker := givenHeldSpeaker(t, env)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	if status, _, errorOutput := runCommand(t, env, "withdraw", speaker); status != 0 {
		t.Fatalf("withdraw: status %d: %s", status, errorOutput)
	}

	status, output, errorOutput := runCommand(t, env, "restore", today())

	if status != 0 {
		t.Fatalf("restore: status %d: %s", status, errorOutput)
	}
	if !strings.Contains(output, "replayed 1 withdrawal") {
		t.Errorf("output = %q, want 1 withdrawal replayed", output)
	}
	if withdrawn := withdrawnSpeakers(t, env); !slices.Equal(withdrawn, []string{speaker}) {
		t.Errorf("withdrawn = %v, want %s", withdrawn, speaker)
	}
}

func TestRestoreWithoutADayListsTheBackups(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}

	status, _, errorOutput := runCommand(t, env, "restore")

	if status != 2 || !strings.Contains(errorOutput, today()) {
		t.Errorf("status %d, output %q; want 2 listing today", status, errorOutput)
	}
}

func TestRestoreOfADayWithNoBackupFails(t *testing.T) {
	status, _, errorOutput := runCommand(t, newEnvironment(t), "restore", "2026-01-01")

	if status != 1 || !strings.Contains(errorOutput, "no backup") {
		t.Errorf("status %d, output %q; want 1 saying there is no backup", status, errorOutput)
	}
}

func TestServeReplaysWithdrawalsBeforeServing(t *testing.T) {
	env := newEnvironment(t)
	speaker := givenHeldSpeaker(t, env)
	marker := filepath.Join(env["RLP_DATA"], "blobs", "withdrawals", speaker)
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	startServe(t, env)

	if withdrawn := withdrawnSpeakers(t, env); !slices.Equal(withdrawn, []string{speaker}) {
		t.Errorf("withdrawn = %v, want %s", withdrawn, speaker)
	}
}

func TestServeTakesABackupOnStarting(t *testing.T) {
	env := newEnvironment(t)

	startServe(t, env)

	for range 100 {
		if _, err := os.Stat(backupPath(env, today())); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no backup for today")
}

func TestRestoreThatCannotBeRecordedLeavesTheDatabase(t *testing.T) {
	env := newEnvironment(t)
	speaker := givenHeldSpeaker(t, env)
	failAuditEntries(t, env, true)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	failAuditEntries(t, env, false)
	if status, _, errorOutput := runCommand(t, env, "withdraw", speaker); status != 0 {
		t.Fatalf("withdraw: status %d: %s", status, errorOutput)
	}

	status, _, _ := runCommand(t, env, "restore", today())

	if status == 0 {
		t.Fatal("restore succeeded, want it refused")
	}
	if actions := auditActions(t, env); !slices.Equal(actions, []string{"speaker-withdraw"}) {
		t.Errorf("audit log = %v, want the database as it was before the restore", actions)
	}
}

func TestRestoreThatCannotBeRecordedKeepsTheRestoreNumber(t *testing.T) {
	env := newEnvironment(t)
	before := restoreNumber(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	failAuditEntries(t, env, true)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}

	status, _, _ := runCommand(t, env, "restore", today())

	if status == 0 {
		t.Fatal("restore succeeded, want it refused")
	}
	if after := restoreNumber(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite")); after != before {
		t.Errorf("restore number = %q, want %q as before the restore", after, before)
	}
}

func TestRestoreGivesTheDatabaseANewRestoreNumber(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	before := restoreNumber(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite"))

	if status, _, errorOutput := runCommand(t, env, "restore", today()); status != 0 {
		t.Fatalf("restore: status %d: %s", status, errorOutput)
	}

	after := restoreNumber(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	backedUp := restoreNumber(t, backupPath(env, today()))
	if after == before || after == backedUp {
		t.Errorf("restore number = %q, want one different from %q before and %q in the backup", after, before, backedUp)
	}
}

// restoreNumber reads the restore number of the database at path.
func restoreNumber(t *testing.T, path string) string {
	t.Helper()
	rows, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	number, err := rows.RestoreNumber(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return number
}

func TestRestoreIsRecorded(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}

	if status, _, errorOutput := runCommand(t, env, "restore", today()); status != 0 {
		t.Fatalf("restore: status %d: %s", status, errorOutput)
	}

	if actions := auditActions(t, env); !slices.Equal(actions, []string{"database-restore"}) {
		t.Errorf("audit log = %v, want the restore", actions)
	}
}

// failAuditEntries makes every insert into the audit log fail, or lets them succeed again.
func failAuditEntries(t *testing.T, env environment, fail bool) {
	t.Helper()
	database, err := sql.Open("sqlite", "file:"+filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	statement := "DROP TRIGGER audit_fails"
	if fail {
		statement = "CREATE TRIGGER audit_fails BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'made-up audit failure'); END"
	}
	if _, err := database.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

// auditActions lists the audit log's actions, newest first.
func auditActions(t *testing.T, env environment) []string {
	t.Helper()
	rows, err := store.Open(context.Background(), filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	entries, err := rows.AuditLog(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, entry := range entries {
		actions = append(actions, entry.Action)
	}
	return actions
}

// givenInterruptedRestore leaves the files a restore killed part-way would, and returns their paths.
func givenInterruptedRestore(t *testing.T, env environment) []string {
	t.Helper()
	var paths []string
	for _, suffix := range []string{"", "-wal", "-shm"} {
		path := filepath.Join(env["RLP_DATA"], ".restore-123.sqlite"+suffix)
		if err := os.WriteFile(path, []byte("made-up copy"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return paths
}

func expectRemoved(t *testing.T, paths []string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s kept: %v", filepath.Base(path), err)
		}
	}
}

func TestServeRemovesTheCopyOfAnInterruptedRestore(t *testing.T) {
	env := newEnvironment(t)
	if err := os.MkdirAll(env["RLP_DATA"], 0o700); err != nil {
		t.Fatal(err)
	}
	leftovers := givenInterruptedRestore(t, env)

	startServe(t, env)

	expectRemoved(t, leftovers)
}

func TestRestoreRemovesTheCopyOfAnInterruptedRestore(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	leftovers := givenInterruptedRestore(t, env)

	if status, _, errorOutput := runCommand(t, env, "restore", today()); status != 0 {
		t.Fatalf("restore: status %d: %s", status, errorOutput)
	}

	expectRemoved(t, leftovers)
}

// givenInterruptedBackup leaves the directory a backup killed part-way would, and returns its path.
func givenInterruptedBackup(t *testing.T, env environment) string {
	t.Helper()
	path := filepath.Join(env["RLP_DATA"], ".backup-123")
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "rlp.sqlite"), []byte("made-up copy"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestServeRemovesTheCopyOfAnInterruptedBackup(t *testing.T) {
	env := newEnvironment(t)
	if err := os.MkdirAll(env["RLP_DATA"], 0o700); err != nil {
		t.Fatal(err)
	}
	leftover := givenInterruptedBackup(t, env)

	startServe(t, env)

	expectRemoved(t, []string{leftover})
}

func TestRestoreRemovesTheCopyOfAnInterruptedBackup(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	leftover := givenInterruptedBackup(t, env)

	if status, _, errorOutput := runCommand(t, env, "restore", today()); status != 0 {
		t.Fatalf("restore: status %d: %s", status, errorOutput)
	}

	expectRemoved(t, []string{leftover})
}

func enrolments(t *testing.T, path string) int {
	t.Helper()
	database, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var total int
	if err := database.QueryRow("SELECT count(*) FROM enrolments").Scan(&total); err != nil {
		t.Fatal(err)
	}
	return total
}

func TestBackupLeavesOutJoinCodes(t *testing.T) {
	env := newEnvironment(t)
	enrolDevice(t, env)

	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}

	if held := enrolments(t, backupPath(env, today())); held != 0 {
		t.Errorf("backup holds %d join codes, want none", held)
	}
	if live := enrolments(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite")); live != 1 {
		t.Errorf("database holds %d join codes, want the live one", live)
	}
}

func TestServeDeletesExpiredJoinCodesOnStarting(t *testing.T) {
	env := newEnvironment(t)
	rows, err := store.Open(context.Background(), filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Minute)
	err = rows.CreateEnrolment(context.Background(), "Phone 1", []byte("made-up code hash"), expired, store.Audit{Action: "device-enrol", Target: "Phone 1", Day: expired})
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}

	startServe(t, env)

	if held := enrolments(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite")); held != 0 {
		t.Errorf("database holds %d expired join codes, want none", held)
	}
}

func TestEachTickDeletesTheJoinCodesExpiredByThen(t *testing.T) {
	env := newEnvironment(t)
	rows, err := store.Open(context.Background(), filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	now := time.Now()
	for index, expiresAt := range []time.Time{now.Add(time.Minute), now.Add(3 * time.Hour)} {
		label := fmt.Sprintf("Phone %d", index+1)
		if err := rows.CreateEnrolment(context.Background(), label, []byte(label), expiresAt, store.Audit{Action: "device-enrol", Target: label, Day: now}); err != nil {
			t.Fatal(err)
		}
	}
	ticks := make(chan time.Time, 1)
	done := make(chan struct{})
	go func() {
		deleteExpiredEnrolmentsOnTick(context.Background(), rows, ticks, slog.New(slog.DiscardHandler))
		close(done)
	}()

	ticks <- now.Add(time.Hour)
	close(ticks)
	<-done

	if held := enrolments(t, filepath.Join(env["RLP_DATA"], "rlp.sqlite")); held != 1 {
		t.Errorf("database holds %d join codes, want only the one not yet expired", held)
	}
}

// givenRestoreUnderway starts a restore of today's backup that waits part-way until finish is called, and finish returns its status.
// The backup is a named pipe, so the restore waits in reading it.
func givenRestoreUnderway(t *testing.T, env environment) (finish func() int) {
	t.Helper()
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	backedUp := backupPath(env, today())
	content, err := os.ReadFile(backedUp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(backedUp); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(backedUp, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		status, _, errorOutput := runCommand(t, env, "restore", today())
		if status != 0 {
			t.Logf("restore: %s", errorOutput)
		}
		done <- status
	}()

	// Opening the pipe to write succeeds only once the restore has opened it to read.
	for range 250 {
		probe, err := os.OpenFile(backedUp, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if errors.Is(err, syscall.ENXIO) {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		// Write through a blocking handle, which the pipe's reader lets open at once.
		pipe, err := os.OpenFile(backedUp, os.O_WRONLY, 0)
		probe.Close()
		if err != nil {
			t.Fatal(err)
		}
		return func() int {
			if _, err := pipe.Write(content); err != nil {
				t.Fatal(err)
			}
			if err := pipe.Close(); err != nil {
				t.Fatal(err)
			}
			return <-done
		}
	}
	t.Fatal("the restore did not read the backup")
	return nil
}

// serveBriefly runs serve on free local ports for a second, and returns its status and error output.
// A server that starts is stopped at the end of the second, and has status 0.
func serveBriefly(t *testing.T, env environment) (int, string) {
	t.Helper()
	env["RLP_LISTEN"] = freeAddress(t)
	env["RLP_ADMIN_LISTEN"] = freeAddress(t)
	env["RLP_ADMIN_URL"] = "http://localhost"
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var errorOutput bytes.Buffer
	status := run(ctx, []string{"serve"}, env.get, &bytes.Buffer{}, &errorOutput)
	return status, errorOutput.String()
}

func expectInUse(t *testing.T, status int, errorOutput string) {
	t.Helper()
	if status != 1 || !strings.Contains(errorOutput, "in use") {
		t.Errorf("status %d, output %q; want 1 saying the data directory is in use", status, errorOutput)
	}
}

func TestServeRefusesToStartWhileARestoreRuns(t *testing.T) {
	env := newEnvironment(t)
	finish := givenRestoreUnderway(t, env)

	status, errorOutput := serveBriefly(t, env)

	if restored := finish(); restored != 0 {
		t.Errorf("restore: status %d", restored)
	}
	expectInUse(t, status, errorOutput)
}

func TestRestoreRefusesToStartWhileAnotherRuns(t *testing.T) {
	env := newEnvironment(t)
	finish := givenRestoreUnderway(t, env)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	if err := os.WriteFile(backupPath(env, yesterday), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	status, _, errorOutput := runCommand(t, env, "restore", yesterday)

	if restored := finish(); restored != 0 {
		t.Errorf("first restore: status %d", restored)
	}
	expectInUse(t, status, errorOutput)
}

func TestRestoreRefusesToStartWhileServeRuns(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	startServe(t, env)

	status, _, errorOutput := runCommand(t, env, "restore", today())

	expectInUse(t, status, errorOutput)
}

func TestServeStartsOnceARestoreHasFinished(t *testing.T) {
	env := newEnvironment(t)
	finish := givenRestoreUnderway(t, env)
	if status := finish(); status != 0 {
		t.Fatalf("restore: status %d", status)
	}

	startServe(t, env)
}

func TestDatabaseCommandsRefuseToStartWhileARestoreRuns(t *testing.T) {
	commands := [][]string{
		{"enrol", "--label", "Phone 2"},
		{"withdraw", "spk-000000"},
		{"admin", "list"},
		{"backup"},
		{"snapshot", "--out", "snapshot.zip"},
	}
	for _, command := range commands {
		t.Run(command[0], func(t *testing.T) {
			env := newEnvironment(t)
			if command[0] == "snapshot" {
				command[2] = filepath.Join(t.TempDir(), command[2])
			}
			finish := givenRestoreUnderway(t, env)

			status, _, errorOutput := runCommand(t, env, command...)

			if restored := finish(); restored != 0 {
				t.Errorf("restore: status %d", restored)
			}
			expectInUse(t, status, errorOutput)
		})
	}
}

func TestRestoreRefusesToStartWhileAnotherCommandRuns(t *testing.T) {
	env := newEnvironment(t)
	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Fatalf("backup: status %d: %s", status, errorOutput)
	}
	held, err := shareDataDirectory(env["RLP_DATA"])
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	status, _, errorOutput := runCommand(t, env, "restore", today())

	expectInUse(t, status, errorOutput)
}

func TestDatabaseCommandsRunAlongsideServe(t *testing.T) {
	env := newEnvironment(t)
	startServe(t, env)

	if status, _, errorOutput := runCommand(t, env, "admin", "list"); status != 0 {
		t.Errorf("admin list: status %d: %s", status, errorOutput)
	}
}
