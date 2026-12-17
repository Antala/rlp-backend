package enrolment

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

var now = time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	rows, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })
	return rows
}

func codeFrom(t *testing.T, text string) string {
	t.Helper()
	var join map[string]any
	if err := json.Unmarshal([]byte(text), &join); err != nil {
		t.Fatalf("join text %q: %v", text, err)
	}
	if len(join) != 3 || join["rlp"] != 1.0 || join["url"] != "https://rlp.example" {
		t.Fatalf("join text %q, want rlp 1, the public URL and a code", text)
	}
	code, _ := join["code"].(string)
	if !credential.IsEnrolmentCode(code) {
		t.Fatalf("code %q is not an enrolment code", code)
	}
	return code
}

func TestNewIssuesACodeForANewDeviceValidForAnHour(t *testing.T) {
	rows := openStore(t)

	text, err := New(context.Background(), rows, "Phone 3", "https://rlp.example", now, store.Audit{Action: "device-enrol", Target: "Phone 3", Day: now})

	if err != nil {
		t.Fatal(err)
	}
	code := codeFrom(t, text)
	if _, err := rows.Redeem(context.Background(), credential.Hash(code), []byte("token"), now.Add(time.Hour)); err == nil {
		t.Error("redeemed after an hour, want refused")
	}
}

func TestForDeviceIssuesACodeThatKeepsTheDevice(t *testing.T) {
	rows := openStore(t)
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("old token"), now)
	if err != nil {
		t.Fatal(err)
	}

	text, err := ForDevice(context.Background(), rows, device, "https://rlp.example", now, store.Audit{Action: "device-reenrol", Target: "made-up target", Day: now})

	if err != nil {
		t.Fatal(err)
	}
	redeemed, err := rows.Redeem(context.Background(), credential.Hash(codeFrom(t, text)), []byte("new token"), now.Add(59*time.Minute))
	if err != nil || redeemed != device {
		t.Errorf("redeemed %d (%v), want %d", redeemed, err, device)
	}
}

func TestIsLabel(t *testing.T) {
	for label, want := range map[string]bool{"Phone 3": true, "": false, strings.Repeat("x", 64): true, strings.Repeat("x", 65): false, "Phone\n3": false} {
		if got := IsLabel(label); got != want {
			t.Errorf("IsLabel(%q) = %v, want %v", label, got, want)
		}
	}
}
