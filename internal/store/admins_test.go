package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func givenInvite(t *testing.T, store *Store, tokenHash []byte, expiresAt time.Time) {
	t.Helper()
	if err := store.CreateInvite(context.Background(), "Operator", []string{"operator", "guardian"}, tokenHash, expiresAt); err != nil {
		t.Fatal(err)
	}
}

func givenAdmin(t *testing.T, store *Store) Admin {
	t.Helper()
	givenInvite(t, store, []byte("invite"), now.Add(time.Hour))
	id, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("handle"), []byte("credential id"), []byte(`{"id":"x"}`), now)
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

func TestInviteIsReadableUntilItExpires(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now.Add(time.Hour))

	invite, err := store.Invite(context.Background(), []byte("invite"), now)

	if err != nil {
		t.Fatal(err)
	}
	if invite.Name != "Operator" || !slices.Equal(invite.Roles, []string{"operator", "guardian"}) {
		t.Errorf("invite = %+v", invite)
	}
	_, err = store.Invite(context.Background(), []byte("invite"), now.Add(time.Hour))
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
	_, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("other handle"), []byte("other id"), []byte(`{}`), now)
	expectError(t, err, ErrUnauthorised)
}

func TestAcceptingAnExpiredInviteIsRefused(t *testing.T) {
	store := openStore(t)
	givenInvite(t, store, []byte("invite"), now)

	_, err := store.AcceptInvite(context.Background(), []byte("invite"), []byte("handle"), []byte("id"), []byte(`{}`), now)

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

func TestAnUnknownUserHandleIsUnauthorised(t *testing.T) {
	store := openStore(t)

	_, err := store.AdminByUserHandle(context.Background(), []byte("nobody"))

	expectError(t, err, ErrUnauthorised)
}

func TestSessionIsExtendedByUseAndEndsAfterTheIdleLimit(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	idle := 8 * time.Hour
	if err := store.CreateSession(context.Background(), []byte("session"), admin.ID, now.Add(idle)); err != nil {
		t.Fatal(err)
	}

	later := now.Add(7 * time.Hour)
	found, err := store.Session(context.Background(), []byte("session"), later, idle)
	if err != nil || found.ID != admin.ID {
		t.Fatalf("session after 7 hours: admin %d, error %v", found.ID, err)
	}
	if _, err := store.Session(context.Background(), []byte("session"), later.Add(idle-time.Second), idle); err != nil {
		t.Fatalf("session within 8 hours of its last use: %v", err)
	}

	_, err = store.Session(context.Background(), []byte("session"), later.Add(2*idle), idle)
	expectError(t, err, ErrUnauthorised)
}

func TestDeletedSessionIsUnauthorised(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	if err := store.CreateSession(context.Background(), []byte("session"), admin.ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteSession(context.Background(), []byte("session")); err != nil {
		t.Fatal(err)
	}

	_, err := store.Session(context.Background(), []byte("session"), now, time.Hour)
	expectError(t, err, ErrUnauthorised)
}
