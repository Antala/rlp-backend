package recordtest

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/record"
)

var today = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

func TestRowsPassTheContract(t *testing.T) {
	speaker := Speaker()
	recording := Recording(speaker.Speaker)
	validation := Validation(recording.ID, SpeakerID())

	for range 100 {
		body, _ := json.Marshal(speaker)
		if _, err := record.ParseSpeaker(body, speaker.Speaker, today); err != nil {
			t.Fatalf("speaker: %v", err)
		}
		body, _ = json.Marshal(Withdrawal(speaker))
		if _, err := record.ParseSpeaker(body, speaker.Speaker, today); err != nil {
			t.Fatalf("withdrawal: %v", err)
		}
		body, _ = json.Marshal(recording)
		if _, err := record.ParseRecording(body, recording.ID, today); err != nil {
			t.Fatalf("recording: %v", err)
		}
		body, _ = json.Marshal(validation)
		if _, err := record.ParseValidation(body, validation.Recording, validation.Validator); err != nil {
			t.Fatalf("validation: %v", err)
		}
		speaker, recording = Speaker(), Recording(SpeakerID())
	}
}
