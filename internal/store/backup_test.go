package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCopyToWritesAConsistentCopyOfEveryRow(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, _ := seed(t, store, device)
	withdrawn, _ := seed(t, store, device)
	officerWithdraws(t, store, withdrawn.Speaker)
	path := filepath.Join(t.TempDir(), "copy.sqlite")

	if err := store.CopyTo(context.Background(), path); err != nil {
		t.Fatal(err)
	}

	copied, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	if speakers := count(t, copied, "SELECT count(*) FROM speakers WHERE speaker = ?", speaker.Speaker); speakers != 1 {
		t.Errorf("speakers = %d, want 1", speakers)
	}
	if tombstones := count(t, copied, "SELECT count(*) FROM tombstones WHERE speaker = ?", withdrawn.Speaker); tombstones != 1 {
		t.Errorf("tombstones = %d, want 1", tombstones)
	}
}

func TestCopyToRefusesAnExistingFile(t *testing.T) {
	store := openStore(t)
	path := filepath.Join(t.TempDir(), "copy.sqlite")
	if err := store.CopyTo(context.Background(), path); err != nil {
		t.Fatal(err)
	}

	if err := store.CopyTo(context.Background(), path); err == nil {
		t.Error("copied over an existing file")
	}
}
