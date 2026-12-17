package main

import (
	"context"
	"errors"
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
	// Put a non-empty directory where the spoken consent belongs, which no one can remove as a file, root included.
	consent := filepath.Join(env["RLP_DATA"], "blobs", "consent", speaker.Speaker+".wav")
	if err := os.MkdirAll(consent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(consent, "made-up"), []byte("made-up audio"), 0o600); err != nil {
		t.Fatal(err)
	}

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

func TestAdminInvitePrintsAOneTimeURLOpenUntilTheEndOfTheNextDay(t *testing.T) {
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
	today := time.Now().UTC()
	endOfNextDay := time.Date(today.Year(), today.Month(), today.Day()+1, 23, 59, 59, 0, time.UTC)
	invite, err := rows.Invite(context.Background(), credential.Hash(match[1]), endOfNextDay)
	if err != nil || invite.Name != "Made-up Steward" || !slices.Equal(invite.Roles, []string{"data-steward", "privacy-officer"}) {
		t.Errorf("invite = %+v (%v)", invite, err)
	}
	if _, err := rows.Invite(context.Background(), credential.Hash(match[1]), endOfNextDay.Add(time.Second)); err == nil {
		t.Error("the invitation outlives the next day")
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
		{"admin", "list", "--id", "1"},
		{"admin", "invites", "--id", "1"},
		{"admin", "revoke-invite"},
		{"admin", "revoke-invite", "--id", "1", "extra"},
		{"admin", "remove"},
		{"admin", "remove", "--id", "1", "extra"},
		{"admin", "roles", "--role", "operator"},
		{"admin", "roles", "--id", "1"},
		{"admin", "roles", "--id", "1", "--role", "root"},
	} {
		status, _, _ := runCommand(t, newEnvironment(t), arguments...)

		if status != 2 {
			t.Errorf("%q: status = %d, want 2", arguments, status)
		}
	}
}

// givenAdmin invites an admin from the command line, accepts the invitation and signs them in, returning their id and session.
func givenAdmin(t *testing.T, env environment, name, roles string) (store.AdminID, []byte) {
	t.Helper()
	status, output, errorOutput := runCommand(t, env, "admin", "invite", "--name", name, "--role", roles)
	if status != 0 {
		t.Fatalf("invite: status %d: %s", status, errorOutput)
	}
	token := output[strings.LastIndex(output, "/")+1 : len(output)-1]
	rows := openRows(t, env)
	admin, err := rows.AcceptInvite(context.Background(), credential.Hash(token), []byte(name), []byte("passkey "+name), []byte(`{}`), time.Now(), func(admin store.AdminID) store.Audit {
		return store.Audit{Admin: admin, Action: "passkey-registered", Target: "made-up target", Day: time.Now()}
	})
	if err != nil {
		t.Fatal(err)
	}
	session := []byte("session " + name)
	if err := rows.CreateSession(context.Background(), session, admin); err != nil {
		t.Fatal(err)
	}
	return admin, session
}

func signedIn(t *testing.T, rows *store.Store, session []byte) bool {
	t.Helper()
	_, err := rows.Session(context.Background(), session)
	if err != nil && !errors.Is(err, store.ErrUnauthorised) {
		t.Fatal(err)
	}
	return err == nil
}

func TestAdminListPrintsEachAdminsNumberNameRolesAndInvitedDay(t *testing.T) {
	env := newEnvironment(t)
	steward, _ := givenAdmin(t, env, "Made-up Steward", "data-steward,privacy-officer")
	operator, _ := givenAdmin(t, env, "Made-up Operator", "operator")

	status, output, errorOutput := runCommand(t, env, "admin", "list")

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	want := [][]string{
		{"ADMIN", "NAME", "ROLES", "INVITED"},
		{strconv.FormatInt(int64(steward), 10), "Made-up", "Steward", "data-steward,privacy-officer", today},
		{strconv.FormatInt(int64(operator), 10), "Made-up", "Operator", "operator", today},
	}
	if len(lines) != len(want) {
		t.Fatalf("output = %q, want a header and two admins", output)
	}
	for index, line := range lines {
		if !slices.Equal(strings.Fields(line), want[index]) {
			t.Errorf("line %d = %q, want %q", index, line, want[index])
		}
	}
}

func TestAdminRemoveSignsTheAdminOutAndIsAudited(t *testing.T) {
	env := newEnvironment(t)
	leaving, session := givenAdmin(t, env, "Made-up Leaver", "operator")
	_, otherSession := givenAdmin(t, env, "Made-up Stayer", "operator")
	id := strconv.FormatInt(int64(leaving), 10)

	status, output, errorOutput := runCommand(t, env, "admin", "remove", "--id", id)

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	if output != "removed admin "+id+"\n" {
		t.Errorf("output = %q", output)
	}
	rows := openRows(t, env)
	if signedIn(t, rows, session) || !signedIn(t, rows, otherSession) {
		t.Error("want the removed admin signed out and the other still signed in")
	}
	if _, err := rows.AdminByUserHandle(context.Background(), []byte("Made-up Leaver")); !errors.Is(err, store.ErrUnauthorised) {
		t.Errorf("the removed admin's passkey still finds them: %v", err)
	}
	if entry := lastAudit(t, rows); entry.Action != "admin-remove" || entry.Target != "admin "+id || entry.Admin != "" {
		t.Errorf("audit entry %+v", entry)
	}
}

func TestAdminRemoveRefusesTheLastPrivacyOfficerWithoutAllowLast(t *testing.T) {
	env := newEnvironment(t)
	officer, session := givenAdmin(t, env, "Made-up Officer", "operator,privacy-officer")
	givenAdmin(t, env, "Made-up Operator", "operator")
	id := strconv.FormatInt(int64(officer), 10)

	status, _, errorOutput := runCommand(t, env, "admin", "remove", "--id", id)

	if status != 1 || !strings.Contains(errorOutput, "privacy-officer") || !strings.Contains(errorOutput, "--allow-last") {
		t.Errorf("status %d, output %q; want 1 naming the role and --allow-last", status, errorOutput)
	}
	rows := openRows(t, env)
	if !signedIn(t, rows, session) {
		t.Error("the refused removal signed the admin out")
	}
	if status, _, errorOutput := runCommand(t, env, "admin", "remove", "--id", id, "--allow-last"); status != 0 {
		t.Fatalf("with --allow-last: status %d: %s", status, errorOutput)
	}
	if signedIn(t, rows, session) {
		t.Error("the removed admin is still signed in")
	}
}

func TestAdminRemoveOfAnUnknownAdminFails(t *testing.T) {
	status, _, errorOutput := runCommand(t, newEnvironment(t), "admin", "remove", "--id", "42")

	if status != 1 || !strings.Contains(errorOutput, "no such admin") {
		t.Errorf("status %d, output %q; want 1 naming the admin", status, errorOutput)
	}
}

func TestAdminRolesReplacesTheRolesSignsTheAdminOutAndIsAudited(t *testing.T) {
	env := newEnvironment(t)
	admin, session := givenAdmin(t, env, "Made-up Steward", "operator,data-steward")
	givenAdmin(t, env, "Made-up Operator", "operator,data-steward")
	id := strconv.FormatInt(int64(admin), 10)

	status, output, errorOutput := runCommand(t, env, "admin", "roles", "--id", id, "--role", "guardian")

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	if output != "admin "+id+" now has guardian\n" {
		t.Errorf("output = %q", output)
	}
	rows := openRows(t, env)
	if signedIn(t, rows, session) {
		t.Error("the admin is still signed in with their old roles")
	}
	found, err := rows.AdminByUserHandle(context.Background(), []byte("Made-up Steward"))
	if err != nil || !slices.Equal(found.Roles, []string{"guardian"}) {
		t.Errorf("admin = %+v (%v), want guardian only", found, err)
	}
	if entry := lastAudit(t, rows); entry.Action != "admin-roles" || entry.Target != "admin "+id+": guardian" || entry.Admin != "" {
		t.Errorf("audit entry %+v", entry)
	}
}

func TestAdminRolesRefusesToTakeTheLastPrivacyOfficerWithoutAllowLast(t *testing.T) {
	env := newEnvironment(t)
	officer, session := givenAdmin(t, env, "Made-up Officer", "privacy-officer")
	id := strconv.FormatInt(int64(officer), 10)

	status, _, errorOutput := runCommand(t, env, "admin", "roles", "--id", id, "--role", "guardian")

	if status != 1 || !strings.Contains(errorOutput, "privacy-officer") || !strings.Contains(errorOutput, "--allow-last") {
		t.Errorf("status %d, output %q; want 1 naming the role and --allow-last", status, errorOutput)
	}
	if !signedIn(t, openRows(t, env), session) {
		t.Error("the refused change signed the admin out")
	}
	if status, _, errorOutput := runCommand(t, env, "admin", "roles", "--id", id, "--role", "guardian", "--allow-last"); status != 0 {
		t.Fatalf("with --allow-last: status %d: %s", status, errorOutput)
	}
}

func TestAdminInvitesListsOpenInvitationsAndRevokeInviteRefusesItsURL(t *testing.T) {
	env := newEnvironment(t)
	status, output, errorOutput := runCommand(t, env, "admin", "invite", "--name", "Made-up Steward", "--role", "data-steward")
	if status != 0 {
		t.Fatalf("invite: status %d: %s", status, errorOutput)
	}
	token := output[strings.LastIndex(output, "/")+1 : len(output)-1]

	status, output, errorOutput = runCommand(t, env, "admin", "invites")

	if status != 0 {
		t.Fatalf("invites: status %d: %s", status, errorOutput)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) != 2 || !slices.Equal(strings.Fields(lines[0]), []string{"INVITE", "NAME", "ROLES", "INVITED"}) ||
		!slices.Equal(strings.Fields(lines[1]), []string{"1", "Made-up", "Steward", "data-steward", today}) {
		t.Fatalf("output = %q, want a header and the invitation", output)
	}

	status, output, errorOutput = runCommand(t, env, "admin", "revoke-invite", "--id", "1")

	if status != 0 || output != "revoked invitation 1 for Made-up Steward\n" {
		t.Fatalf("revoke-invite: status %d, output %q: %s", status, output, errorOutput)
	}
	rows := openRows(t, env)
	if _, err := rows.Invite(context.Background(), credential.Hash(token), time.Now()); !errors.Is(err, store.ErrUnauthorised) {
		t.Errorf("the revoked invitation is still open: %v", err)
	}
	if entry := lastAudit(t, rows); entry.Action != "admin-revoke-invite" || entry.Target != "invitation 1: Made-up Steward" || entry.Admin != "" {
		t.Errorf("audit entry %+v", entry)
	}
}

func TestAdminRevokeInviteOfAnUnknownInvitationFails(t *testing.T) {
	status, _, errorOutput := runCommand(t, newEnvironment(t), "admin", "revoke-invite", "--id", "42")

	if status != 1 || !strings.Contains(errorOutput, "no such open invitation") {
		t.Errorf("status %d, output %q; want 1 saying there is no such open invitation", status, errorOutput)
	}
}
