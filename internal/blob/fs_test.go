package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func put(t *testing.T, store Store, key, content string) {
	t.Helper()
	if err := store.Put(context.Background(), key, bytes.NewReader([]byte(content))); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, store Store, key string) string {
	t.Helper()
	reader, err := store.Open(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func list(t *testing.T, store Store, prefix string) []string {
	t.Helper()
	keys, err := store.List(context.Background(), prefix)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestFSPutThenOpen(t *testing.T) {
	store := NewFS(t.TempDir())

	put(t, store, "audio/a.wav", "first")

	if got := read(t, store, "audio/a.wav"); got != "first" {
		t.Errorf("content = %q, want first", got)
	}
}

func TestFSPutReplaces(t *testing.T) {
	store := NewFS(t.TempDir())
	put(t, store, "audio/a.wav", "first")

	put(t, store, "audio/a.wav", "second")

	if got := read(t, store, "audio/a.wav"); got != "second" {
		t.Errorf("content = %q, want second", got)
	}
}

func TestFSOpenMissingIsNotFound(t *testing.T) {
	store := NewFS(t.TempDir())

	_, err := store.Open(context.Background(), "audio/missing.wav")

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestFSListsKeysUnderAPrefixInOrder(t *testing.T) {
	store := NewFS(t.TempDir())
	put(t, store, "audio/b.wav", "")
	put(t, store, "audio/a.wav", "")
	put(t, store, "consent/spk-000000.wav", "")

	keys := list(t, store, "audio/")

	if !slices.Equal(keys, []string{"audio/a.wav", "audio/b.wav"}) {
		t.Errorf("keys = %v, want audio/a.wav, audio/b.wav", keys)
	}
}

func TestFSListOfAnEmptyPrefixIsEmpty(t *testing.T) {
	store := NewFS(t.TempDir())

	if keys := list(t, store, "withdrawals/"); len(keys) != 0 {
		t.Errorf("keys = %v, want none", keys)
	}
}

func TestFSListSkipsUnfinishedWrites(t *testing.T) {
	root := t.TempDir()
	store := NewFS(root)
	put(t, store, "audio/a.wav", "")
	if err := os.WriteFile(filepath.Join(root, "audio", ".a.wav.tmp"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if keys := list(t, store, "audio/"); !slices.Equal(keys, []string{"audio/a.wav"}) {
		t.Errorf("keys = %v, want audio/a.wav", keys)
	}
}

func TestFSDelete(t *testing.T) {
	store := NewFS(t.TempDir())
	put(t, store, "audio/a.wav", "")

	if err := store.Delete(context.Background(), "audio/a.wav"); err != nil {
		t.Fatal(err)
	}

	if keys := list(t, store, "audio/"); len(keys) != 0 {
		t.Errorf("keys = %v, want none", keys)
	}
}

func TestFSDeleteOfAMissingKeySucceeds(t *testing.T) {
	store := NewFS(t.TempDir())

	if err := store.Delete(context.Background(), "audio/missing.wav"); err != nil {
		t.Errorf("error = %v, want none", err)
	}
}

func TestFSRefusesAKeyOutsideItsRoot(t *testing.T) {
	store := NewFS(t.TempDir())
	keys := []string{"", "../a.wav", "audio/../../a.wav", "/etc/passwd", "audio//a.wav", "audio/./a.wav", `audio\a.wav`, "audio/.a.wav", "audio/"}

	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			err := store.Put(context.Background(), key, bytes.NewReader(nil))

			if !errors.Is(err, ErrInvalidKey) {
				t.Errorf("error = %v, want ErrInvalidKey", err)
			}
		})
	}
}

func TestFSFilesAreReadableOnlyByTheirOwner(t *testing.T) {
	root := t.TempDir()
	store := NewFS(root)

	put(t, store, "audio/a.wav", "")

	info, err := os.Stat(filepath.Join(root, "audio", "a.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}
