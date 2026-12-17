package store

import (
	"context"
	"testing"

	"github.com/Antala/rlp-backend/internal/recordtest"
)

func officerWithdraws(t *testing.T, store *Store, speaker string) {
	t.Helper()
	if err := store.WithdrawSpeaker(context.Background(), speaker, officerWithdrawal(speaker)); err != nil {
		t.Fatal(err)
	}
}

func officerWithdrawal(speaker string) Audit {
	return Audit{Action: "speaker-withdraw", Target: speaker, Day: today}
}

func TestOfficerWithdrawalRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	speaker, _ := seed(t, store, createDevice(t, store, "Phone 1"))

	officerWithdraws(t, store, speaker.Speaker)

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "speaker-withdraw", Target: speaker.Speaker})
}

func TestOfficerWithdrawalIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	speaker, recording := seed(t, store, createDevice(t, store, "Phone 1"))
	failAuditEntries(t, store)

	if err := store.WithdrawSpeaker(context.Background(), speaker.Speaker, officerWithdrawal(speaker.Speaker)); err == nil {
		t.Fatal("withdrawn with no audit entry")
	}

	for table, want := range map[string]int{"speakers WHERE speaker = ?1": 1, "recordings WHERE id = ?2": 1, "tombstones": 0, "blob_deletions": 0} {
		if rows := count(t, store, "SELECT count(*) FROM "+table, speaker.Speaker, recording.ID); rows != want {
			t.Errorf("%s: %d rows, want %d", table, rows, want)
		}
	}
}

func TestReplayedWithdrawalRecordsNoAuditEntry(t *testing.T) {
	store := openStore(t)
	speaker, _ := seed(t, store, createDevice(t, store, "Phone 1"))

	if err := store.ReplayWithdrawal(context.Background(), speaker.Speaker, today); err != nil {
		t.Fatal(err)
	}

	if tombstones := count(t, store, "SELECT count(*) FROM tombstones WHERE speaker = ?", speaker.Speaker); tombstones != 1 {
		t.Error("no tombstone")
	}
	if entries := count(t, store, "SELECT count(*) FROM audit_log"); entries != 0 {
		t.Errorf("%d audit entries, want none", entries)
	}
}

func TestOfficerWithdrawalDeletesAHeldSpeakerAndKeepsTheirDevice(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	speaker, recording := seed(t, store, owner)
	checker, _ := seed(t, store, owner)
	givenValidation(t, store, owner, recordtest.Validation(recording.ID, checker.Speaker))

	officerWithdraws(t, store, speaker.Speaker)

	for _, table := range []string{"speakers WHERE speaker = ?1", "recordings WHERE speaker = ?1", "validations WHERE recording = ?2"} {
		if left := count(t, store, "SELECT count(*) FROM "+table, speaker.Speaker, recording.ID); left != 0 {
			t.Errorf("%s: %d rows left", table, left)
		}
	}
	if tombstones := count(t, store, "SELECT count(*) FROM tombstones WHERE speaker = ? AND device_id = ? AND variety = ? AND withdrawn_on = '2026-12-15'", speaker.Speaker, owner, speaker.Variety); tombstones != 1 {
		t.Error("no tombstone owned by the speaker's device")
	}
	_, err := store.PutSpeaker(context.Background(), owner, speaker, today)
	expectError(t, err, ErrSpeakerWithdrawn)
	_, err = store.PutSpeaker(context.Background(), other, speaker, today)
	expectError(t, err, ErrOwnedElsewhere)
}

func TestOfficerWithdrawalOfAnUnseenSpeakerRefusesThemFromEveryDevice(t *testing.T) {
	store := openStore(t)
	first := createDevice(t, store, "Phone 1")
	second := createDevice(t, store, "Phone 2")
	speaker := recordtest.Speaker()

	officerWithdraws(t, store, speaker.Speaker)

	if tombstones := count(t, store, "SELECT count(*) FROM tombstones WHERE speaker = ? AND device_id IS NULL AND withdrawn_on = '2026-12-15'", speaker.Speaker); tombstones != 1 {
		t.Error("no tombstone without a device")
	}
	for _, device := range []DeviceID{first, second} {
		_, err := store.PutSpeaker(context.Background(), device, speaker, today)
		expectError(t, err, ErrSpeakerWithdrawn)
		_, err = store.PutRecording(context.Background(), device, recordtest.Recording(speaker.Speaker))
		expectError(t, err, ErrSpeakerWithdrawn)
	}
}

func TestAPhoneMayWithdrawASpeakerAnOfficerWithdrewFirst(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()
	officerWithdraws(t, store, speaker.Speaker)

	result, err := store.PutSpeaker(context.Background(), device, recordtest.Withdrawal(speaker), today)

	expectResult(t, result, err, Withdrawn)
}

func TestOfficerWithdrawalIsRepeatable(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, _ := seed(t, store, device)
	officerWithdraws(t, store, speaker.Speaker)

	officerWithdraws(t, store, speaker.Speaker)

	if tombstones := count(t, store, "SELECT count(*) FROM tombstones WHERE device_id = ?", device); tombstones != 1 {
		t.Errorf("%d tombstones, want the first kept", tombstones)
	}
}

func TestContentsLeavesOutATombstoneWithNoRow(t *testing.T) {
	store := openStore(t)
	officerWithdraws(t, store, recordtest.SpeakerID())

	contents, err := store.Contents(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(contents.Tombstones) != 0 {
		t.Errorf("tombstones = %+v, want none: there is no variety or consent day to write", contents.Tombstones)
	}
}
