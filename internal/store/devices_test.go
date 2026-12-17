package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

func givenEnrolment(t *testing.T, store *Store, codeHash []byte, expiresAt time.Time) {
	t.Helper()
	if err := store.CreateEnrolment(context.Background(), "Phone 1", codeHash, expiresAt, enrol("Phone 1")); err != nil {
		t.Fatal(err)
	}
}

func TestRedeemCreatesADeviceWithTheEnrolmentsLabel(t *testing.T) {
	store := openStore(t)
	givenEnrolment(t, store, []byte("code"), now.Add(time.Hour))

	device, err := store.Redeem(context.Background(), []byte("code"), []byte("token"), now)

	if err != nil {
		t.Fatal(err)
	}
	if labelled := count(t, store, "SELECT count(*) FROM devices WHERE id = ? AND label = 'Phone 1' AND created_on = '2026-12-15'", device); labelled != 1 {
		t.Error("no device with the enrolment's label and today's day")
	}
}

func TestRedeemIsSingleUse(t *testing.T) {
	store := openStore(t)
	givenEnrolment(t, store, []byte("code"), now.Add(time.Hour))
	if _, err := store.Redeem(context.Background(), []byte("code"), []byte("token 1"), now); err != nil {
		t.Fatal(err)
	}

	_, err := store.Redeem(context.Background(), []byte("code"), []byte("token 2"), now)

	expectError(t, err, ErrUnauthorised)
}

func TestRedeemRefusesAnExpiredCode(t *testing.T) {
	store := openStore(t)
	givenEnrolment(t, store, []byte("code"), now)

	_, err := store.Redeem(context.Background(), []byte("code"), []byte("token"), now)

	expectError(t, err, ErrUnauthorised)
	if left := count(t, store, "SELECT count(*) FROM enrolments"); left != 0 {
		t.Errorf("%d enrolments left, want the expired one deleted", left)
	}
}

func TestRedeemRefusesAnUnknownCode(t *testing.T) {
	store := openStore(t)

	_, err := store.Redeem(context.Background(), []byte("code"), []byte("token"), now)

	expectError(t, err, ErrUnauthorised)
}

func TestAuthenticateFindsTheDeviceAndRecordsTheDay(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")

	found, err := store.Authenticate(context.Background(), []byte("Phone 1"), today.AddDate(0, 0, 2))

	if err != nil {
		t.Fatal(err)
	}
	if found != device {
		t.Errorf("device = %d, want %d", found, device)
	}
	if seen := count(t, store, "SELECT count(*) FROM devices WHERE id = ? AND last_seen_on = '2026-12-17'", device); seen != 1 {
		t.Error("last-seen day not recorded")
	}
}

func TestAuthenticateWritesTheLastSeenDayOnlyWhenItChanges(t *testing.T) {
	store := openStore(t)
	createDevice(t, store, "Phone 1")
	if _, err := store.database.Exec(`
		CREATE TABLE device_updates (day TEXT);
		CREATE TRIGGER device_updated AFTER UPDATE ON devices BEGIN INSERT INTO device_updates VALUES (new.last_seen_on); END`); err != nil {
		t.Fatal(err)
	}

	for _, day := range []time.Time{today.AddDate(0, 0, 1), today.AddDate(0, 0, 1), today.AddDate(0, 0, 2)} {
		if _, err := store.Authenticate(context.Background(), []byte("Phone 1"), day); err != nil {
			t.Fatal(err)
		}
	}

	if updates := count(t, store, "SELECT count(*) FROM device_updates"); updates != 2 {
		t.Errorf("%d updates, want one per new day", updates)
	}
}

func TestAuthenticateRefusesAnUnknownToken(t *testing.T) {
	store := openStore(t)
	createDevice(t, store, "Phone 1")

	_, err := store.Authenticate(context.Background(), []byte("another"), today)

	expectError(t, err, ErrUnauthorised)
}

func TestAuthenticateRefusesARevokedDevice(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	if err := store.LeaveDevice(context.Background(), device, today); err != nil {
		t.Fatal(err)
	}

	_, err := store.Authenticate(context.Background(), []byte("Phone 1"), today)

	expectError(t, err, ErrRevoked)
}

func TestRedeemingAReenrolmentReplacesTheTokenAndKeepsWhatTheDeviceOwns(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, _ := seed(t, store, device)
	if err := store.RevokeDevice(context.Background(), device, deviceRevocation(device)); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateReenrolment(context.Background(), device, []byte("code"), now.Add(time.Hour), reenrol(device)); err != nil {
		t.Fatal(err)
	}

	redeemed, err := store.Redeem(context.Background(), []byte("code"), []byte("new token"), now)

	if err != nil {
		t.Fatal(err)
	}
	if redeemed != device {
		t.Errorf("device = %d, want %d", redeemed, device)
	}
	if found, err := store.Authenticate(context.Background(), []byte("new token"), today); err != nil || found != device {
		t.Errorf("new token: device %d, error %v; want %d", found, err, device)
	}
	_, err = store.Authenticate(context.Background(), []byte("Phone 1"), today)
	expectError(t, err, ErrUnauthorised)
	result, err := store.PutSpeaker(context.Background(), device, speaker, today)
	expectResult(t, result, err, Unchanged)
	if devices := count(t, store, "SELECT count(*) FROM devices"); devices != 1 {
		t.Errorf("%d devices, want the one", devices)
	}
}

func TestReenrolmentOfAnUnknownDeviceIsRefused(t *testing.T) {
	store := openStore(t)

	err := store.CreateReenrolment(context.Background(), 42, []byte("code"), now.Add(time.Hour), reenrol(42))

	expectError(t, err, ErrDeviceUnknown)
	if entries := count(t, store, "SELECT count(*) FROM audit_log"); entries != 0 {
		t.Errorf("%d audit entries, want none", entries)
	}
}

func enrol(label string) Audit {
	return Audit{Action: "device-enrol", Target: label, Day: now}
}

func reenrol(device DeviceID) Audit {
	return Audit{Action: "device-reenrol", Target: fmt.Sprintf("%d", device), Day: now}
}

func TestCreateEnrolmentRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)

	givenEnrolment(t, store, []byte("code"), now.Add(time.Hour))

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "device-enrol", Target: "Phone 1"})
}

func TestCreateEnrolmentIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	failAuditEntries(t, store)

	if err := store.CreateEnrolment(context.Background(), "Phone 1", []byte("code"), now.Add(time.Hour), enrol("Phone 1")); err == nil {
		t.Fatal("enrolment created with no audit entry")
	}

	_, err := store.Redeem(context.Background(), []byte("code"), []byte("token"), now)
	expectError(t, err, ErrUnauthorised)
}

func TestCreateReenrolmentRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")

	if err := store.CreateReenrolment(context.Background(), device, []byte("code"), now.Add(time.Hour), reenrol(device)); err != nil {
		t.Fatal(err)
	}

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "device-reenrol", Target: fmt.Sprintf("%d", device)})
}

func TestCreateReenrolmentIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	failAuditEntries(t, store)

	if err := store.CreateReenrolment(context.Background(), device, []byte("code"), now.Add(time.Hour), reenrol(device)); err == nil {
		t.Fatal("re-enrolment created with no audit entry")
	}

	_, err := store.Redeem(context.Background(), []byte("code"), []byte("token"), now)
	expectError(t, err, ErrUnauthorised)
}

func TestDeleteExpiredEnrolmentsKeepsLiveOnes(t *testing.T) {
	store := openStore(t)
	givenEnrolment(t, store, []byte("expired"), now)
	givenEnrolment(t, store, []byte("live"), now.Add(time.Second))

	if err := store.DeleteExpiredEnrolments(context.Background(), now); err != nil {
		t.Fatal(err)
	}

	if expired := count(t, store, "SELECT count(*) FROM enrolments WHERE code_hash = ?", []byte("expired")); expired != 0 {
		t.Error("expired enrolment kept")
	}
	if live := count(t, store, "SELECT count(*) FROM enrolments WHERE code_hash = ?", []byte("live")); live != 1 {
		t.Error("live enrolment deleted")
	}
}
