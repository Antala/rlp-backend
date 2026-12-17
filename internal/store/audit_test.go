package store

import (
	"context"
	"fmt"
	"testing"
)

func TestAuditLogListsEntriesNewestFirstWithTheDayOnly(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	if err := store.AppendAudit(context.Background(), 0, "invite", "Operator", now); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendAudit(context.Background(), admin.ID, "withdraw", "spk-000000", now); err != nil {
		t.Fatal(err)
	}

	entries, err := store.AuditLog(context.Background(), 2)

	if err != nil {
		t.Fatal(err)
	}
	want := []AuditEntry{
		{Day: "2026-12-15", Admin: "Operator", Action: "withdraw", Target: "spk-000000"},
		{Day: "2026-12-15", Admin: "", Action: "invite", Target: "Operator"},
	}
	if len(entries) != 2 || entries[0] != want[0] || entries[1] != want[1] {
		t.Errorf("entries = %+v, want %+v", entries, want)
	}
}

func TestAuditLogRefusesUpdateAndDelete(t *testing.T) {
	store := openStore(t)
	if err := store.AppendAudit(context.Background(), 0, "invite", "Operator", now); err != nil {
		t.Fatal(err)
	}

	for _, statement := range []string{"UPDATE audit_log SET action = 'other'", "DELETE FROM audit_log"} {
		if _, err := store.database.Exec(statement); err == nil {
			t.Errorf("%s succeeded, want it refused", statement)
		}
	}
	if entries := count(t, store, "SELECT count(*) FROM audit_log WHERE action = 'invite'"); entries != 1 {
		t.Errorf("%d entries left, want 1", entries)
	}
}

func TestBreachLogListsEntriesNewestFirstAndRefusesChange(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	for _, summary := range []string{"A made-up first breach", "A made-up second breach"} {
		if _, err := store.RecordBreach(context.Background(), admin.ID, "2026-12-14", summary, now, breachRecording(admin.ID)); err != nil {
			t.Fatal(err)
		}
	}

	breaches, err := store.Breaches(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(breaches) != 2 || breaches[0].Summary != "A made-up second breach" || breaches[0].NoticedOn != "2026-12-14" || breaches[0].RecordedOn != "2026-12-15" || breaches[0].Admin != "Operator" {
		t.Errorf("breaches = %+v", breaches)
	}
	for _, statement := range []string{"UPDATE breaches SET summary = 'other'", "DELETE FROM breaches"} {
		if _, err := store.database.Exec(statement); err == nil {
			t.Errorf("%s succeeded, want it refused", statement)
		}
	}
}

func breachRecording(admin AdminID) func(int64) Audit {
	return func(breach int64) Audit {
		return Audit{Admin: admin, Action: "breach-recorded", Target: fmt.Sprintf("%d", breach), Day: now}
	}
}

func TestRecordBreachRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)

	breach, err := store.RecordBreach(context.Background(), admin.ID, "2026-12-14", "A made-up breach", now, breachRecording(admin.ID))

	if err != nil {
		t.Fatal(err)
	}
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Admin: "Operator", Action: "breach-recorded", Target: fmt.Sprintf("%d", breach)})
}

func TestRecordBreachIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	admin := givenAdmin(t, store)
	failAuditEntries(t, store)

	if _, err := store.RecordBreach(context.Background(), admin.ID, "2026-12-14", "A made-up breach", now, breachRecording(admin.ID)); err == nil {
		t.Fatal("breach recorded with no audit entry")
	}

	if breaches, err := store.Breaches(context.Background()); err != nil || len(breaches) != 0 {
		t.Errorf("breaches = %+v (%v), want none", breaches, err)
	}
}
