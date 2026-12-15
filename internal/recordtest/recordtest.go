// Package recordtest makes export rows for tests: random ids and made-up text.
package recordtest

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/Antala/rlp-backend/internal/record"
)

func SpeakerID() string {
	return "spk-" + hex.EncodeToString(randomBytes(3))
}

// RecordingID is a lowercase UUID version 4.
func RecordingID() string {
	bytes := randomBytes(16)
	bytes[6] = bytes[6]&0x0f | 0x40
	bytes[8] = bytes[8]&0x3f | 0x80
	text := hex.EncodeToString(bytes)
	return text[0:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:32]
}

func randomBytes(count int) []byte {
	bytes := make([]byte, count)
	rand.Read(bytes)
	return bytes
}

// Speaker has every scope, spoken consent and a consent version.
func Speaker() record.Speaker {
	id := SpeakerID()
	consentAudio := "consent/" + id + ".wav"
	consentVersion := "made-up-1"
	return record.Speaker{
		Speaker:        id,
		Variety:        "kyu",
		Scopes:         []string{"phrasebook", "training", "share"},
		ConsentAudio:   &consentAudio,
		ConsentedOn:    "2026-12-01",
		ConsentVersion: &consentVersion,
	}
}

func Withdrawal(speaker record.Speaker) record.Speaker {
	speaker.Scopes = []string{}
	speaker.ConsentAudio = nil
	speaker.Withdrawn = true
	return speaker
}

func Recording(speaker string) record.Recording {
	id := RecordingID()
	english := "A made-up sentence"
	return record.Recording{
		ID:              id,
		Audio:           "audio/" + id + ".wav",
		Language:        "kyu",
		Script:          "Kali",
		Text:            "A made-up sentence",
		TextStatus:      "transcribed",
		English:         &english,
		Mode:            "translate",
		Speaker:         speaker,
		DurationSeconds: 2.5,
		SampleRate:      16000,
		RecordedOn:      "2026-12-10",
		AppVersion:      "1.0.0",
	}
}

func Validation(recording, validator string) record.Validation {
	return record.Validation{Recording: recording, Validator: validator, Verdict: "ok"}
}
