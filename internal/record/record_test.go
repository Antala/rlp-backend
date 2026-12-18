package record

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

const (
	speakerID   = "spk-0a1b2c"
	recordingID = "3f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e"
)

func encode(t *testing.T, row map[string]any) []byte {
	t.Helper()
	body, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func expectError(t *testing.T, err error, code, field string) {
	t.Helper()
	var recordError *Error
	if !errors.As(err, &recordError) {
		t.Fatalf("error = %v, want %s on %q", err, code, field)
	}
	if recordError.Code != code || recordError.Field != field {
		t.Fatalf("error = %s on %q, want %s on %q", recordError.Code, recordError.Field, code, field)
	}
	if recordError.Message == "" {
		t.Error("error has no message")
	}
}

func expectNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("error = %v, want none", err)
	}
}

func speakerRow() map[string]any {
	return map[string]any{
		"speaker":         speakerID,
		"variety":         "kyu",
		"scopes":          []any{"phrasebook", "training"},
		"consent_audio":   "consent/" + speakerID + ".wav",
		"consented_on":    "2026-12-01",
		"consent_version": "demo-1",
		"withdrawn":       false,
	}
}

func withdrawnSpeakerRow() map[string]any {
	row := speakerRow()
	row["scopes"] = []any{}
	row["consent_audio"] = nil
	row["withdrawn"] = true
	return row
}

func recordingRow() map[string]any {
	return map[string]any{
		"id":          recordingID,
		"audio":       "audio/" + recordingID + ".wav",
		"language":    "kyu",
		"script":      "Kali",
		"text":        "A made-up sentence",
		"text_status": "transcribed",
		"english":     "A made-up sentence",
		"mode":        "phrase",
		"prompt_id":   "need-doctor",
		"speaker":     speakerID,
		"duration_s":  2.5,
		"sample_rate": 16000,
		"recorded_on": "2026-12-10",
		"app_version": "1.0.0",
	}
}

func validationRow() map[string]any {
	return map[string]any{
		"recording":      recordingID,
		"validator":      "spk-ffeedd",
		"verdict":        "ok",
		"corrected_text": nil,
	}
}

func parseSpeakerRow(t *testing.T, row map[string]any) (Speaker, error) {
	t.Helper()
	return ParseSpeaker(encode(t, row), speakerID, today)
}

func parseRecordingRow(t *testing.T, row map[string]any) (Recording, error) {
	t.Helper()
	return ParseRecording(encode(t, row), recordingID, today)
}

func parseValidationRow(t *testing.T, row map[string]any) (Validation, error) {
	t.Helper()
	return ParseValidation(encode(t, row), recordingID, "spk-ffeedd")
}

func pointer(text string) *string {
	return &text
}

func TestParseSpeakerAcceptsAnExportRow(t *testing.T) {
	speaker, err := parseSpeakerRow(t, speakerRow())

	expectNoError(t, err)
	want := Speaker{
		Speaker:        speakerID,
		Variety:        "kyu",
		Scopes:         []string{"phrasebook", "training"},
		ConsentAudio:   pointer("consent/" + speakerID + ".wav"),
		ConsentedOn:    "2026-12-01",
		ConsentVersion: pointer("demo-1"),
	}
	if !speaker.Equal(want) {
		t.Errorf("speaker = %+v, want %+v", speaker, want)
	}
}

func TestParseSpeakerEncodesBackToTheExportRow(t *testing.T) {
	body := `{"speaker":"spk-0a1b2c","variety":"kyu","scopes":["phrasebook","training"],"consent_audio":null,"consented_on":"2026-12-01","consent_version":"demo-1","withdrawn":false}`

	speaker, err := ParseSpeaker([]byte(body), speakerID, today)

	expectNoError(t, err)
	encoded, err := json.Marshal(speaker)
	expectNoError(t, err)
	if string(encoded) != body {
		t.Errorf("encoded = %s, want %s", encoded, body)
	}
}

func TestParseRefusesMalformedJSON(t *testing.T) {
	for _, body := range []string{`{"speaker":`, `[]`, `"text"`, `null`, `{} {}`} {
		t.Run(body, func(t *testing.T) {
			_, err := ParseSpeaker([]byte(body), speakerID, today)

			expectError(t, err, CodeBadJSON, "")
		})
	}
}

func TestParseRefusesAnUnknownField(t *testing.T) {
	row := speakerRow()
	row["name"] = "A made-up name"

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeUnknownField, "name")
}

func TestParseRefusesAFieldNamedInAnotherCase(t *testing.T) {
	row := speakerRow()
	row["Variety"] = row["variety"]
	delete(row, "variety")

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeUnknownField, "Variety")
}

func TestParseRefusesAMissingField(t *testing.T) {
	row := speakerRow()
	delete(row, "consent_audio")

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeInvalid, "consent_audio")
}

func TestParseRefusesAFieldOfTheWrongType(t *testing.T) {
	cases := []struct {
		field string
		value any
	}{
		{"speaker", nil},
		{"speaker", 7},
		{"scopes", "training"},
		{"scopes", []any{7}},
		{"scopes", nil},
		{"consent_audio", true},
		{"consent_version", 7},
		{"withdrawn", "false"},
		{"withdrawn", nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.field, func(t *testing.T) {
			row := speakerRow()
			row[testCase.field] = testCase.value

			_, err := parseSpeakerRow(t, row)

			expectError(t, err, CodeInvalid, testCase.field)
		})
	}
}

func TestParseSpeakerIDMatchesThePattern(t *testing.T) {
	for _, id := range []string{"spk-0A1B2C", "spk-0a1b2", "spk-0a1b2c3", "SPK-0a1b2c", "spk-0a1b2g", ""} {
		t.Run(id, func(t *testing.T) {
			row := speakerRow()
			row["speaker"] = id

			_, err := ParseSpeaker(encode(t, row), id, today)

			expectError(t, err, CodeInvalid, "speaker")
		})
	}
}

func TestParseSpeakerIDMatchesThePath(t *testing.T) {
	_, err := ParseSpeaker(encode(t, speakerRow()), "spk-ffffff", today)

	expectError(t, err, CodeInvalid, "speaker")
}

func TestParseSpeakerVariety(t *testing.T) {
	for _, variety := range []string{"kyu", "eky", "other", "unknown"} {
		t.Run(variety, func(t *testing.T) {
			row := speakerRow()
			row["variety"] = variety

			_, err := parseSpeakerRow(t, row)

			expectNoError(t, err)
		})
	}
	for _, variety := range []string{"KYU", "ky", "kyuu", "und1", "", "Other"} {
		t.Run(variety, func(t *testing.T) {
			row := speakerRow()
			row["variety"] = variety

			_, err := parseSpeakerRow(t, row)

			expectError(t, err, CodeInvalid, "variety")
		})
	}
}

func TestParseSpeakerScopesComeFromTheKnownSet(t *testing.T) {
	row := speakerRow()
	row["scopes"] = []any{"training", "marketing"}

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeInvalid, "scopes")
}

func TestParseSpeakerScopesHaveNoDuplicates(t *testing.T) {
	row := speakerRow()
	row["scopes"] = []any{"training", "training"}

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeInvalid, "scopes")
}

func TestParseSpeakerScopesAreKeptInExportOrder(t *testing.T) {
	row := speakerRow()
	row["scopes"] = []any{"share", "training", "phrasebook"}

	speaker, err := parseSpeakerRow(t, row)

	expectNoError(t, err)
	if strings.Join(speaker.Scopes, ",") != "phrasebook,training,share" {
		t.Errorf("scopes = %v, want phrasebook, training, share", speaker.Scopes)
	}
}

func TestParseSpeakerNeedsAScopeUnlessWithdrawn(t *testing.T) {
	row := speakerRow()
	row["scopes"] = []any{}

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeConsentRefused, "scopes")
}

func TestParseSpeakerNeedsTrainingOrShareUnlessWithdrawn(t *testing.T) {
	row := speakerRow()
	row["scopes"] = []any{"phrasebook"}

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeConsentRefused, "scopes")
}

func TestParseSpeakerAcceptsTrainingOrShareAlone(t *testing.T) {
	for _, scope := range []string{"training", "share"} {
		row := speakerRow()
		row["scopes"] = []any{scope}

		if _, err := parseSpeakerRow(t, row); err != nil {
			t.Errorf("scopes [%s]: %v", scope, err)
		}
	}
}

func TestParseSpeakerConsentAudioIsNullOrNamesTheSpeaker(t *testing.T) {
	row := speakerRow()
	row["consent_audio"] = nil
	_, err := parseSpeakerRow(t, row)
	expectNoError(t, err)

	for _, path := range []string{"consent/spk-ffffff.wav", "audio/" + speakerID + ".wav", "consent/" + speakerID + ".mp3", ""} {
		t.Run(path, func(t *testing.T) {
			row := speakerRow()
			row["consent_audio"] = path

			_, err := parseSpeakerRow(t, row)

			expectError(t, err, CodeInvalid, "consent_audio")
		})
	}
}

func TestParseSpeakerConsentedOnIsADay(t *testing.T) {
	for _, day := range []string{"2026-13-01", "2026-02-30", "2026-1-01", "01/12/2026", "2026-12-01T00:00:00Z", ""} {
		t.Run(day, func(t *testing.T) {
			row := speakerRow()
			row["consented_on"] = day

			_, err := parseSpeakerRow(t, row)

			expectError(t, err, CodeInvalid, "consented_on")
		})
	}
}

func TestParseSpeakerConsentedOnIsNoLaterThanTomorrow(t *testing.T) {
	row := speakerRow()
	row["consented_on"] = "2026-12-16"
	_, err := parseSpeakerRow(t, row)
	expectNoError(t, err)

	row["consented_on"] = "2026-12-17"
	_, err = parseSpeakerRow(t, row)
	expectError(t, err, CodeInvalid, "consented_on")
}

func TestParseSpeakerConsentVersionIsNullOrAtMost64Characters(t *testing.T) {
	row := speakerRow()
	row["consent_version"] = nil
	speaker, err := parseSpeakerRow(t, row)
	expectNoError(t, err)
	if speaker.ConsentVersion != nil {
		t.Errorf("consent version = %q, want null", *speaker.ConsentVersion)
	}

	row["consent_version"] = strings.Repeat("ꤊ", 64)
	_, err = parseSpeakerRow(t, row)
	expectNoError(t, err)

	for _, version := range []string{strings.Repeat("a", 65), ""} {
		row["consent_version"] = version
		_, err = parseSpeakerRow(t, row)
		expectError(t, err, CodeInvalid, "consent_version")
	}
}

func TestParseSpeakerNeedsAConsentVersionField(t *testing.T) {
	row := speakerRow()
	delete(row, "consent_version")

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeInvalid, "consent_version")
}

func TestParseSpeakerAcceptsAWithdrawal(t *testing.T) {
	speaker, err := parseSpeakerRow(t, withdrawnSpeakerRow())

	expectNoError(t, err)
	if !speaker.Withdrawn || len(speaker.Scopes) != 0 || speaker.ConsentAudio != nil {
		t.Errorf("speaker = %+v, want a withdrawal", speaker)
	}
}

func TestParseSpeakerWithdrawalHasNoScopes(t *testing.T) {
	row := withdrawnSpeakerRow()
	row["scopes"] = []any{"training"}

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeInvalid, "scopes")
}

func TestParseSpeakerWithdrawalHasNoConsentAudio(t *testing.T) {
	row := withdrawnSpeakerRow()
	row["consent_audio"] = "consent/" + speakerID + ".wav"

	_, err := parseSpeakerRow(t, row)

	expectError(t, err, CodeInvalid, "consent_audio")
}

func TestSpeakerChangeKeepsVariety(t *testing.T) {
	stored, _ := parseSpeakerRow(t, speakerRow())
	row := speakerRow()
	row["variety"] = "eky"
	incoming, _ := parseSpeakerRow(t, row)

	expectError(t, CheckSpeakerChange(stored, incoming), CodeImmutable, "variety")
}

func TestSpeakerChangeKeepsConsentedOn(t *testing.T) {
	stored, _ := parseSpeakerRow(t, speakerRow())
	row := speakerRow()
	row["consented_on"] = "2026-12-02"
	incoming, _ := parseSpeakerRow(t, row)

	expectError(t, CheckSpeakerChange(stored, incoming), CodeImmutable, "consented_on")
}

func TestSpeakerChangeKeepsConsentVersion(t *testing.T) {
	stored, _ := parseSpeakerRow(t, speakerRow())
	for _, version := range []any{"demo-2", nil} {
		row := speakerRow()
		row["consent_version"] = version
		incoming, _ := parseSpeakerRow(t, row)

		expectError(t, CheckSpeakerChange(stored, incoming), CodeImmutable, "consent_version")
	}
}

func TestSpeakerChangeMayChangeScopesAndConsentAudio(t *testing.T) {
	stored, _ := parseSpeakerRow(t, speakerRow())
	row := speakerRow()
	row["scopes"] = []any{"share"}
	row["consent_audio"] = nil
	incoming, _ := parseSpeakerRow(t, row)

	expectNoError(t, CheckSpeakerChange(stored, incoming))
}

func TestParseRecordingAcceptsAnExportRow(t *testing.T) {
	recording, err := parseRecordingRow(t, recordingRow())

	expectNoError(t, err)
	want := Recording{
		ID:              recordingID,
		Audio:           "audio/" + recordingID + ".wav",
		Language:        "kyu",
		Script:          "Kali",
		Text:            "A made-up sentence",
		TextStatus:      "transcribed",
		English:         pointer("A made-up sentence"),
		Mode:            "phrase",
		PromptID:        pointer("need-doctor"),
		Speaker:         speakerID,
		DurationSeconds: 2.5,
		SampleRate:      16000,
		RecordedOn:      "2026-12-10",
		AppVersion:      "1.0.0",
	}
	if !recording.Equal(want) {
		t.Errorf("recording = %+v, want %+v", recording, want)
	}
}

func TestParseRecordingEncodesBackToTheExportRow(t *testing.T) {
	body := `{"id":"3f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e","audio":"audio/3f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e.wav","language":"und","script":"Latn","text":"","text_status":"none","english":null,"mode":"free","prompt_id":null,"speaker":"spk-0a1b2c","duration_s":2.5,"sample_rate":16000,"recorded_on":"2026-12-10","app_version":"1.0.0"}`

	recording, err := ParseRecording([]byte(body), recordingID, today)

	expectNoError(t, err)
	encoded, err := json.Marshal(recording)
	expectNoError(t, err)
	if string(encoded) != body {
		t.Errorf("encoded = %s, want %s", encoded, body)
	}
}

func TestParseRecordingRefusesAnUnknownField(t *testing.T) {
	row := recordingRow()
	row["device"] = "A made-up device"

	_, err := parseRecordingRow(t, row)

	expectError(t, err, CodeUnknownField, "device")
}

func TestParseRecordingRefusesAMissingField(t *testing.T) {
	row := recordingRow()
	delete(row, "english")

	_, err := parseRecordingRow(t, row)

	expectError(t, err, CodeInvalid, "english")
}

func TestParseRecordingIDIsALowercaseUUIDVersion4(t *testing.T) {
	ids := []string{
		"3F2B8C1E-9D4A-4B6F-8E2A-1C5D7F9A0B3E",
		"3f2b8c1e-9d4a-1b6f-8e2a-1c5d7f9a0b3e",
		"3f2b8c1e-9d4a-4b6f-7e2a-1c5d7f9a0b3e",
		"3f2b8c1e9d4a4b6f8e2a1c5d7f9a0b3e",
		"../../etc/passwd",
		"",
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			row := recordingRow()
			row["id"] = id
			row["audio"] = "audio/" + id + ".wav"

			_, err := ParseRecording(encode(t, row), id, today)

			expectError(t, err, CodeInvalid, "id")
		})
	}
}

func TestParseRecordingIDMatchesThePath(t *testing.T) {
	_, err := ParseRecording(encode(t, recordingRow()), "0f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e", today)

	expectError(t, err, CodeInvalid, "id")
}

func TestParseRecordingAudioNamesTheRecording(t *testing.T) {
	for _, path := range []string{"audio/0f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e.wav", recordingID + ".wav", "consent/" + recordingID + ".wav"} {
		t.Run(path, func(t *testing.T) {
			row := recordingRow()
			row["audio"] = path

			_, err := parseRecordingRow(t, row)

			expectError(t, err, CodeInvalid, "audio")
		})
	}
}

func TestParseRecordingLanguage(t *testing.T) {
	for _, language := range []string{"kyu", "und"} {
		row := recordingRow()
		row["language"] = language
		_, err := parseRecordingRow(t, row)
		expectNoError(t, err)
	}
	for _, language := range []string{"Kyu", "kyuu", "ky", "other", ""} {
		t.Run(language, func(t *testing.T) {
			row := recordingRow()
			row["language"] = language

			_, err := parseRecordingRow(t, row)

			expectError(t, err, CodeInvalid, "language")
		})
	}
}

func TestParseRecordingScript(t *testing.T) {
	for _, script := range []string{"kali", "KALI", "Kal", "Kalii", ""} {
		t.Run(script, func(t *testing.T) {
			row := recordingRow()
			row["script"] = script

			_, err := parseRecordingRow(t, row)

			expectError(t, err, CodeInvalid, "script")
		})
	}
}

func TestParseRecordingTextIsAtMost2000Characters(t *testing.T) {
	row := recordingRow()
	row["text"] = strings.Repeat("ꤊ", 2000)
	_, err := parseRecordingRow(t, row)
	expectNoError(t, err)

	row["text"] = strings.Repeat("ꤊ", 2001)
	_, err = parseRecordingRow(t, row)
	expectError(t, err, CodeInvalid, "text")
}

func TestParseRecordingEnglishIsNullOrAtMost500Characters(t *testing.T) {
	row := recordingRow()
	row["english"] = nil
	_, err := parseRecordingRow(t, row)
	expectNoError(t, err)

	row["english"] = strings.Repeat("a", 500)
	_, err = parseRecordingRow(t, row)
	expectNoError(t, err)

	row["english"] = strings.Repeat("a", 501)
	_, err = parseRecordingRow(t, row)
	expectError(t, err, CodeInvalid, "english")
}

func TestParseRecordingTextStatus(t *testing.T) {
	for _, status := range []string{"none", "prompt", "transcribed"} {
		row := recordingRow()
		row["text_status"] = status
		_, err := parseRecordingRow(t, row)
		expectNoError(t, err)
	}
	for _, status := range []string{"checked", "validated"} {
		row := recordingRow()
		row["text_status"] = status
		_, err := parseRecordingRow(t, row)
		expectError(t, err, CodeInvalid, "text_status")
	}
}

func TestParseRecordingMode(t *testing.T) {
	for _, mode := range []string{"phrase", "read", "translate", "free"} {
		row := recordingRow()
		row["mode"] = mode
		_, err := parseRecordingRow(t, row)
		expectNoError(t, err)
	}
	row := recordingRow()
	row["mode"] = "sing"
	_, err := parseRecordingRow(t, row)
	expectError(t, err, CodeInvalid, "mode")
}

func TestParseRecordingPromptID(t *testing.T) {
	for _, promptID := range []any{nil, "need-doctor", "a", strings.Repeat("a", 64)} {
		row := recordingRow()
		row["prompt_id"] = promptID
		_, err := parseRecordingRow(t, row)
		expectNoError(t, err)
	}
	for _, promptID := range []string{"", strings.Repeat("a", 65), "Need-doctor", "need_doctor", "need/doctor"} {
		t.Run(promptID, func(t *testing.T) {
			row := recordingRow()
			row["prompt_id"] = promptID

			_, err := parseRecordingRow(t, row)

			expectError(t, err, CodeInvalid, "prompt_id")
		})
	}
}

func TestParseRecordingSpeakerMatchesThePattern(t *testing.T) {
	row := recordingRow()
	row["speaker"] = "spk-XYZ"

	_, err := parseRecordingRow(t, row)

	expectError(t, err, CodeInvalid, "speaker")
}

func TestParseRecordingDurationIsAbove0AndAtMost30Point5(t *testing.T) {
	for _, duration := range []float64{0.01, 30, 30.5} {
		row := recordingRow()
		row["duration_s"] = duration
		_, err := parseRecordingRow(t, row)
		expectNoError(t, err)
	}
	for _, duration := range []float64{0, -1, 30.51, 600} {
		row := recordingRow()
		row["duration_s"] = duration
		_, err := parseRecordingRow(t, row)
		expectError(t, err, CodeInvalid, "duration_s")
	}
}

func TestParseRecordingSampleRateIs16000(t *testing.T) {
	for _, rate := range []float64{44100, 8000, 16000.5} {
		row := recordingRow()
		row["sample_rate"] = rate
		_, err := parseRecordingRow(t, row)
		expectError(t, err, CodeInvalid, "sample_rate")
	}
}

func TestParseRecordingRecordedOnIsADayNoLaterThanTomorrow(t *testing.T) {
	row := recordingRow()
	row["recorded_on"] = "2026-12-16"
	_, err := parseRecordingRow(t, row)
	expectNoError(t, err)

	for _, day := range []string{"2026-12-17", "2026-12-1", "yesterday"} {
		row["recorded_on"] = day
		_, err = parseRecordingRow(t, row)
		expectError(t, err, CodeInvalid, "recorded_on")
	}
}

func TestParseRecordingAppVersionIsAtMost32Characters(t *testing.T) {
	row := recordingRow()
	row["app_version"] = strings.Repeat("1", 32)
	_, err := parseRecordingRow(t, row)
	expectNoError(t, err)

	row["app_version"] = strings.Repeat("1", 33)
	_, err = parseRecordingRow(t, row)
	expectError(t, err, CodeInvalid, "app_version")
}

func TestRecordingSpeakerRecordedOnIsNoEarlierThanConsent(t *testing.T) {
	speaker, _ := parseSpeakerRow(t, speakerRow())
	row := recordingRow()

	row["recorded_on"] = "2026-12-01"
	recording, _ := parseRecordingRow(t, row)
	expectNoError(t, CheckRecordingSpeaker(recording, speaker))

	row["recorded_on"] = "2026-11-30"
	recording, _ = parseRecordingRow(t, row)
	expectError(t, CheckRecordingSpeaker(recording, speaker), CodeInvalid, "recorded_on")
}

func TestRecordingSpeakerNeedsAScope(t *testing.T) {
	speaker, _ := parseSpeakerRow(t, speakerRow())
	speaker.Scopes = nil
	recording, _ := parseRecordingRow(t, recordingRow())

	expectError(t, CheckRecordingSpeaker(recording, speaker), CodeConsentRefused, "speaker")
}

func TestRecordingSpeakerNeedsTrainingOrShare(t *testing.T) {
	speaker, _ := parseSpeakerRow(t, speakerRow())
	speaker.Scopes = []string{"phrasebook"}
	recording, _ := parseRecordingRow(t, recordingRow())

	expectError(t, CheckRecordingSpeaker(recording, speaker), CodeConsentRefused, "speaker")
}

func TestRecordingChangeKeepsSpeaker(t *testing.T) {
	stored, _ := parseRecordingRow(t, recordingRow())
	row := recordingRow()
	row["speaker"] = "spk-ffffff"
	incoming, _ := parseRecordingRow(t, row)

	expectError(t, CheckRecordingChange(stored, incoming), CodeImmutable, "speaker")
}

func TestRecordingChangeKeepsRecordedOn(t *testing.T) {
	stored, _ := parseRecordingRow(t, recordingRow())
	row := recordingRow()
	row["recorded_on"] = "2026-12-11"
	incoming, _ := parseRecordingRow(t, row)

	expectError(t, CheckRecordingChange(stored, incoming), CodeImmutable, "recorded_on")
}

func TestRecordingChangeKeepsTextAndStatus(t *testing.T) {
	stored, _ := parseRecordingRow(t, recordingRow())
	for field, value := range map[string]any{"text": "A corrected made-up sentence", "text_status": "prompt"} {
		row := recordingRow()
		row[field] = value
		incoming, _ := parseRecordingRow(t, row)

		expectError(t, CheckRecordingChange(stored, incoming), CodeImmutable, field)
	}
}

func TestRecordingChangeMayChangeTheRest(t *testing.T) {
	stored, _ := parseRecordingRow(t, recordingRow())
	row := recordingRow()
	row["english"] = "Another made-up sentence"
	row["duration_s"] = 3.0
	incoming, _ := parseRecordingRow(t, row)

	expectNoError(t, CheckRecordingChange(stored, incoming))
}

func TestParseValidationAcceptsAnExportRow(t *testing.T) {
	body := `{"recording":"3f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e","validator":"spk-ffeedd","verdict":"bad","corrected_text":"A made-up correction"}`

	validation, err := ParseValidation([]byte(body), recordingID, "spk-ffeedd")

	expectNoError(t, err)
	encoded, err := json.Marshal(validation)
	expectNoError(t, err)
	if string(encoded) != body {
		t.Errorf("encoded = %s, want %s", encoded, body)
	}
}

func TestParseValidationRefusesAnUnknownField(t *testing.T) {
	row := validationRow()
	row["checked_at"] = "12:00"

	_, err := parseValidationRow(t, row)

	expectError(t, err, CodeUnknownField, "checked_at")
}

func TestParseValidationRecordingIsAUUIDMatchingThePath(t *testing.T) {
	row := validationRow()
	row["recording"] = "not-a-uuid"
	_, err := ParseValidation(encode(t, row), "not-a-uuid", "spk-ffeedd")
	expectError(t, err, CodeInvalid, "recording")

	_, err = ParseValidation(encode(t, validationRow()), "0f2b8c1e-9d4a-4b6f-8e2a-1c5d7f9a0b3e", "spk-ffeedd")
	expectError(t, err, CodeInvalid, "recording")
}

func TestParseValidationValidatorIsASpeakerMatchingThePath(t *testing.T) {
	row := validationRow()
	row["validator"] = "spk-XYZ"
	_, err := ParseValidation(encode(t, row), recordingID, "spk-XYZ")
	expectError(t, err, CodeInvalid, "validator")

	_, err = ParseValidation(encode(t, validationRow()), recordingID, "spk-000000")
	expectError(t, err, CodeInvalid, "validator")
}

func TestParseValidationVerdict(t *testing.T) {
	row := validationRow()
	row["verdict"] = "maybe"

	_, err := parseValidationRow(t, row)

	expectError(t, err, CodeInvalid, "verdict")
}

func TestParseValidationCorrectedTextIsNullOrAtMost2000Characters(t *testing.T) {
	row := validationRow()
	row["corrected_text"] = strings.Repeat("ꤊ", 2000)
	_, err := parseValidationRow(t, row)
	expectNoError(t, err)

	row["corrected_text"] = strings.Repeat("ꤊ", 2001)
	_, err = parseValidationRow(t, row)
	expectError(t, err, CodeInvalid, "corrected_text")
}

func TestValidationConsentRefusesSelfValidation(t *testing.T) {
	row := speakerRow()
	row["speaker"] = "spk-ffeedd"
	row["consent_audio"] = nil
	recordingSpeaker, _ := ParseSpeaker(encode(t, row), "spk-ffeedd", today)
	validation, _ := parseValidationRow(t, validationRow())

	expectError(t, CheckValidationConsent(validation, recordingSpeaker), CodeConsentRefused, "validator")
}

func TestValidationConsentNeedsTheTrainingScope(t *testing.T) {
	row := speakerRow()
	row["scopes"] = []any{"phrasebook", "share"}
	recordingSpeaker, _ := parseSpeakerRow(t, row)
	validation, _ := parseValidationRow(t, validationRow())

	expectError(t, CheckValidationConsent(validation, recordingSpeaker), CodeConsentRefused, "recording")
}

func TestValidationConsentAllowsATrainingSpeaker(t *testing.T) {
	recordingSpeaker, _ := parseSpeakerRow(t, speakerRow())
	validation, _ := parseValidationRow(t, validationRow())

	expectNoError(t, CheckValidationConsent(validation, recordingSpeaker))
}

func TestErrorMessagesNeverEchoTheSubmittedValue(t *testing.T) {
	const secret = "spk-SECRET"
	row := speakerRow()
	row["speaker"] = secret

	_, err := ParseSpeaker(encode(t, row), secret, today)

	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error = %v, want one that does not echo the value", err)
	}
}

func TestIsSpeakerID(t *testing.T) {
	for text, want := range map[string]bool{"spk-0a1b2c": true, "spk-0A1B2C": false, "spk-0a1b2": false, " spk-0a1b2c": false, "0a1b2c": false} {
		if got := IsSpeakerID(text); got != want {
			t.Errorf("IsSpeakerID(%q) = %v, want %v", text, got, want)
		}
	}
}
