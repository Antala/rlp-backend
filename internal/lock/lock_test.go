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

func TestShareRefusesWhileTakenAndTakeRefusesWhileShared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.lock")
	taken, err := Take(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Share(path); !errors.Is(err, ErrHeld) {
		t.Errorf("share while taken: error = %v, want ErrHeld", err)
	}
	taken.Close()

	shared, err := Share(path)
	if err != nil {
		t.Fatal(err)
	}
	defer shared.Close()
	if _, err := Take(path); !errors.Is(err, ErrHeld) {
		t.Errorf("take while shared: error = %v, want ErrHeld", err)
	}
}

func TestSharesHoldTogether(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.lock")
	first, err := Share(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	second, err := Share(path)
	if err != nil {
		t.Fatalf("second share: %v", err)
	}
	second.Close()
}
