package reconcile

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestReplayWithdrawalsWithdrawsEachMarkedSpeakerTheRowsStillHold(t *testing.T) {
	f := newFixture(t)
	speaker, recording := f.speakerWithAudio(t)
	kept, _ := f.speakerWithAudio(t)
	f.put(t, "withdrawals/"+speaker.Speaker)

	replayed, err := ReplayWithdrawals(context.Background(), f.rows, f.blobs, today)
	if err != nil {
		t.Fatal(err)
	}

	if replayed != 1 {
		t.Errorf("replayed = %d, want 1", replayed)
	}
	withdrawn, err := f.rows.WithdrawnSpeakers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(withdrawn, []string{speaker.Speaker}) {
		t.Errorf("withdrawn = %v, want only the marked speaker", withdrawn)
	}
	listed, err := f.rows.ListedBlobs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listed[recording.Audio] || !listed[*kept.ConsentAudio] {
		t.Errorf("listed = %v, want the marked speaker's audio gone and the other's kept", listed)
	}
}

func TestReplayWithdrawalsWithdrawsASpeakerTheRowsNeverHeld(t *testing.T) {
	f := newFixture(t)
	f.put(t, "withdrawals/spk-00aa11")

	if _, err := ReplayWithdrawals(context.Background(), f.rows, f.blobs, today); err != nil {
		t.Fatal(err)
	}

	withdrawn, err := f.rows.WithdrawnSpeakers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(withdrawn, []string{"spk-00aa11"}) {
		t.Errorf("withdrawn = %v, want spk-00aa11", withdrawn)
	}
}

func TestReplayWithdrawalsSkipsSpeakersAlreadyWithdrawn(t *testing.T) {
	f := newFixture(t)
	speaker, _ := f.speakerWithAudio(t)
	f.withdraw(t, speaker)
	if err := MarkWithdrawals(context.Background(), f.rows, f.blobs); err != nil {
		t.Fatal(err)
	}

	replayed, err := ReplayWithdrawals(context.Background(), f.rows, f.blobs, today)

	if err != nil || replayed != 0 {
		t.Errorf("replayed %d, error %v; want 0 and none", replayed, err)
	}
}

func TestReplayWithdrawalsRefusesAMarkerThatIsNotASpeaker(t *testing.T) {
	f := newFixture(t)
	f.put(t, "withdrawals/someone")

	_, err := ReplayWithdrawals(context.Background(), f.rows, f.blobs, today)

	if !errors.Is(err, ErrBadMarker) {
		t.Errorf("error = %v, want ErrBadMarker", err)
	}
}
