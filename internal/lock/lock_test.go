package lock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestTakeRefusesWhileHeldAndSucceedsOnceReleased(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.lock")
	held, err := Take(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Take(path); !errors.Is(err, ErrHeld) {
		t.Errorf("second take: error = %v, want ErrHeld", err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Take(path)
	if err != nil {
		t.Fatalf("take after release: %v", err)
	}
	again.Close()
}
