package snapshot

import (
	"slices"
	"testing"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

func TestPlanListsEverySpeakerWithTombstonesAsWithdrawnRows(t *testing.T) {
	speaker := recordtest.Speaker()
	tombstone := recordtest.Withdrawal(recordtest.Speaker())

	plan := PlanFrom(store.Contents{
		Speakers:   []store.SpeakerContent{{Row: speaker, ConsentAudioStored: true}},
		Tombstones: []record.Speaker{tombstone},
	})

	if len(plan.Speakers) != 2 || !plan.Speakers[0].Equal(speaker) || !plan.Speakers[1].Equal(tombstone) {
		t.Errorf("speakers = %+v, want the speaker then the tombstone", plan.Speakers)
	}
	if !slices.Equal(plan.ConsentAudio, []string{*speaker.ConsentAudio}) {
		t.Errorf("consent audio = %v, want the stored one", plan.ConsentAudio)
	}
}

func TestPlanNullsSpokenConsentThatIsNotStored(t *testing.T) {
	speaker := recordtest.Speaker()

	plan := PlanFrom(store.Contents{Speakers: []store.SpeakerContent{{Row: speaker}}})

	if plan.Speakers[0].ConsentAudio != nil {
		t.Errorf("consent_audio = %v, want null", *plan.Speakers[0].ConsentAudio)
	}
	if len(plan.ConsentAudio) != 0 {
		t.Errorf("consent audio = %v, want none", plan.ConsentAudio)
	}
}

func TestPlanKeepsOnlyRecordingsWhoseAudioIsStored(t *testing.T) {
	speaker := recordtest.Speaker()
	stored := recordtest.Recording(speaker.Speaker)
	missing := recordtest.Recording(speaker.Speaker)

	plan := PlanFrom(store.Contents{
		Speakers:   []store.SpeakerContent{{Row: speaker}},
		Recordings: []store.RecordingContent{{Row: missing}, {Row: stored, AudioStored: true}},
	})

	if len(plan.Recordings) != 1 || plan.Recordings[0].ID != stored.ID {
		t.Errorf("recordings = %+v, want only the one with audio", plan.Recordings)
	}
}

func TestPlanKeepsValidationsOfExportedRecordingsByPresentValidatorsInOrder(t *testing.T) {
	speaker := recordtest.Speaker()
	validator := recordtest.Speaker()
	withdrawn := recordtest.Withdrawal(recordtest.Speaker())
	first := recordtest.Recording(speaker.Speaker)
	second := recordtest.Recording(speaker.Speaker)
	missing := recordtest.Recording(speaker.Speaker)
	kept := []record.Validation{recordtest.Validation(second.ID, validator.Speaker), recordtest.Validation(first.ID, validator.Speaker)}

	plan := PlanFrom(store.Contents{
		Speakers:   []store.SpeakerContent{{Row: speaker}, {Row: validator}},
		Tombstones: []record.Speaker{withdrawn},
		Recordings: []store.RecordingContent{{Row: first, AudioStored: true}, {Row: second, AudioStored: true}, {Row: missing}},
		Validations: []record.Validation{
			kept[0],
			recordtest.Validation(missing.ID, validator.Speaker),
			recordtest.Validation(first.ID, withdrawn.Speaker),
			kept[1],
		},
	})

	if !slices.EqualFunc(plan.Validations, kept, record.Validation.Equal) {
		t.Errorf("validations = %+v, want %+v", plan.Validations, kept)
	}
}

func TestPlanNamesTheSpeakersItHoldsDataFrom(t *testing.T) {
	speaker := recordtest.Speaker()
	tombstone := recordtest.Withdrawal(recordtest.Speaker())

	plan := PlanFrom(store.Contents{Speakers: []store.SpeakerContent{{Row: speaker}}, Tombstones: []record.Speaker{tombstone}})

	if !slices.Equal(plan.SpeakersHeld(), []string{speaker.Speaker}) {
		t.Errorf("held = %v, want only the speaker who has not withdrawn", plan.SpeakersHeld())
	}
}
