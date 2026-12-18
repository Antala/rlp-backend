package record

import (
	"regexp"
	"slices"
	"time"
)

var (
	languagePattern = regexp.MustCompile(`^[a-z]{3}$`)
	scriptPattern   = regexp.MustCompile(`^[A-Z][a-z]{3}$`)
	promptPattern   = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	textStatuses    = []string{"none", "prompt", "transcribed"}
	modes           = []string{"phrase", "read", "translate", "free"}
)

// Recording is a line of manifest.jsonl.
type Recording struct {
	ID              string  `json:"id"`
	Audio           string  `json:"audio"`
	Language        string  `json:"language"`
	Script          string  `json:"script"`
	Text            string  `json:"text"`
	TextStatus      string  `json:"text_status"`
	English         *string `json:"english"`
	Mode            string  `json:"mode"`
	PromptID        *string `json:"prompt_id"`
	Speaker         string  `json:"speaker"`
	DurationSeconds float64 `json:"duration_s"`
	SampleRate      int     `json:"sample_rate"`
	RecordedOn      string  `json:"recorded_on"`
	AppVersion      string  `json:"app_version"`
}

func (recording Recording) Equal(other Recording) bool {
	return recording.ID == other.ID &&
		recording.Audio == other.Audio &&
		recording.Language == other.Language &&
		recording.Script == other.Script &&
		recording.Text == other.Text &&
		recording.TextStatus == other.TextStatus &&
		equalOptional(recording.English, other.English) &&
		recording.Mode == other.Mode &&
		equalOptional(recording.PromptID, other.PromptID) &&
		recording.Speaker == other.Speaker &&
		recording.DurationSeconds == other.DurationSeconds &&
		recording.SampleRate == other.SampleRate &&
		recording.RecordedOn == other.RecordedOn &&
		recording.AppVersion == other.AppVersion
}

// ParseRecording parses the body of PUT /v1/recordings/{id}, where pathID is the path's id.
func ParseRecording(body []byte, pathID string, today time.Time) (Recording, error) {
	fields, err := parseObject(body, []string{
		"id", "audio", "language", "script", "text", "text_status", "english", "mode",
		"prompt_id", "speaker", "duration_s", "sample_rate", "recorded_on", "app_version",
	})
	if err != nil {
		return Recording{}, err
	}
	recording, err := decodeRecording(fields)
	if err != nil {
		return Recording{}, err
	}
	if err := checkRecordingFormat(recording, pathID, today); err != nil {
		return Recording{}, err
	}
	return recording, nil
}

func decodeRecording(fields object) (Recording, error) {
	var recording Recording
	texts := []struct {
		key   string
		value *string
	}{
		{"id", &recording.ID},
		{"audio", &recording.Audio},
		{"language", &recording.Language},
		{"script", &recording.Script},
		{"text", &recording.Text},
		{"text_status", &recording.TextStatus},
		{"mode", &recording.Mode},
		{"speaker", &recording.Speaker},
		{"recorded_on", &recording.RecordedOn},
		{"app_version", &recording.AppVersion},
	}
	for _, field := range texts {
		value, err := fields.text(field.key)
		if err != nil {
			return Recording{}, err
		}
		*field.value = value
	}

	var err error
	if recording.English, err = fields.optionalText("english"); err != nil {
		return Recording{}, err
	}
	if recording.PromptID, err = fields.optionalText("prompt_id"); err != nil {
		return Recording{}, err
	}
	if recording.DurationSeconds, err = fields.number("duration_s"); err != nil {
		return Recording{}, err
	}
	sampleRate, err := fields.number("sample_rate")
	if err != nil {
		return Recording{}, err
	}
	if sampleRate != 16000 {
		return Recording{}, invalid("sample_rate", "The sample rate must be 16000.")
	}
	recording.SampleRate = 16000
	return recording, nil
}

func checkRecordingFormat(recording Recording, pathID string, today time.Time) error {
	if err := checkRecordingID("id", recording.ID, pathID); err != nil {
		return err
	}
	if recording.Audio != "audio/"+recording.ID+".wav" {
		return invalid("audio", "The audio path must be audio/<id>.wav.")
	}
	if !languagePattern.MatchString(recording.Language) {
		return invalid("language", "A language must be a three-letter code or und.")
	}
	if !scriptPattern.MatchString(recording.Script) {
		return invalid("script", "A script must be a four-letter ISO 15924 code.")
	}
	if err := checkLength("text", recording.Text, 2000); err != nil {
		return err
	}
	if !slices.Contains(textStatuses, recording.TextStatus) {
		return invalid("text_status", "The text status must be none, prompt or transcribed; a check is a validation.")
	}
	if recording.English != nil {
		if err := checkLength("english", *recording.English, 500); err != nil {
			return err
		}
	}
	if !slices.Contains(modes, recording.Mode) {
		return invalid("mode", "The mode must be phrase, read, translate or free.")
	}
	if recording.PromptID != nil && !promptPattern.MatchString(*recording.PromptID) {
		return invalid("prompt_id", "A prompt id must be 1 to 64 lowercase letters, digits or hyphens.")
	}
	if !speakerPattern.MatchString(recording.Speaker) {
		return invalid("speaker", "A speaker id must be spk- and six lowercase hex digits.")
	}
	if recording.DurationSeconds <= 0 || recording.DurationSeconds > 30.5 {
		return invalid("duration_s", "The duration must be above 0 and at most 30.5 seconds.")
	}
	if err := checkDay("recorded_on", recording.RecordedOn, today); err != nil {
		return err
	}
	return checkLength("app_version", recording.AppVersion, 32)
}

// CheckRecordingSpeaker checks a recording against its speaker's stored row.
func CheckRecordingSpeaker(recording Recording, speaker Speaker) error {
	if !speaker.MayBeHeld() {
		return &Error{Code: CodeConsentRefused, Field: "speaker", Message: "The speaker has agreed to neither training nor share."}
	}
	if recording.RecordedOn < speaker.ConsentedOn {
		return invalid("recorded_on", "A recording cannot be made before its speaker consented.")
	}
	return nil
}

// CheckRecordingChange refuses a change to what a stored recording row may not change.
func CheckRecordingChange(stored, incoming Recording) error {
	if incoming.Speaker != stored.Speaker {
		return &Error{Code: CodeImmutable, Field: "speaker", Message: "A recording's speaker cannot change."}
	}
	if incoming.RecordedOn != stored.RecordedOn {
		return &Error{Code: CodeImmutable, Field: "recorded_on", Message: "A recording's day cannot change."}
	}
	// A check travels as a validation row, so a checker's withdrawal takes their correction with it.
	if incoming.Text != stored.Text {
		return &Error{Code: CodeImmutable, Field: "text", Message: "A recording's text cannot change; a correction is a validation."}
	}
	if incoming.TextStatus != stored.TextStatus {
		return &Error{Code: CodeImmutable, Field: "text_status", Message: "A recording's text status cannot change; a check is a validation."}
	}
	return nil
}
