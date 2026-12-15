package record

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"
)

var (
	speakerPattern   = regexp.MustCompile(`^spk-[0-9a-f]{6}$`)
	recordingPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// object is a JSON object holding exactly the keys of one row.
type object map[string]json.RawMessage

func parseObject(body []byte, keys []string) (object, error) {
	var fields object
	err := json.Unmarshal(body, &fields)
	if err != nil || fields == nil {
		return nil, &Error{Code: CodeBadJSON, Message: "The body is not a JSON object."}
	}

	for _, key := range sortedKeys(fields) {
		if !slices.Contains(keys, key) {
			return nil, &Error{Code: CodeUnknownField, Field: key, Message: "The body has a field the API does not define."}
		}
	}
	for _, key := range keys {
		if _, present := fields[key]; !present {
			return nil, invalid(key, "The body is missing a field.")
		}
	}
	return fields, nil
}

func sortedKeys(fields object) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (fields object) isNull(key string) bool {
	return bytes.Equal(bytes.TrimSpace(fields[key]), []byte("null"))
}

func (fields object) text(key string) (string, error) {
	var value string
	if fields.isNull(key) || json.Unmarshal(fields[key], &value) != nil {
		return "", invalid(key, "The field must be a string.")
	}
	return value, nil
}

func (fields object) optionalText(key string) (*string, error) {
	if fields.isNull(key) {
		return nil, nil
	}
	value, err := fields.text(key)
	if err != nil {
		return nil, invalid(key, "The field must be a string or null.")
	}
	return &value, nil
}

func (fields object) texts(key string) ([]string, error) {
	var values []string
	if fields.isNull(key) || json.Unmarshal(fields[key], &values) != nil {
		return nil, invalid(key, "The field must be a list of strings.")
	}
	return values, nil
}

func (fields object) number(key string) (float64, error) {
	var value float64
	if fields.isNull(key) || json.Unmarshal(fields[key], &value) != nil {
		return 0, invalid(key, "The field must be a number.")
	}
	return value, nil
}

func (fields object) boolean(key string) (bool, error) {
	var value bool
	if fields.isNull(key) || json.Unmarshal(fields[key], &value) != nil {
		return false, invalid(key, "The field must be true or false.")
	}
	return value, nil
}

// IsSpeakerID reports whether text is a speaker id as the app issues them.
func IsSpeakerID(text string) bool {
	return speakerPattern.MatchString(text)
}

func checkSpeakerID(field, id, pathID string) error {
	if !speakerPattern.MatchString(id) {
		return invalid(field, "A speaker id must be spk- and six lowercase hex digits.")
	}
	if id != pathID {
		return invalid(field, "The speaker id must match the path.")
	}
	return nil
}

func checkRecordingID(field, id, pathID string) error {
	if !recordingPattern.MatchString(id) {
		return invalid(field, "A recording id must be a lowercase UUID version 4.")
	}
	if id != pathID {
		return invalid(field, "The recording id must match the path.")
	}
	return nil
}

// checkDay accepts a YYYY-MM-DD day no later than the day after today.
func checkDay(field, day string, today time.Time) error {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil || parsed.Format(time.DateOnly) != day {
		return invalid(field, "The field must be a day as YYYY-MM-DD.")
	}
	if day > today.AddDate(0, 0, 1).Format(time.DateOnly) {
		return invalid(field, "The day is in the future.")
	}
	return nil
}

func checkLength(field, value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return invalid(field, "The field is too long.")
	}
	return nil
}

func equalOptional(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
