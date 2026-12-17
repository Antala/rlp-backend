package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
)

// withdrawals are the ways a speaker's rows are deleted.
var withdrawals = map[string]func(store *Store, device DeviceID, speaker record.Speaker) error{
	"by their device": func(store *Store, device DeviceID, speaker record.Speaker) error {
		_, err := store.PutSpeaker(context.Background(), device, recordtest.Withdrawal(speaker), today)
		return err
	},
	"by an officer": func(store *Store, _ DeviceID, speaker record.Speaker) error {
		return store.WithdrawSpeaker(context.Background(), speaker.Speaker, officerWithdrawal(speaker.Speaker))
	},
	"by a replay": func(store *Store, _ DeviceID, speaker record.Speaker) error {
		return store.ReplayWithdrawal(context.Background(), speaker.Speaker, today)
	},
}

// givenText stores a speaker whose recording holds a made-up text found nowhere else, and returns the speaker and the text.
func givenText(t *testing.T, store *Store, device DeviceID) (record.Speaker, string) {
	t.Helper()
	speaker := recordtest.Speaker()
	recording := recordtest.Recording(speaker.Speaker)
	recording.Text = "made-up-" + recordtest.RecordingID()
	givenSpeaker(t, store, device, speaker)
	givenRecording(t, store, device, recording)
	return speaker, recording.Text
}

// checkpoint moves the log into the database file, as SQLite does once the log grows.
func checkpoint(t *testing.T, store *Store) {
	t.Helper()
	if _, err := store.database.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
}

func expectNoText(t *testing.T, path, text string) {
	t.Helper()
	for _, file := range []string{path, path + "-wal"} {
		content, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(content, []byte(text)) {
			t.Errorf("%s holds the withdrawn text", filepath.Base(file))
		}
	}
}

func TestWithdrawalLeavesNoTextInTheClosedDatabase(t *testing.T) {
	for name, withdraw := range withdrawals {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rlp.sqlite")
			store, err := Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			device := createDevice(t, store, "Phone 1")
			speaker, text := givenText(t, store, device)
			checkpoint(t, store)

			err = withdraw(store, device, speaker)
			store.Close()
			if err != nil {
				t.Fatal(err)
			}

			expectNoText(t, path, text)
		})
	}
}

func TestWithdrawalLeavesNoTextInTheOpenDatabase(t *testing.T) {
	for name, withdraw := range withdrawals {
		for place, checkpointed := range map[string]bool{"from the log": false, "from the file": true} {
			t.Run(name+" "+place, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "rlp.sqlite")
				store, err := Open(context.Background(), path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { store.Close() })
				device := createDevice(t, store, "Phone 1")
				speaker, text := givenText(t, store, device)
				if checkpointed {
					checkpoint(t, store)
				}

				if err := withdraw(store, device, speaker); err != nil {
					t.Fatal(err)
				}

				expectNoText(t, path, text)
			})
		}
	}
}

// holdReader keeps a read transaction open on the database at path, which stops the log from being emptied, until the returned function is called.
func holdReader(t *testing.T, path string) (release func()) {
	t.Helper()
	database, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	transaction, err := database.Begin()
	if err != nil {
		database.Close()
		t.Fatal(err)
	}
	var devices int
	if err := transaction.QueryRow("SELECT count(*) FROM devices").Scan(&devices); err != nil {
		transaction.Rollback()
		database.Close()
		t.Fatal(err)
	}
	return func() {
		transaction.Rollback()
		database.Close()
	}
}

func TestWithdrawalSucceedsWhileAReaderHoldsTheLog(t *testing.T) {
	for name, withdraw := range withdrawals {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "rlp.sqlite")
			store, err := Open(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { store.Close() })
			device := createDevice(t, store, "Phone 1")
			speaker, text := givenText(t, store, device)
			release := holdReader(t, path)

			err = withdraw(store, device, speaker)
			release()
			if err != nil {
				t.Fatalf("withdrawal failed: %v", err)
			}

			if err := store.EmptyLog(context.Background()); err != nil {
				t.Fatal(err)
			}
			expectNoText(t, path, text)
		})
	}
}

func TestEmptyLogFailsWhileAReaderHoldsTheLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	createDevice(t, store, "Phone 1")
	release := holdReader(t, path)
	defer release()

	if err := store.EmptyLog(context.Background()); err == nil {
		t.Error("emptied the log while a reader held it")
	}
}
