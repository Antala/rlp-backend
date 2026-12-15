package record

// Validation is a line of validations.jsonl.
type Validation struct {
	Recording     string  `json:"recording"`
	Validator     string  `json:"validator"`
	Verdict       string  `json:"verdict"`
	CorrectedText *string `json:"corrected_text"`
}

// ParseValidation parses the body of PUT /v1/validations/{recording}/{validator}, given the path's ids.
func ParseValidation(body []byte, pathRecording, pathValidator string) (Validation, error) {
	fields, err := parseObject(body, []string{"recording", "validator", "verdict", "corrected_text"})
	if err != nil {
		return Validation{}, err
	}
	validation, err := decodeValidation(fields)
	if err != nil {
		return Validation{}, err
	}

	if err := checkRecordingID("recording", validation.Recording, pathRecording); err != nil {
		return Validation{}, err
	}
	if err := checkSpeakerID("validator", validation.Validator, pathValidator); err != nil {
		return Validation{}, err
	}
	if validation.Verdict != "ok" && validation.Verdict != "bad" {
		return Validation{}, invalid("verdict", "The verdict must be ok or bad.")
	}
	if validation.CorrectedText != nil {
		if err := checkLength("corrected_text", *validation.CorrectedText, 2000); err != nil {
			return Validation{}, err
		}
	}
	return validation, nil
}

func decodeValidation(fields object) (Validation, error) {
	var validation Validation
	var err error
	if validation.Recording, err = fields.text("recording"); err != nil {
		return Validation{}, err
	}
	if validation.Validator, err = fields.text("validator"); err != nil {
		return Validation{}, err
	}
	if validation.Verdict, err = fields.text("verdict"); err != nil {
		return Validation{}, err
	}
	if validation.CorrectedText, err = fields.optionalText("corrected_text"); err != nil {
		return Validation{}, err
	}
	return validation, nil
}

// CheckValidationConsent applies the app's mayValidate: another speaker may check a recording only if its speaker allows training.
func CheckValidationConsent(validation Validation, recordingSpeaker Speaker) error {
	if validation.Validator == recordingSpeaker.Speaker {
		return &Error{Code: CodeConsentRefused, Field: "validator", Message: "A speaker cannot check their own recording."}
	}
	if !recordingSpeaker.Allows("training") {
		return &Error{Code: CodeConsentRefused, Field: "recording", Message: "The recording's speaker has not agreed to training."}
	}
	return nil
}

func (validation Validation) Equal(other Validation) bool {
	return validation.Recording == other.Recording &&
		validation.Validator == other.Validator &&
		validation.Verdict == other.Verdict &&
		equalOptional(validation.CorrectedText, other.CorrectedText)
}
