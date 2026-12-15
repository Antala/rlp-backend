package reconcile

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
	"github.com/Antala/rlp-backend/internal/wavtest"
)

var today = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

type fixture struct {
	rows   *store.Store
	blobs  *blob.FS
	device store.DeviceID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	directory := t.TempDir()
	rows, err := store.Open(context.Background(), filepath.Join(directory, "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("token hash"), today)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{rows: rows, blobs: blob.NewFS(filepath.Join(directory, "blobs")), device: device}
}

// speakerWithAudio stores a speaker and one recording, with their audio and spoken consent in the blob store.
func (f fixture) speakerWithAudio(t *testing.T) (record.Speaker, record.Recording) {
	t.Helper()
	speaker := recordtest.Speaker()
	recording := recordtest.Recording(speaker.Speaker)
	if _, err := f.rows.PutSpeaker(context.Background(), f.device, speaker, today); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rows.PutRecording(context.Background(), f.device, recording); err != nil {
		t.Fatal(err)
	}
	f.put(t, recording.Audio)
	f.put(t, *speaker.ConsentAudio)
	return speaker, recording
}

func (f fixture) withdraw(t *testing.T, speaker record.Speaker) {
	t.Helper()
	if _, err := f.rows.PutSpeaker(context.Background(), f.device, recordtest.Withdrawal(speaker), today); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) put(t *testing.T, key string) {
	t.Helper()
	if err := f.blobs.Put(context.Background(), key, bytes.NewReader(wavtest.Sine(0.1))); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) keys(t *testing.T, prefix string) []string {
	t.Helper()
	keys, err := f.blobs.List(context.Background(), prefix)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestDeleteQueuedRemovesAWithdrawnSpeakersAudio(t *testing.T) {
	f := newFixture(t)
	withdrawn, _ := f.speakerWithAudio(t)
	staying, stayingRecording := f.speakerWithAudio(t)
	f.withdraw(t, withdrawn)

	if err := DeleteQueued(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t, "audio/"); !slices.Equal(keys, []string{stayingRecording.Audio}) {
		t.Errorf("audio = %v, want only the staying speaker's", keys)
	}
	if keys := f.keys(t, "consent/"); !slices.Equal(keys, []string{*staying.ConsentAudio}) {
		t.Errorf("consent = %v, want only the staying speaker's", keys)
	}
	if queued, _ := f.rows.BlobDeletions(context.Background()); len(queued) != 0 {
		t.Errorf("queue = %v, want empty", queued)
	}
}

func TestMarkWithdrawalsWritesAnEmptyMarkerPerTombstone(t *testing.T) {
	f := newFixture(t)
	withdrawn, _ := f.speakerWithAudio(t)
	f.speakerWithAudio(t)
	f.withdraw(t, withdrawn)

	if err := MarkWithdrawals(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t, "withdrawals/"); !slices.Equal(keys, []string{"withdrawals/" + withdrawn.Speaker}) {
		t.Fatalf("markers = %v, want the withdrawn speaker's", keys)
	}
	marker, err := f.blobs.Open(context.Background(), "withdrawals/"+withdrawn.Speaker)
	if err != nil {
		t.Fatal(err)
	}
	defer marker.Close()
	if content, _ := bytes.NewBuffer(nil).ReadFrom(marker); content != 0 {
		t.Errorf("marker holds %d bytes, want 0", content)
	}
}

func TestDeleteUnlistedSweepsOrphans(t *testing.T) {
	f := newFixture(t)
	speaker, recording := f.speakerWithAudio(t)
	orphanAudio := "audio/" + recordtest.RecordingID() + ".wav"
	orphanConsent := "consent/" + recordtest.SpeakerID() + ".wav"
	f.put(t, orphanAudio)
	f.put(t, orphanConsent)

	if err := DeleteUnlisted(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t, "audio/"); !slices.Equal(keys, []string{recording.Audio}) {
		t.Errorf("audio = %v, want only the listed recording", keys)
	}
	if keys := f.keys(t, "consent/"); !slices.Equal(keys, []string{*speaker.ConsentAudio}) {
		t.Errorf("consent = %v, want only the listed spoken consent", keys)
	}
}

func TestDeleteUnlistedSweepsConsentTheSpeakerNoLongerLists(t *testing.T) {
	f := newFixture(t)
	speaker, _ := f.speakerWithAudio(t)
	speaker.ConsentAudio = nil
	if _, err := f.rows.PutSpeaker(context.Background(), f.device, speaker, today); err != nil {
		t.Fatal(err)
	}

	if err := DeleteUnlisted(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	if keys := f.keys(t, "consent/"); len(keys) != 0 {
		t.Errorf("consent = %v, want none", keys)
	}
}

func TestDeleteUnlistedLeavesOtherPrefixes(t *testing.T) {
	f := newFixture(t)
	f.put(t, "withdrawals/"+recordtest.SpeakerID())
	f.put(t, "backups/2026-12-14.sqlite")

	if err := DeleteUnlisted(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	if len(f.keys(t, "withdrawals/")) != 1 || len(f.keys(t, "backups/")) != 1 {
		t.Error("deleted a marker or a backup")
	}
}

func TestRunLeavesNothingOfAWithdrawnSpeakerButTheMarker(t *testing.T) {
	f := newFixture(t)
	withdrawn, _ := f.speakerWithAudio(t)
	f.withdraw(t, withdrawn)

	if err := Run(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	if keys := slices.Concat(f.keys(t, "audio/"), f.keys(t, "consent/")); len(keys) != 0 {
		t.Errorf("blobs = %v, want none", keys)
	}
	if keys := f.keys(t, "withdrawals/"); !slices.Equal(keys, []string{"withdrawals/" + withdrawn.Speaker}) {
		t.Errorf("markers = %v, want the withdrawn speaker's", keys)
	}
}

// failingDeletes refuses to delete the keys it lists, or every key when it lists none.
type failingDeletes struct {
	blob.Store
	keys []string
}

func (blobs failingDeletes) Delete(ctx context.Context, key string) error {
	if len(blobs.keys) == 0 || slices.Contains(blobs.keys, key) {
		return errors.New("made-up deletion failure")
	}
	return blobs.Store.Delete(ctx, key)
}

func TestRunMarksAWithdrawalWhenNoDeletionSucceeds(t *testing.T) {
	f := newFixture(t)
	withdrawn, _ := f.speakerWithAudio(t)
	f.withdraw(t, withdrawn)

	if err := Run(context.Background(), f.rows, failingDeletes{Store: f.blobs}); err == nil {
		t.Error("Run reported no error")
	}

	if keys := f.keys(t, "withdrawals/"); !slices.Equal(keys, []string{"withdrawals/" + withdrawn.Speaker}) {
		t.Errorf("markers = %v, want the withdrawn speaker's", keys)
	}
}

func TestRunDeletesWhatItCanPastAFailedDeletion(t *testing.T) {
	f := newFixture(t)
	withdrawn, recording := f.speakerWithAudio(t)
	f.withdraw(t, withdrawn)
	orphan := "audio/" + recordtest.RecordingID() + ".wav"
	f.put(t, orphan)

	if err := Run(context.Background(), f.rows, failingDeletes{Store: f.blobs, keys: []string{recording.Audio}}); err == nil {
		t.Error("Run reported no error")
	}

	if keys := f.keys(t, "consent/"); len(keys) != 0 {
		t.Errorf("consent = %v, want deleted", keys)
	}
	if keys := f.keys(t, "audio/"); !slices.Equal(keys, []string{recording.Audio}) {
		t.Errorf("audio = %v, want only the audio that failed to delete", keys)
	}
	if queued, _ := f.rows.BlobDeletions(context.Background()); !slices.Equal(queued, []string{recording.Audio}) {
		t.Errorf("queue = %v, want only the audio that failed to delete", queued)
	}
}
