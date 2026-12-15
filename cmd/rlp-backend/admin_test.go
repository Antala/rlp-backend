package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

func openRows(t *testing.T, env environment) *store.Store {
	t.Helper()
	rows, err := store.Open(context.Background(), filepath.Join(env["RLP_DATA"], "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })
	return rows
}

func lastAudit(t *testing.T, rows *store.Store) store.AuditEntry {
	t.Helper()
	entries, err := rows.AuditLog(context.Background(), 1)
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit log %+v, %v; want an entry", entries, err)
	}
	return entries[0]
}

func TestEnrolForADeviceIssuesACodeThatKeepsTheDevice(t *testing.T) {
	env := newEnvironment(t)
	first := enrolDevice(t, env)
	rows := openRows(t, env)
	device, err := rows.Redeem(context.Background(), credential.Hash(first.Code), []byte("old token"), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	status, output, errorOutput := runCommand(t, env, "enrol", "--device", strconv.FormatInt(int64(device), 10))

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	join := decodeJoin(t, output)
	redeemed, err := rows.Redeem(context.Background(), credential.Hash(join.Code), []byte("new token"), time.Now())
	if err != nil || redeemed != device {
		t.Errorf("redeemed %d (%v), want %d", redeemed, err, device)
	}
	if entry := lastAudit(t, rows); entry.Action != "device-reenrol" || entry.Target != strconv.FormatInt(int64(device), 10) || entry.Admin != "" {
		t.Errorf("audit entry %+v", entry)
	}
}

func TestEnrolForAnUnknownDeviceFails(t *testing.T) {
	status, _, errorOutput := runCommand(t, newEnvironment(t), "enrol", "--device", "42")

	if status != 1 || !strings.Contains(errorOutput, "no such device") {
		t.Errorf("status %d, output %q; want 1 naming the device", status, errorOutput)
	}
}

func TestEnrolTakesALabelOrADeviceNotBoth(t *testing.T) {
	status, _, _ := runCommand(t, newEnvironment(t), "enrol", "--label", "Phone 1", "--device", "1")

	if status != 2 {
		t.Errorf("status = %d, want 2", status)
	}
}

func TestWithdrawDeletesTheSpeakerAndTheirAudio(t *testing.T) {
	env := newEnvironment(t)
	rows := openRows(t, env)
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("token"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	speaker := recordtest.Speaker()
	if _, err := rows.PutSpeaker(context.Background(), device, speaker, time.Now()); err != nil {
		t.Fatal(err)
	}
	consent := filepath.Join(env["RLP_DATA"], "blobs", "consent", speaker.Speaker+".wav")
	if err := os.MkdirAll(filepath.Dir(consent), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(consent, []byte("made-up audio"), 0o600); err != nil {
		t.Fatal(err)
	}

	status, output, errorOutput := runCommand(t, env, "withdraw", speaker.Speaker)

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	if output != "withdrawn "+speaker.Speaker+"\n" {
		t.Errorf("output = %q", output)
	}
	if _, err := os.Stat(consent); !os.IsNotExist(err) {
		t.Errorf("spoken consent still stored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env["RLP_DATA"], "blobs", "withdrawals", speaker.Speaker)); err != nil {
		t.Errorf("no withdrawal marker: %v", err)
	}
	withdrawals, err := rows.Withdrawals(context.Background())
	if err != nil || len(withdrawals) != 1 || withdrawals[0].Speaker != speaker.Speaker || withdrawals[0].BlobsPending != 0 {
		t.Errorf("withdrawals = %+v (%v), want the speaker with nothing left to delete", withdrawals, err)
	}
	if entry := lastAudit(t, rows); entry.Action != "speaker-withdraw" || entry.Target != speaker.Speaker || entry.Admin != "" {
		t.Errorf("audit entry %+v", entry)
	}
}

func TestWithdrawMarksTheWithdrawalWhenItsAudioCannotBeDeleted(t *testing.T) {
	env := newEnvironment(t)
	rows := openRows(t, env)
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("token"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	speaker := recordtest.Speaker()
	if _, err := rows.PutSpeaker(context.Background(), device, speaker, time.Now()); err != nil {
		t.Fatal(err)
	}
	consent := filepath.Join(env["RLP_DATA"], "blobs", "consent", speaker.Speaker+".wav")
	if err := os.MkdirAll(filepath.Dir(consent), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(consent, []byte("made-up audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A directory without write permission refuses to remove the file in it.
	if err := os.Chmod(filepath.Dir(consent), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(consent), 0o700) })

	status, _, _ := runCommand(t, env, "withdraw", speaker.Speaker)

	if status == 0 {
		t.Error("withdraw reported success with the spoken consent still stored")
	}
	if _, err := os.Stat(filepath.Join(env["RLP_DATA"], "blobs", "withdrawals", speaker.Speaker)); err != nil {
		t.Errorf("no withdrawal marker: %v", err)
	}
}

func TestWithdrawNeedsOneSpeakerID(t *testing.T) {
	for _, arguments := range [][]string{{"withdraw"}, {"withdraw", "spk-12345"}, {"withdraw", "spk-0a0b0c", "spk-0a0b0d"}} {
		status, _, _ := runCommand(t, newEnvironment(t), arguments...)

		if status != 2 {
			t.Errorf("%q: status = %d, want 2", arguments, status)
		}
	}
}

func TestAdminInvitePrintsAOneTimeURLValidFor24Hours(t *testing.T) {
	env := newEnvironment(t)
	env["RLP_ADMIN_URL"] = "https://admin.rlp.example"

	status, output, errorOutput := runCommand(t, env, "admin", "invite", "--name", "Made-up Steward", "--role", "data-steward,privacy-officer")

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	match := regexp.MustCompile(`^https://admin\.rlp\.example/admin/invite/(rlpi_[A-Za-z0-9_-]{43})\n$`).FindStringSubmatch(output)
	if match == nil {
		t.Fatalf("output = %q, want the invitation URL", output)
	}
	rows := openRows(t, env)
	invite, err := rows.Invite(context.Background(), credential.Hash(match[1]), time.Now().Add(23*time.Hour))
	if err != nil || invite.Name != "Made-up Steward" || !slices.Equal(invite.Roles, []string{"data-steward", "privacy-officer"}) {
		t.Errorf("invite = %+v (%v)", invite, err)
	}
	if _, err := rows.Invite(context.Background(), credential.Hash(match[1]), time.Now().Add(24*time.Hour+time.Minute)); err == nil {
		t.Error("the invitation outlives 24 hours")
	}
	if entry := lastAudit(t, rows); entry.Action != "admin-invite" || entry.Target != "Made-up Steward" {
		t.Errorf("audit entry %+v", entry)
	}
}

func TestAdminInviteURLDefaultsToTheAdminListenAddress(t *testing.T) {
	env := newEnvironment(t)

	status, output, _ := runCommand(t, env, "admin", "invite", "--name", "Made-up Operator", "--role", "operator")

	if status != 0 || !strings.HasPrefix(output, "http://localhost:8081/admin/invite/rlpi_") {
		t.Errorf("status %d, output %q; want a URL on localhost:8081", status, output)
	}
}

func TestAdminInviteNeedsANameAndKnownRoles(t *testing.T) {
	for _, arguments := range [][]string{
		{"admin", "invite", "--role", "operator"},
		{"admin", "invite", "--name", "Made-up Admin"},
		{"admin", "invite", "--name", "Made-up Admin", "--role", "root"},
		{"admin", "invite", "--name", strings.Repeat("x", 65), "--role", "operator"},
		{"admin"},
		{"admin", "revoke"},
	} {
		status, _, _ := runCommand(t, newEnvironment(t), arguments...)

		if status != 2 {
			t.Errorf("%q: status = %d, want 2", arguments, status)
		}
	}
}
