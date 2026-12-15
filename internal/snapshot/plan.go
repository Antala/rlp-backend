// Package snapshot writes what the server holds as a zip in the rlp-app export format, for rlp-asr.
package snapshot

import (
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/store"
)

// Plan is what a snapshot holds, by the rules of the app's ExportPlan.
type Plan struct {
	// Speakers is every speaker, withdrawn ones included so their withdrawal is passed on.
	Speakers    []record.Speaker
	Recordings  []record.Recording
	Validations []record.Validation
	// ConsentAudio is the key of each spoken consent to include.
	ConsentAudio []string
}

// PlanFrom keeps recordings whose audio is stored, and validations of those recordings by speakers who have not withdrawn.
// Spoken consent that is not stored is written as null.
func PlanFrom(contents store.Contents) Plan {
	plan := Plan{Speakers: []record.Speaker{}, Recordings: []record.Recording{}, Validations: []record.Validation{}, ConsentAudio: []string{}}
	present := map[string]bool{}
	for _, speaker := range contents.Speakers {
		row := speaker.Row
		present[row.Speaker] = true
		if speaker.ConsentAudioStored && row.ConsentAudio != nil {
			plan.ConsentAudio = append(plan.ConsentAudio, *row.ConsentAudio)
		} else {
			row.ConsentAudio = nil
		}
		plan.Speakers = append(plan.Speakers, row)
	}
	plan.Speakers = append(plan.Speakers, contents.Tombstones...)

	exported := map[string]bool{}
	for _, recording := range contents.Recordings {
		if recording.AudioStored && present[recording.Row.Speaker] {
			exported[recording.Row.ID] = true
			plan.Recordings = append(plan.Recordings, recording.Row)
		}
	}
	for _, validation := range contents.Validations {
		if exported[validation.Recording] && present[validation.Validator] {
			plan.Validations = append(plan.Validations, validation)
		}
	}
	return plan
}

// SpeakersHeld lists the speakers whose data the snapshot holds: every one who has not withdrawn.
func (plan Plan) SpeakersHeld() []string {
	held := []string{}
	for _, speaker := range plan.Speakers {
		if !speaker.Withdrawn {
			held = append(held, speaker.Speaker)
		}
	}
	return held
}
