package store

import (
	"context"
	"path/filepath"
	"regexp"
	"testing"
)

var restoreNumberFormat = regexp.MustCompile(`^[0-9a-f]{32}$`)

func restoreNumber(t *testing.T, store *Store) string {
	t.Helper()
	number, err := store.RestoreNumber(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return number
}

func TestOpenGivesADatabaseARestoreNumber(t *testing.T) {
	store := openStore(t)

	if number := restoreNumber(t, store); !restoreNumberFormat.MatchString(number) {
		t.Errorf("restore number = %q, want 32 lowercase hex digits", number)
	}
}

func TestEachNewDatabaseGetsADifferentRestoreNumber(t *testing.T) {
	first := restoreNumber(t, openStore(t))
	second := restoreNumber(t, openStore(t))

	if first == second {
		t.Errorf("both databases have restore number %q", first)
	}
}

func TestRestoreNumberStaysAcrossReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	numbers := make([]string, 2)
	for index := range numbers {
		store, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		numbers[index] = restoreNumber(t, store)
		store.Close()
	}

	if numbers[0] == "" || numbers[0] != numbers[1] {
		t.Errorf("restore numbers = %q, want the same number twice", numbers)
	}
}

func TestNewRestoreNumberReplacesIt(t *testing.T) {
	store := openStore(t)
	before := restoreNumber(t, store)

	if err := store.NewRestoreNumber(context.Background()); err != nil {
		t.Fatal(err)
	}

	after := restoreNumber(t, store)
	if !restoreNumberFormat.MatchString(after) || after == before {
		t.Errorf("restore number = %q after %q, want a different 32 hex digits", after, before)
	}
}
