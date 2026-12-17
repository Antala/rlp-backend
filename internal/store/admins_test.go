package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// givenInvite records an invitation made on invitedOn's day.
func givenInvite(t *testing.T, store *Store, tokenHash []byte, invitedOn time.Time) {
	t.Helper()
	if err := store.CreateInvite(context.Background(), "Operator", []string{"operator", "guardian"}, tokenHash, invitation("Operator", invitedOn)); err != nil {
		t.Fatal(err)
	}
}

func givenAdmin(t *testing.T, store *Store) Admin {
	t.Helper()
	givenInvite(t, store, []byte("invite"), now)
	id, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("handle"), []byte("credential id"), []byte(`{"id":"x"}`), now, registration)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := store.AdminByUserHandle(context.Background(), []byte("handle"))
	if err != nil {
		t.Fatal(err)
	}
	if admin.ID != id {
		t.Fatalf("admin %d, want %d", admin.ID, id)
	}
	return admin
}

// twoDaysBefore is a time on the day before yesterday, so an invitation made then has expired.
var twoDaysBefore = now.AddDate(0, 0, -2)

func TestInviteIsOpenUntilTheEndOfTheNextDay(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now)
	endOfNextDay := time.Date(2026, 12, 16, 23, 59, 59, 0, time.UTC)

	invite, err := store.Invite(context.Background(), []byte("invite"), endOfNextDay)

	if err != nil {
		t.Fatal(err)
	}
	if invite.Name != "Operator" || !slices.Equal(invite.Roles, []string{"operator", "guardian"}) {
		t.Errorf("invite = %+v", invite)
	}
	_, err = store.Invite(context.Background(), []byte("invite"), endOfNextDay.Add(time.Second))
	expectError(t, err, ErrUnauthorised)
}

func TestAcceptingAnInviteCreatesTheAdminWithTheirPasskeyOnce(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)

	if admin.Name != "Operator" || !slices.Equal(admin.Roles, []string{"operator", "guardian"}) {
		t.Errorf("admin = %+v", admin)
	}
	if len(admin.Credentials) != 1 || string(admin.Credentials[0]) != `{"id":"x"}` {
		t.Errorf("credentials = %q, want the passkey", admin.Credentials)
	}
	_, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("other handle"), []byte("other id"), []byte(`{}`), now, registration)
	expectError(t, err, ErrUnauthorised)
}

func TestAcceptingAnExpiredInviteIsRefused(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), twoDaysBefore)

	_, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("handle"), []byte("id"), []byte(`{}`), now, registration)

	expectError(t, err, ErrUnauthorised)
}

func TestUpdatePasskeyReplacesTheStoredCredential(t *testing.T) {
	store := openStore(t)
	givenAdmin(t, store)

	if err := store.UpdatePasskey(context.Background(), []byte("credential id"), []byte(`{"id":"y"}`)); err != nil {
		t.Fatal(err)
	}

	admin, err := store.AdminByUserHandle(context.Background(), []byte("handle"))
	if err != nil {
		t.Fatal(err)
	}
	if string(admin.Credentials[0]) != `{"id":"y"}` {
		t.Errorf("credential = %s, want the update", admin.Credentials[0])
	}
}

func signingIn(admin AdminID) Audit {
	return Audit{Admin: admin, Action: "sign-in", Target: fmt.Sprintf("admin %d", admin), Day: now}
}

func signingOut(admin AdminID) Audit {
	return Audit{Admin: admin, Action: "sign-out", Target: fmt.Sprintf("admin %d", admin), Day: now}
}

func TestSignInUpdatesThePasskeyStartsTheSessionAndRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)

	if err := store.SignIn(context.Background(), []byte("credential id"), []byte(`{"id":"y"}`), []byte("session"), admin.ID, signingIn(admin.ID)); err != nil {
		t.Fatal(err)
	}

	if signedIn, err := store.Session(context.Background(), []byte("session")); err != nil || signedIn.ID != admin.ID {
		t.Errorf("session admin %d (%v), want %d", signedIn.ID, err, admin.ID)
	}
	if updated, err := store.AdminByUserHandle(context.Background(), []byte("handle")); err != nil || string(updated.Credentials[0]) != `{"id":"y"}` {
		t.Errorf("credentials = %s (%v), want the update", updated.Credentials, err)
	}
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Operator", Action: "sign-in", Target: fmt.Sprintf("admin %d", admin.ID)})
}

func TestSignInIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	failAuditEntries(t, store)

	if err := store.SignIn(context.Background(), []byte("credential id"), []byte(`{"id":"y"}`), []byte("session"), admin.ID, signingIn(admin.ID)); err == nil {
		t.Fatal("signed in with no audit entry")
	}

	_, err := store.Session(context.Background(), []byte("session"))
	expectError(t, err, ErrUnauthorised)
	if unchanged, err := store.AdminByUserHandle(context.Background(), []byte("handle")); err != nil || string(unchanged.Credentials[0]) != `{"id":"x"}` {
		t.Errorf("credentials = %s (%v), want the first kept", unchanged.Credentials, err)
	}
}

func TestSignOutEndsTheSessionAndRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")

	if err := store.SignOut(context.Background(), []byte("session admin"), signingOut(admin)); err != nil {
		t.Fatal(err)
	}

	expectSignedOut(t, store, "admin")
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Made-up admin", Action: "sign-out", Target: fmt.Sprintf("admin %d", admin)})
}

func TestSignOutIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	failAuditEntries(t, store)

	if err := store.SignOut(context.Background(), []byte("session admin"), signingOut(admin)); err == nil {
		t.Fatal("signed out with no audit entry")
	}

	expectSignedIn(t, store, "admin")
}

func TestAnUnknownUserHandleIsUnauthorised(t *testing.T) {
	store := openStore(t)

	_, err := store.AdminByUserHandle(context.Background(), []byte("nobody"))

	expectError(t, err, ErrUnauthorised)
}

func TestDeletedSessionIsUnauthorised(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	if err := store.CreateSession(context.Background(), []byte("session"), admin.ID); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteSession(context.Background(), []byte("session")); err != nil {
		t.Fatal(err)
	}

	_, err := store.Session(context.Background(), []byte("session"))
	expectError(t, err, ErrUnauthorised)
}

// givenSignedInAdmin creates an admin with roles, invited the day before now, and a session named after their handle.
func givenSignedInAdmin(t *testing.T, store *Store, handle string, roles ...string) AdminID {
	t.Helper()
	invite := []byte("invite " + handle)
	if err := store.CreateInvite(context.Background(), "Made-up "+handle, roles, invite, invitation("Made-up "+handle, now.Add(-24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	admin, err := store.AcceptInvite(context.Background(), invite, []byte(handle), []byte("passkey "+handle), []byte(`{}`), now, registration)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(context.Background(), []byte("session "+handle), admin); err != nil {
		t.Fatal(err)
	}
	return admin
}

func expectSignedOut(t *testing.T, store *Store, handle string) {
	t.Helper()
	_, err := store.Session(context.Background(), []byte("session "+handle))
	expectError(t, err, ErrUnauthorised)
}

func expectSignedIn(t *testing.T, store *Store, handle string) {
	t.Helper()
	if _, err := store.Session(context.Background(), []byte("session "+handle)); err != nil {
		t.Fatalf("session of %s: %v", handle, err)
	}
}

func TestAdminsListsEachAdminWithTheirRolesAndTheDayTheyWereInvited(t *testing.T) {
	store := openStore(t)
	first := givenSignedInAdmin(t, store, "first", "operator")
	second := givenSignedInAdmin(t, store, "second", "data-steward", "privacy-officer")

	admins, err := store.Admins(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	want := []AdminSummary{
		{ID: first, Name: "Made-up first", Roles: []string{"operator"}, InvitedOn: "2026-12-14"},
		{ID: second, Name: "Made-up second", Roles: []string{"data-steward", "privacy-officer"}, InvitedOn: "2026-12-14"},
	}
	if !slices.EqualFunc(admins, want, func(a, b AdminSummary) bool {
		return a.ID == b.ID && a.Name == b.Name && slices.Equal(a.Roles, b.Roles) && a.InvitedOn == b.InvitedOn
	}) {
		t.Errorf("admins = %+v, want %+v", admins, want)
	}
}

func TestRemoveAdminEndsTheirSessionsForgetsTheirPasskeysAndDropsThemFromTheList(t *testing.T) {
	store := openStore(t)
	leaving := givenSignedInAdmin(t, store, "leaving", "operator")
	staying := givenSignedInAdmin(t, store, "staying", "operator")
	if err := store.CreateSession(context.Background(), []byte("second session"), leaving); err != nil {
		t.Fatal(err)
	}

	if err := store.RemoveAdmin(context.Background(), leaving, false, removal(leaving)); err != nil {
		t.Fatal(err)
	}

	expectSignedOut(t, store, "leaving")
	_, err := store.Session(context.Background(), []byte("second session"))
	expectError(t, err, ErrUnauthorised)
	_, err = store.AdminByUserHandle(context.Background(), []byte("leaving"))
	expectError(t, err, ErrUnauthorised)
	expectSignedIn(t, store, "staying")
	admins, err := store.Admins(context.Background())
	if err != nil || len(admins) != 1 || admins[0].ID != staying {
		t.Errorf("admins = %+v (%v), want only the one staying", admins, err)
	}
}

func TestRemoveAdminKeepsTheirNameInTheAuditAndBreachLogs(t *testing.T) {
	store := openStore(t)
	leaving := givenSignedInAdmin(t, store, "leaving", "privacy-officer")
	givenSignedInAdmin(t, store, "staying", "privacy-officer")
	if err := store.AppendAudit(context.Background(), leaving, "sign-in", "admin 1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordBreach(context.Background(), leaving, "2026-12-14", "Made-up breach", now, breachRecording(leaving)); err != nil {
		t.Fatal(err)
	}

	if err := store.RemoveAdmin(context.Background(), leaving, false, removal(leaving)); err != nil {
		t.Fatal(err)
	}

	entries, err := store.AuditLog(context.Background(), 2)
	if err != nil || len(entries) != 2 || entries[1].Admin != "Made-up leaving" {
		t.Errorf("audit log = %+v (%v), want the removed admin named", entries, err)
	}
	breaches, err := store.Breaches(context.Background())
	if err != nil || len(breaches) != 1 || breaches[0].Admin != "Made-up leaving" {
		t.Errorf("breaches = %+v (%v), want the removed admin named", breaches, err)
	}
}

func TestRemoveAdminRefusesTheLastHolderOfARoleUnlessAllowed(t *testing.T) {
	store := openStore(t)
	officer := givenSignedInAdmin(t, store, "officer", "operator", "privacy-officer")
	givenSignedInAdmin(t, store, "operator", "operator")

	err := store.RemoveAdmin(context.Background(), officer, false, removal(officer))

	expectError(t, err, ErrLastHolder)
	if !strings.Contains(err.Error(), "privacy-officer") {
		t.Errorf("error %q does not name the role", err)
	}
	expectSignedIn(t, store, "officer")
	if err := store.RemoveAdmin(context.Background(), officer, true, removal(officer)); err != nil {
		t.Fatal(err)
	}
	expectSignedOut(t, store, "officer")
}

func TestRemoveAdminRefusesAnUnknownOrRemovedAdmin(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	if err := store.RemoveAdmin(context.Background(), admin, true, removal(admin)); err != nil {
		t.Fatal(err)
	}

	expectError(t, store.RemoveAdmin(context.Background(), admin, true, removal(admin)), ErrAdminUnknown)
	expectError(t, store.RemoveAdmin(context.Background(), admin+1, true, removal(admin+1)), ErrAdminUnknown)
	expectError(t, store.SetAdminRoles(context.Background(), admin, []string{"operator"}, true, roleChange(admin)), ErrAdminUnknown)
}

func TestSetAdminRolesReplacesTheirRolesAndEndsTheirSessions(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	givenSignedInAdmin(t, store, "other", "operator")

	if err := store.SetAdminRoles(context.Background(), admin, []string{"guardian", "data-steward"}, false, roleChange(admin)); err != nil {
		t.Fatal(err)
	}

	expectSignedOut(t, store, "admin")
	expectSignedIn(t, store, "other")
	found, err := store.AdminByUserHandle(context.Background(), []byte("admin"))
	if err != nil || !slices.Equal(found.Roles, []string{"guardian", "data-steward"}) || len(found.Credentials) != 1 {
		t.Errorf("admin = %+v (%v), want the new roles and their passkey", found, err)
	}
}

func TestSetAdminRolesRefusesToTakeARoleFromItsLastHolderUnlessAllowed(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "privacy-officer")

	if err := store.SetAdminRoles(context.Background(), admin, []string{"privacy-officer", "guardian"}, false, roleChange(admin)); err != nil {
		t.Fatalf("adding a role: %v", err)
	}
	expectError(t, store.SetAdminRoles(context.Background(), admin, []string{"guardian"}, false, roleChange(admin)), ErrLastHolder)
	found, err := store.AdminByUserHandle(context.Background(), []byte("admin"))
	if err != nil || !slices.Equal(found.Roles, []string{"privacy-officer", "guardian"}) {
		t.Errorf("admin = %+v (%v), want the roles unchanged", found, err)
	}
	if err := store.SetAdminRoles(context.Background(), admin, []string{"guardian"}, true, roleChange(admin)); err != nil {
		t.Fatal(err)
	}
}

func TestPasskeysAddedBeforeTheyHadNamesAreCalledFirstPasskey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range migrations[:8] {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"PRAGMA user_version = 8",
		"INSERT INTO admins (id, name, roles, user_handle, created_on, invited_on) VALUES (1, 'Made-up Admin', 'operator', x'01', '2026-12-01', '2026-12-01')",
		"INSERT INTO passkeys (credential_id, admin_id, credential, created_on) VALUES (x'02', 1, '{}', '2026-12-01')",
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	database.Close()

	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	passkeys, err := store.Passkeys(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(passkeys, []Passkey{{CredentialID: []byte{0x02}, Name: "first passkey", AddedOn: "2026-12-01"}}) {
		t.Errorf("passkeys = %+v", passkeys)
	}
}

func TestAddPasskeyGivesTheAdminAnotherNamedPasskey(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)

	if err := store.AddPasskey(context.Background(), admin.ID, []byte("second id"), []byte(`{"id":"z"}`), "work laptop", passkeyAddition(admin.ID, now.Add(48*time.Hour))); err != nil {
		t.Fatal(err)
	}

	found, err := store.AdminByUserHandle(context.Background(), []byte("handle"))
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Credentials) != 2 || string(found.Credentials[1]) != `{"id":"z"}` {
		t.Errorf("credentials = %q, want both passkeys", found.Credentials)
	}
	passkeys, err := store.Passkeys(context.Background(), admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []Passkey{{CredentialID: []byte("credential id"), Name: "first passkey", AddedOn: "2026-12-15"}, {CredentialID: []byte("second id"), Name: "work laptop", AddedOn: "2026-12-17"}}
	if !reflect.DeepEqual(passkeys, want) {
		t.Errorf("passkeys = %+v, want %+v", passkeys, want)
	}
}

func TestAddPasskeyRefusesARemovedAdmin(t *testing.T) {
	store := openStore(t)
	givenSignedInAdmin(t, store, "staying", "operator")
	leaving := givenSignedInAdmin(t, store, "leaving", "operator")
	if err := store.RemoveAdmin(context.Background(), leaving, false, removal(leaving)); err != nil {
		t.Fatal(err)
	}

	err := store.AddPasskey(context.Background(), leaving, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(leaving, now))

	expectError(t, err, ErrUnauthorised)
	if passkeys, err := store.Passkeys(context.Background(), leaving); err != nil || len(passkeys) != 0 {
		t.Errorf("passkeys = %+v (%v), want none", passkeys, err)
	}
}

func TestSessionsKeepNoClockTimeOnceMigrated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range migrations[:10] {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"PRAGMA user_version = 10",
		"INSERT INTO admins (id, name, roles, user_handle, created_on, invited_on) VALUES (1, 'Made-up Admin', 'operator', x'01', '2026-12-01', '2026-12-01')",
		fmt.Sprintf("INSERT INTO admin_sessions (token_hash, admin_id, expires_at, proved_at) VALUES (x'02', 1, %d, %d)", now.Add(time.Hour).Unix(), now.Unix()),
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	database.Close()

	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if columns := count(t, store, "SELECT count(*) FROM pragma_table_info('admin_sessions') WHERE name = 'proved_at'"); columns != 0 {
		t.Error("admin_sessions still has proved_at")
	}
	found, err := store.Session(context.Background(), []byte{0x02})
	if err != nil || found.ID != 1 {
		t.Errorf("session: admin %d (%v), want the admin still signed in", found.ID, err)
	}
}

func removal(admin AdminID) Audit {
	return Audit{Action: "admin-remove", Target: fmt.Sprintf("admin %d", admin), Day: now}
}

func roleChange(admin AdminID) Audit {
	return Audit{Action: "admin-roles", Target: fmt.Sprintf("admin %d: made-up roles", admin), Day: now}
}

func passkeyAddition(admin AdminID, day time.Time) Audit {
	return Audit{Admin: admin, Action: "passkey-add", Target: fmt.Sprintf("admin %d", admin), Day: day}
}

// failAuditEntries makes every later insert into the audit log fail.
func failAuditEntries(t *testing.T, store *Store) {
	t.Helper()
	if _, err := store.database.Exec("CREATE TRIGGER audit_fails BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'made-up audit failure'); END"); err != nil {
		t.Fatal(err)
	}
}

func expectLastAudit(t *testing.T, store *Store, want AuditEntry) {
	t.Helper()
	entries, err := store.AuditLog(context.Background(), 1)
	if err != nil || len(entries) != 1 || entries[0] != want {
		t.Errorf("audit log = %+v (%v), want %+v", entries, err, want)
	}
}

func TestRemoveAdminRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	leaving := givenSignedInAdmin(t, store, "leaving", "operator")
	givenSignedInAdmin(t, store, "staying", "operator")

	if err := store.RemoveAdmin(context.Background(), leaving, false, removal(leaving)); err != nil {
		t.Fatal(err)
	}

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "admin-remove", Target: fmt.Sprintf("admin %d", leaving)})
}

func TestRemoveAdminIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	leaving := givenSignedInAdmin(t, store, "leaving", "operator")
	givenSignedInAdmin(t, store, "staying", "operator")
	failAuditEntries(t, store)

	if err := store.RemoveAdmin(context.Background(), leaving, false, removal(leaving)); err == nil {
		t.Fatal("removed with no audit entry")
	}

	expectSignedIn(t, store, "leaving")
	if admins, err := store.Admins(context.Background()); err != nil || len(admins) != 2 {
		t.Errorf("admins = %+v (%v), want both", admins, err)
	}
	if passkeys, err := store.Passkeys(context.Background(), leaving); err != nil || len(passkeys) != 1 {
		t.Errorf("passkeys = %+v (%v), want the one kept", passkeys, err)
	}
}

func TestSetAdminRolesRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")

	if err := store.SetAdminRoles(context.Background(), admin, []string{"operator", "guardian"}, false, roleChange(admin)); err != nil {
		t.Fatal(err)
	}

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "admin-roles", Target: fmt.Sprintf("admin %d: made-up roles", admin)})
}

func TestSetAdminRolesIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	failAuditEntries(t, store)

	if err := store.SetAdminRoles(context.Background(), admin, []string{"operator", "guardian"}, false, roleChange(admin)); err == nil {
		t.Fatal("roles set with no audit entry")
	}

	expectSignedIn(t, store, "admin")
	found, err := store.AdminByUserHandle(context.Background(), []byte("admin"))
	if err != nil || !slices.Equal(found.Roles, []string{"operator"}) {
		t.Errorf("admin = %+v (%v), want the roles unchanged", found, err)
	}
}

func TestAddPasskeyRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")

	if err := store.AddPasskey(context.Background(), admin, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(admin, now)); err != nil {
		t.Fatal(err)
	}

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Made-up admin", Action: "passkey-add", Target: fmt.Sprintf("admin %d", admin)})
}

func TestAddPasskeyIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	failAuditEntries(t, store)

	if err := store.AddPasskey(context.Background(), admin, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(admin, now)); err == nil {
		t.Fatal("passkey added with no audit entry")
	}

	if passkeys, err := store.Passkeys(context.Background(), admin); err != nil || len(passkeys) != 1 {
		t.Errorf("passkeys = %+v (%v), want only the first", passkeys, err)
	}
}

func TestAddPasskeyForARemovedAdminRecordsNoAuditEntry(t *testing.T) {
	store := openStore(t)
	givenSignedInAdmin(t, store, "staying", "operator")
	leaving := givenSignedInAdmin(t, store, "leaving", "operator")
	if err := store.RemoveAdmin(context.Background(), leaving, false, removal(leaving)); err != nil {
		t.Fatal(err)
	}

	expectError(t, store.AddPasskey(context.Background(), leaving, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(leaving, now)), ErrUnauthorised)

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "admin-remove", Target: fmt.Sprintf("admin %d", leaving)})
}

func invitation(name string, day time.Time) Audit {
	return Audit{Action: "admin-invite", Target: name, Day: day}
}

func registration(admin AdminID) Audit {
	return Audit{Admin: admin, Action: "passkey-registered", Target: fmt.Sprintf("admin %d", admin), Day: now}
}

func TestCreateInviteRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)

	givenInvite(t, store, []byte("invite"), now)

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "admin-invite", Target: "Operator"})
}

func TestCreateInviteIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	failAuditEntries(t, store)

	err := store.CreateInvite(context.Background(), "Operator", []string{"operator"}, []byte("invite"), invitation("Operator", now))

	if err == nil {
		t.Fatal("invited with no audit entry")
	}
	_, err = store.Invite(context.Background(), []byte("invite"), now)
	expectError(t, err, ErrUnauthorised)
}

func TestAcceptInviteRecordsItsAuditEntryByTheNewAdmin(t *testing.T) {
	store := openStore(t)

	admin := givenAdmin(t, store)

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Operator", Action: "passkey-registered", Target: fmt.Sprintf("admin %d", admin.ID)})
}

func TestAcceptInviteIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now)
	failAuditEntries(t, store)

	_, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("handle"), []byte("credential id"), []byte(`{}`), now, registration)

	if err == nil {
		t.Fatal("accepted with no audit entry")
	}
	_, err = store.AdminByUserHandle(context.Background(), []byte("handle"))
	expectError(t, err, ErrUnauthorised)
	if _, err := store.Invite(context.Background(), []byte("invite"), now); err != nil {
		t.Errorf("invitation: %v, want it still open", err)
	}
	if passkeys := count(t, store, "SELECT count(*) FROM passkeys"); passkeys != 0 {
		t.Errorf("%d passkeys, want none", passkeys)
	}
}

func TestOpenInvitesListsOnlyThoseNotAcceptedOrExpired(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("open"), now)
	givenInvite(t, store, []byte("expired"), twoDaysBefore)
	givenAdmin(t, store)

	invites, err := store.OpenInvites(context.Background(), now)

	if err != nil {
		t.Fatal(err)
	}
	if len(invites) != 1 || invites[0].Name != "Operator" || invites[0].InvitedOn != "2026-12-15" || !slices.Equal(invites[0].Roles, []string{"operator", "guardian"}) {
		t.Fatalf("invites = %+v, want the open one", invites)
	}
}

func TestRevokeInviteRefusesItsURLAndRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now)
	invites, err := store.OpenInvites(context.Background(), now)
	if err != nil || len(invites) != 1 {
		t.Fatalf("invites = %+v (%v), want one", invites, err)
	}

	name, err := store.RevokeInvite(context.Background(), invites[0].ID, now, revocation)

	if err != nil || name != "Operator" {
		t.Fatalf("revoked %q (%v), want Operator", name, err)
	}
	_, err = store.Invite(context.Background(), []byte("invite"), now)
	expectError(t, err, ErrUnauthorised)
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "admin-revoke-invite", Target: "Operator"})
}

func TestRevokeInviteIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now)
	invites, err := store.OpenInvites(context.Background(), now)
	if err != nil || len(invites) != 1 {
		t.Fatalf("invites = %+v (%v), want one", invites, err)
	}
	failAuditEntries(t, store)

	_, err = store.RevokeInvite(context.Background(), invites[0].ID, now, revocation)

	if err == nil {
		t.Fatal("revoked with no audit entry")
	}
	if _, err := store.Invite(context.Background(), []byte("invite"), now); err != nil {
		t.Errorf("invitation: %v, want it still open", err)
	}
}

func TestRevokeInviteRefusesAnUnknownAcceptedOrExpiredInvite(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("expired"), twoDaysBefore)
	givenAdmin(t, store)

	// Invitations are numbered in the order they were made: 1 has expired and 2 was accepted.
	for _, id := range []InviteID{1, 2, 42} {
		_, err := store.RevokeInvite(context.Background(), id, now, revocation)
		expectError(t, err, ErrInviteUnknown)
	}
}

func TestAnInvitationNumberIsNeverReused(t *testing.T) {
	store := openStore(t)
	givenAdmin(t, store)
	givenInvite(t, store, []byte("next"), now)

	invites, err := store.OpenInvites(context.Background(), now)

	if err != nil || len(invites) != 1 || invites[0].ID != 2 {
		t.Fatalf("invites = %+v (%v), want number 2 after the accepted number 1", invites, err)
	}
}

func TestOpenInvitationsStillWorkOnceNumbered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range migrations[:11] {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"PRAGMA user_version = 11",
		fmt.Sprintf("INSERT INTO admin_invites (token_hash, name, roles, expires_at, invited_on) VALUES (x'03', 'Made-up Admin', 'operator', %d, '2026-12-15')", now.Add(time.Hour).Unix()),
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	database.Close()

	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	invite, err := store.Invite(context.Background(), []byte{0x03}, now)
	if err != nil || invite.Name != "Made-up Admin" {
		t.Errorf("invite = %+v (%v), want it still open", invite, err)
	}
	invites, err := store.OpenInvites(context.Background(), now)
	if err != nil || len(invites) != 1 || invites[0].ID != 1 {
		t.Errorf("invites = %+v (%v), want it numbered 1", invites, err)
	}
}

func revocation(name string) Audit {
	return Audit{Action: "admin-revoke-invite", Target: name, Day: now}
}

func TestSessionsAndInvitationsStoreNoClockTime(t *testing.T) {
	store := openStore(t)

	for _, table := range []string{"admin_sessions", "admin_invites"} {
		if columns := count(t, store, "SELECT count(*) FROM pragma_table_info('"+table+"') WHERE name = 'expires_at'"); columns != 0 {
			t.Errorf("%s still has expires_at", table)
		}
	}
}

func TestDeleteSessionsEndsEverySession(t *testing.T) {
	store := openStore(t)
	givenSignedInAdmin(t, store, "one", "operator")
	givenSignedInAdmin(t, store, "two", "guardian")

	if err := store.DeleteSessions(context.Background()); err != nil {
		t.Fatal(err)
	}

	expectSignedOut(t, store, "one")
	expectSignedOut(t, store, "two")
}

func TestInviteOpenDaysAreUTCWhateverTheCallersZone(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now)
	// 2026-12-16 20:00 UTC, which is already 2026-12-17 in UTC+13.
	nextDayInUTC := time.Date(2026, 12, 17, 9, 0, 0, 0, time.FixedZone("NZDT", 13*60*60))

	if _, err := store.Invite(context.Background(), []byte("invite"), nextDayInUTC); err != nil {
		t.Errorf("invite on the next UTC day: %v, want it still open", err)
	}
	if invites, err := store.OpenInvites(context.Background(), nextDayInUTC); err != nil || len(invites) != 1 {
		t.Errorf("open invites = %+v (%v), want it listed", invites, err)
	}
}

func TestOpenInvitationsAndSessionsSurviveDroppingTheirExpiry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range migrations[:12] {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"PRAGMA user_version = 12",
		"INSERT INTO admins (id, name, roles, user_handle, created_on, invited_on) VALUES (1, 'Made-up Admin', 'operator', x'01', '2026-12-15', '2026-12-15')",
		fmt.Sprintf("INSERT INTO admin_sessions (token_hash, admin_id, expires_at) VALUES (x'02', 1, %d)", now.Add(time.Hour).Unix()),
		fmt.Sprintf("INSERT INTO admin_invites (token_hash, name, roles, expires_at, invited_on) VALUES (x'03', 'Made-up Invitee', 'guardian', %d, '2026-12-15')", now.Add(time.Hour).Unix()),
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	database.Close()

	store, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if columns := count(t, store, "SELECT count(*) FROM pragma_table_info('admin_sessions') WHERE name = 'expires_at'") + count(t, store, "SELECT count(*) FROM pragma_table_info('admin_invites') WHERE name = 'expires_at'"); columns != 0 {
		t.Errorf("%d expires_at columns remain, want none", columns)
	}
	if found, err := store.Session(context.Background(), []byte{0x02}); err != nil || found.ID != 1 {
		t.Errorf("session: admin %d (%v), want it kept", found.ID, err)
	}
	if invite, err := store.Invite(context.Background(), []byte{0x03}, now); err != nil || invite.Name != "Made-up Invitee" {
		t.Errorf("invite = %+v (%v), want it still open", invite, err)
	}
}

func TestInviteDayIsTheUTCDayWhateverTheAuditDaysZone(t *testing.T) {
	store := openStore(t)
	// 2026-12-15 20:00 UTC, which is already 2026-12-16 in UTC+13.
	madeAt := time.Date(2026, 12, 16, 9, 0, 0, 0, time.FixedZone("UTC+13", 13*60*60))
	if err := store.CreateInvite(context.Background(), "Operator", []string{"operator"}, []byte("invite"), invitation("Operator", madeAt)); err != nil {
		t.Fatal(err)
	}

	_, err := store.Invite(context.Background(), []byte("invite"), time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC))

	expectError(t, err, ErrUnauthorised)
}

func passkeyRemoval(admin AdminID) Audit {
	return Audit{Admin: admin, Action: "passkey-remove", Target: fmt.Sprintf("admin %d", admin), Day: now}
}

func passkeyNames(t *testing.T, store *Store, admin AdminID) []string {
	t.Helper()
	passkeys, err := store.Passkeys(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, passkey := range passkeys {
		names = append(names, passkey.Name)
	}
	return names
}

func TestRemovePasskeyForgetsOneOfTheAdminsPasskeys(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	if err := store.AddPasskey(context.Background(), admin, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(admin, now)); err != nil {
		t.Fatal(err)
	}

	if err := store.RemovePasskey(context.Background(), admin, []byte("passkey admin"), passkeyRemoval(admin)); err != nil {
		t.Fatal(err)
	}

	if names := passkeyNames(t, store, admin); !slices.Equal(names, []string{"work laptop"}) {
		t.Errorf("passkeys = %q, want only work laptop", names)
	}
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Made-up admin", Action: "passkey-remove", Target: fmt.Sprintf("admin %d", admin)})
}

func TestRemovePasskeyRefusesTheAdminsLastPasskey(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")

	expectError(t, store.RemovePasskey(context.Background(), admin, []byte("passkey admin"), passkeyRemoval(admin)), ErrLastPasskey)

	if names := passkeyNames(t, store, admin); len(names) != 1 {
		t.Errorf("passkeys = %q, want the one kept", names)
	}
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Made-up admin", Action: "passkey-registered", Target: fmt.Sprintf("admin %d", admin)})
}

func TestRemovePasskeyRefusesAnotherAdminsPasskey(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	if err := store.AddPasskey(context.Background(), admin, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(admin, now)); err != nil {
		t.Fatal(err)
	}
	other := givenSignedInAdmin(t, store, "other", "operator")
	if err := store.AddPasskey(context.Background(), other, []byte("other second id"), []byte(`{}`), "phone", passkeyAddition(other, now)); err != nil {
		t.Fatal(err)
	}

	expectError(t, store.RemovePasskey(context.Background(), admin, []byte("passkey other"), passkeyRemoval(admin)), ErrPasskeyUnknown)
	expectError(t, store.RemovePasskey(context.Background(), admin, []byte("no such id"), passkeyRemoval(admin)), ErrPasskeyUnknown)

	if names := passkeyNames(t, store, other); len(names) != 2 {
		t.Errorf("the other admin's passkeys = %q, want both", names)
	}
}

func TestRemovePasskeyIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	admin := givenSignedInAdmin(t, store, "admin", "operator")
	if err := store.AddPasskey(context.Background(), admin, []byte("second id"), []byte(`{}`), "work laptop", passkeyAddition(admin, now)); err != nil {
		t.Fatal(err)
	}
	failAuditEntries(t, store)

	if err := store.RemovePasskey(context.Background(), admin, []byte("second id"), passkeyRemoval(admin)); err == nil {
		t.Fatal("passkey removed with no audit entry")
	}

	if names := passkeyNames(t, store, admin); len(names) != 2 {
		t.Errorf("passkeys = %q, want both", names)
	}
}
