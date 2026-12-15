package store

import (
	"context"
	"slices"
	"testing"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
)

func TestContentsHoldsTheRowsInUploadOrderWithWhatAudioIsStored(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	first, firstRecording := seed(t, store, device)
	second, secondRecording := seed(t, store, device)
	withdrawn, _ := seed(t, store, device)
	givenValidation(t, store, device, recordtest.Validation(secondRecording.ID, first.Speaker))
	givenValidation(t, store, device, recordtest.Validation(firstRecording.ID, second.Speaker))
	givenSpeaker(t, store, device, recordtest.Withdrawal(withdrawn))
	if err := store.MarkRecordingAudio(context.Background(), device, secondRecording.ID, "digest"); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkConsentAudio(context.Background(), device, first.Speaker, "digest"); err != nil {
		t.Fatal(err)
	}

	contents, err := store.Contents(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(contents.Speakers) != 2 || !contents.Speakers[0].Row.Equal(first) || !contents.Speakers[0].ConsentAudioStored ||
		!contents.Speakers[1].Row.Equal(second) || contents.Speakers[1].ConsentAudioStored {
		t.Errorf("speakers = %+v, want the first with spoken consent stored, then the second without", contents.Speakers)
	}
	wantTombstone := record.Speaker{Speaker: withdrawn.Speaker, Variety: withdrawn.Variety, Scopes: []string{}, ConsentedOn: withdrawn.ConsentedOn, ConsentVersion: withdrawn.ConsentVersion, Withdrawn: true}
	if len(contents.Tombstones) != 1 || !contents.Tombstones[0].Equal(wantTombstone) {
		t.Errorf("tombstones = %+v, want %+v", contents.Tombstones, wantTombstone)
	}
	if len(contents.Recordings) != 2 || contents.Recordings[0].Row.ID != firstRecording.ID || contents.Recordings[0].AudioStored ||
		contents.Recordings[1].Row.ID != secondRecording.ID || !contents.Recordings[1].AudioStored {
		t.Errorf("recordings = %+v, want the first without audio, then the second with", contents.Recordings)
	}
	var checked []string
	for _, validation := range contents.Validations {
		checked = append(checked, validation.Recording)
	}
	if !slices.Equal(checked, []string{secondRecording.ID, firstRecording.ID}) {
		t.Errorf("validations of %v, want upload order", checked)
	}
}

func TestRecordSnapshotKeepsItsDayAndSpeakers(t *testing.T) {
	store := openStore(t)
	speakers := []string{recordtest.SpeakerID(), recordtest.SpeakerID()}

	if err := store.RecordSnapshot(context.Background(), today, speakers); err != nil {
		t.Fatal(err)
	}

	if snapshots := count(t, store, "SELECT count(*) FROM snapshots WHERE taken_on = '2026-12-15' AND destroyed_on IS NULL"); snapshots != 1 {
		t.Errorf("snapshots = %d, want 1", snapshots)
	}
	for _, speaker := range speakers {
		if listed := count(t, store, "SELECT count(*) FROM snapshot_speakers WHERE speaker = ?", speaker); listed != 1 {
			t.Errorf("speaker listed %d times, want once", listed)
		}
	}
}
