package store

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
)

func TestOverviewCountsRecordingsAndSecondsByTextStatusVarietyAndScope(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	trainer := recordtest.Speaker()
	trainer.Scopes = []string{"phrasebook", "training"}
	givenSpeaker(t, store, device, trainer)
	other := recordtest.Speaker()
	other.Variety = "eky"
	other.Scopes = []string{"phrasebook", "share"}
	givenSpeaker(t, store, device, other)
	withdrawn, _ := seed(t, store, device)
	givenSpeaker(t, store, device, recordtest.Withdrawal(withdrawn))

	var checked record.Recording
	for index, status := range []string{"transcribed", "transcribed", "validated"} {
		recording := recordtest.Recording(trainer.Speaker)
		recording.TextStatus = status
		recording.DurationSeconds = 2
		givenRecording(t, store, device, recording)
		if index == 0 {
			checked = recording
		}
	}
	otherRecording := recordtest.Recording(other.Speaker)
	otherRecording.TextStatus = "prompt"
	otherRecording.DurationSeconds = 4
	givenRecording(t, store, device, otherRecording)
	if err := store.MarkRecordingAudio(context.Background(), device, otherRecording.ID, "digest"); err != nil {
		t.Fatal(err)
	}
	checker, _ := seed(t, store, device)
	correction := recordtest.Validation(checked.ID, checker.Speaker)
	corrected := "A made-up correction"
	correction.Verdict = "bad"
	correction.CorrectedText = &corrected
	givenValidation(t, store, device, correction)

	overview, err := store.Overview(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	// The checker's own recording lasts 2.5 s and is transcribed, with every scope.
	if overview.Speakers != 3 || overview.Withdrawn != 1 || overview.Recordings != 5 || overview.AudioStored != 1 || overview.Seconds != 12.5 {
		t.Errorf("totals = %+v", overview)
	}
	expectTallies(t, "text status", overview.ByTextStatus, []Tally{{"prompt", 1, 4}, {"transcribed", 3, 6.5}, {"validated", 1, 2}})
	expectTallies(t, "variety", overview.ByVariety, []Tally{{"eky", 1, 4}, {"kyu", 4, 8.5}})
	expectTallies(t, "scope", overview.ByScope, []Tally{{"phrasebook", 5, 12.5}, {"share", 2, 6.5}, {"training", 4, 8.5}})
	if !slices.Equal(overview.Checks, []Tally{{Key: "bad", Recordings: 1}}) || overview.Corrected != 1 {
		t.Errorf("checks = %+v, corrected %d", overview.Checks, overview.Corrected)
	}
}

func expectTallies(t *testing.T, name string, got, want []Tally) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("by %s = %+v, want %+v", name, got, want)
	}
}

func TestDevicesListsEachWithWhatItOwns(t *testing.T) {
	store := openStore(t)
	first := createDevice(t, store, "Phone 1")
	second := createDevice(t, store, "Phone 2")
	seed(t, store, first)
	seed(t, store, first)
	if err := store.RevokeDevice(context.Background(), second, deviceRevocation(second)); err != nil {
		t.Fatal(err)
	}

	devices, err := store.Devices(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	want := []Device{
		{ID: first, Label: "Phone 1", CreatedOn: "2026-12-15", Speakers: 2, Recordings: 2},
		{ID: second, Label: "Phone 2", CreatedOn: "2026-12-15", RevokedOn: "2026-12-15"},
	}
	if !slices.Equal(devices, want) {
		t.Errorf("devices = %+v, want %+v", devices, want)
	}
}

func TestRelabelDevice(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")

	if err := store.RelabelDevice(context.Background(), device, "Phone 9", relabelling(device)); err != nil {
		t.Fatal(err)
	}

	if labelled := count(t, store, "SELECT count(*) FROM devices WHERE label = 'Phone 9'"); labelled != 1 {
		t.Error("label not changed")
	}
	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "device-label", Target: fmt.Sprintf("%d", device)})
	expectError(t, store.RelabelDevice(context.Background(), 42, "Phone 9", relabelling(42)), ErrDeviceUnknown)
	if entries := count(t, store, "SELECT count(*) FROM audit_log"); entries != 1 {
		t.Errorf("%d audit entries, want only the relabelling", entries)
	}
}

func relabelling(device DeviceID) Audit {
	return Audit{Action: "device-label", Target: fmt.Sprintf("%d", device), Day: today}
}

func deviceRevocation(device DeviceID) Audit {
	return Audit{Action: "device-revoke", Target: fmt.Sprintf("%d", device), Day: today}
}

func TestRelabelDeviceIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	failAuditEntries(t, store)

	if err := store.RelabelDevice(context.Background(), device, "Phone 9", relabelling(device)); err == nil {
		t.Fatal("relabelled with no audit entry")
	}

	if labelled := count(t, store, "SELECT count(*) FROM devices WHERE label = 'Phone 1'"); labelled != 1 {
		t.Error("label changed")
	}
}

func TestRevokeDeviceRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")

	if err := store.RevokeDevice(context.Background(), device, deviceRevocation(device)); err != nil {
		t.Fatal(err)
	}

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "device-revoke", Target: fmt.Sprintf("%d", device)})
}

func TestRevokeDeviceIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	failAuditEntries(t, store)

	if err := store.RevokeDevice(context.Background(), device, deviceRevocation(device)); err == nil {
		t.Fatal("revoked with no audit entry")
	}

	if found, err := store.Authenticate(context.Background(), []byte("Phone 1"), today); err != nil || found != device {
		t.Errorf("device %d (%v), want %d still authenticating", found, err, device)
	}
}

// Withdrawals are newest first.
func TestWithdrawalsShowWhatIsLeftToDelete(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, _ := seed(t, store, device)
	snapshotSpeakers := []string{speaker.Speaker}
	for range 2 {
		if err := store.RecordSnapshot(context.Background(), today, snapshotSpeakers); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.MarkSnapshotDestroyed(context.Background(), 1, snapshotDestruction(1, today)); err != nil {
		t.Fatal(err)
	}
	officerWithdraws(t, store, speaker.Speaker)
	unseen := recordtest.SpeakerID()
	officerWithdraws(t, store, unseen)

	withdrawals, err := store.Withdrawals(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	want := []Withdrawal{
		{Speaker: unseen, WithdrawnOn: "2026-12-15", BackupsAgeOutOn: "2027-01-14"},
		{Speaker: speaker.Speaker, WithdrawnOn: "2026-12-15", BlobsPending: 2, Snapshots: 2, SnapshotsDestroyed: 1, SnapshotsHolding: []int64{2}, BackupsAgeOutOn: "2027-01-14"},
	}
	if !slices.EqualFunc(withdrawals, want, equalWithdrawals) {
		t.Errorf("withdrawals = %+v, want %+v", withdrawals, want)
	}
}

func equalWithdrawals(a, b Withdrawal) bool {
	held := slices.Equal(a.SnapshotsHolding, b.SnapshotsHolding)
	a.SnapshotsHolding, b.SnapshotsHolding = nil, nil
	return held && reflect.DeepEqual(a, b)
}

func TestWithdrawalsNameOnlyTheUndestroyedSnapshotsHoldingTheSpeaker(t *testing.T) {
	store := openStore(t)
	speaker := recordtest.SpeakerID()
	for _, speakers := range [][]string{{recordtest.SpeakerID()}, {speaker}, {speaker}} {
		if err := store.RecordSnapshot(context.Background(), today, speakers); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.MarkSnapshotDestroyed(context.Background(), 3, snapshotDestruction(3, today)); err != nil {
		t.Fatal(err)
	}
	officerWithdraws(t, store, speaker)

	withdrawals, err := store.Withdrawals(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(withdrawals) != 1 || !slices.Equal(withdrawals[0].SnapshotsHolding, []int64{2}) {
		t.Errorf("withdrawals = %+v, want snapshot 2 alone still holding the speaker", withdrawals)
	}
}

func TestSnapshotsListTheRegisterAndMarkOneDestroyedOnce(t *testing.T) {
	store := openStore(t)
	if err := store.RecordSnapshot(context.Background(), today, []string{recordtest.SpeakerID(), recordtest.SpeakerID()}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkSnapshotDestroyed(context.Background(), 1, snapshotDestruction(1, today)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkSnapshotDestroyed(context.Background(), 1, snapshotDestruction(1, today.AddDate(0, 0, 1))); err != nil {
		t.Fatal(err)
	}

	snapshots, err := store.Snapshots(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(snapshots, []Snapshot{{ID: 1, TakenOn: "2026-12-15", DestroyedOn: "2026-12-15", Speakers: 2}}) {
		t.Errorf("snapshots = %+v", snapshots)
	}
	expectError(t, store.MarkSnapshotDestroyed(context.Background(), 2, snapshotDestruction(2, today)), ErrSnapshotUnknown)
	if entries := count(t, store, "SELECT count(*) FROM audit_log"); entries != 2 {
		t.Errorf("%d audit entries, want one for each marking of the known snapshot", entries)
	}
}

func snapshotDestruction(id int64, day time.Time) Audit {
	return Audit{Action: "snapshot-destroyed", Target: fmt.Sprintf("%d", id), Day: day}
}

func TestMarkSnapshotDestroyedRecordsItsAuditEntry(t *testing.T) {
	store := openStore(t)
	if err := store.RecordSnapshot(context.Background(), today, []string{recordtest.SpeakerID()}); err != nil {
		t.Fatal(err)
	}

	if err := store.MarkSnapshotDestroyed(context.Background(), 1, snapshotDestruction(1, today)); err != nil {
		t.Fatal(err)
	}

	expectLastAudit(t, store, AuditEntry{Day: "2026-12-15", Action: "snapshot-destroyed", Target: "1"})
}

func TestMarkSnapshotDestroyedIsUndoneWhenItsAuditEntryFails(t *testing.T) {
	store := openStore(t)
	if err := store.RecordSnapshot(context.Background(), today, []string{recordtest.SpeakerID()}); err != nil {
		t.Fatal(err)
	}
	failAuditEntries(t, store)

	if err := store.MarkSnapshotDestroyed(context.Background(), 1, snapshotDestruction(1, today)); err == nil {
		t.Fatal("marked destroyed with no audit entry")
	}

	if destroyed := count(t, store, "SELECT count(*) FROM snapshots WHERE destroyed_on IS NOT NULL"); destroyed != 0 {
		t.Error("snapshot marked destroyed")
	}
}

func TestOverviewCountsEachScopeByNameWhereverItSitsInTheList(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	for _, scopes := range [][]string{{"phrasebook", "training"}, {"phrasebook", "share"}} {
		speaker := recordtest.Speaker()
		speaker.Scopes = scopes
		givenSpeaker(t, store, device, speaker)
		recording := recordtest.Recording(speaker.Speaker)
		recording.DurationSeconds = 2
		givenRecording(t, store, device, recording)
	}

	overview, err := store.Overview(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	expectTallies(t, "scope", overview.ByScope, []Tally{{"phrasebook", 2, 4}, {"share", 1, 2}, {"training", 1, 2}})
}

func TestRevokeDeviceRefusesAnUnknownDeviceAndRecordsNothing(t *testing.T) {
	store := openStore(t)

	err := store.RevokeDevice(context.Background(), 42, deviceRevocation(42))

	expectError(t, err, ErrDeviceUnknown)
	if entries, err := store.AuditLog(context.Background(), 1); err != nil || len(entries) != 0 {
		t.Errorf("audit log = %+v (%v), want empty", entries, err)
	}
}

func TestRevokingARevokedDeviceKeepsItsFirstDay(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	if err := store.RevokeDevice(context.Background(), device, deviceRevocation(device)); err != nil {
		t.Fatal(err)
	}
	later := Audit{Action: "device-revoke", Target: fmt.Sprintf("%d", device), Day: today.AddDate(0, 0, 1)}

	if err := store.RevokeDevice(context.Background(), device, later); err != nil {
		t.Fatalf("revoking again: %v, want it quietly accepted", err)
	}
	devices, err := store.Devices(context.Background())
	if err != nil || len(devices) != 1 || devices[0].RevokedOn != day(today) {
		t.Errorf("devices = %+v (%v), want revoked on %s", devices, err, day(today))
	}
}
