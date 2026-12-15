package record

import (
	"regexp"
	"slices"
	"time"
)

var varietyPattern = regexp.MustCompile(`^([a-z]{3}|other|unknown)$`)

// Scopes in the order the export writes them.
var scopeOrder = []string{"phrasebook", "training", "share"}

// Speaker is a line of speakers.jsonl.
type Speaker struct {
	Speaker      string   `json:"speaker"`
	Variety      string   `json:"variety"`
	Scopes       []string `json:"scopes"`
	ConsentAudio *string  `json:"consent_audio"`
	ConsentedOn  string   `json:"consented_on"`
	// ConsentVersion is the version of the consent explanation the speaker heard; nil for a speaker registered before versions.
	ConsentVersion *string `json:"consent_version"`
	Withdrawn      bool    `json:"withdrawn"`
}

func (speaker Speaker) Equal(other Speaker) bool {
	return speaker.Speaker == other.Speaker &&
		speaker.Variety == other.Variety &&
		slices.Equal(speaker.Scopes, other.Scopes) &&
		equalOptional(speaker.ConsentAudio, other.ConsentAudio) &&
		speaker.ConsentedOn == other.ConsentedOn &&
		equalOptional(speaker.ConsentVersion, other.ConsentVersion) &&
		speaker.Withdrawn == other.Withdrawn
}

func (speaker Speaker) Allows(scope string) bool {
	return !speaker.Withdrawn && slices.Contains(speaker.Scopes, scope)
}

// MayBeHeld reports whether the speaker agreed to a use the server holds data for: training or share.
func (speaker Speaker) MayBeHeld() bool {
	return speaker.Allows("training") || speaker.Allows("share")
}

// ParseSpeaker parses the body of PUT /v1/speakers/{speaker}, where pathSpeaker is the path's id.
func ParseSpeaker(body []byte, pathSpeaker string, today time.Time) (Speaker, error) {
	fields, err := parseObject(body, []string{"speaker", "variety", "scopes", "consent_audio", "consented_on", "consent_version", "withdrawn"})
	if err != nil {
		return Speaker{}, err
	}
	speaker, err := decodeSpeaker(fields)
	if err != nil {
		return Speaker{}, err
	}

	if err := checkSpeakerID("speaker", speaker.Speaker, pathSpeaker); err != nil {
		return Speaker{}, err
	}
	if !varietyPattern.MatchString(speaker.Variety) {
		return Speaker{}, invalid("variety", "A variety must be a three-letter code, other or unknown.")
	}
	speaker.Scopes, err = orderScopes(speaker.Scopes)
	if err != nil {
		return Speaker{}, err
	}
	if speaker.ConsentAudio != nil && *speaker.ConsentAudio != "consent/"+speaker.Speaker+".wav" {
		return Speaker{}, invalid("consent_audio", "Spoken consent must be null or consent/<speaker>.wav.")
	}
	if err := checkDay("consented_on", speaker.ConsentedOn, today); err != nil {
		return Speaker{}, err
	}
	if version := speaker.ConsentVersion; version != nil {
		if *version == "" {
			return Speaker{}, invalid("consent_version", "A consent version must be null or not empty.")
		}
		if err := checkLength("consent_version", *version, 64); err != nil {
			return Speaker{}, err
		}
	}
	if err := checkConsent(speaker); err != nil {
		return Speaker{}, err
	}
	return speaker, nil
}

func decodeSpeaker(fields object) (Speaker, error) {
	var speaker Speaker
	var err error
	if speaker.Speaker, err = fields.text("speaker"); err != nil {
		return Speaker{}, err
	}
	if speaker.Variety, err = fields.text("variety"); err != nil {
		return Speaker{}, err
	}
	if speaker.Scopes, err = fields.texts("scopes"); err != nil {
		return Speaker{}, err
	}
	if speaker.ConsentAudio, err = fields.optionalText("consent_audio"); err != nil {
		return Speaker{}, err
	}
	if speaker.ConsentedOn, err = fields.text("consented_on"); err != nil {
		return Speaker{}, err
	}
	if speaker.ConsentVersion, err = fields.optionalText("consent_version"); err != nil {
		return Speaker{}, err
	}
	if speaker.Withdrawn, err = fields.boolean("withdrawn"); err != nil {
		return Speaker{}, err
	}
	return speaker, nil
}

// orderScopes refuses unknown or repeated scopes and returns the rest in export order.
func orderScopes(scopes []string) ([]string, error) {
	for index, scope := range scopes {
		if !slices.Contains(scopeOrder, scope) {
			return nil, invalid("scopes", "A scope must be phrasebook, training or share.")
		}
		if slices.Contains(scopes[:index], scope) {
			return nil, invalid("scopes", "A scope is listed twice.")
		}
	}

	ordered := []string{}
	for _, scope := range scopeOrder {
		if slices.Contains(scopes, scope) {
			ordered = append(ordered, scope)
		}
	}
	return ordered, nil
}

func checkConsent(speaker Speaker) error {
	if !speaker.Withdrawn {
		if !speaker.MayBeHeld() {
			return &Error{Code: CodeConsentRefused, Field: "scopes", Message: "A speaker who has not withdrawn must agree to training or share."}
		}
		return nil
	}

	if len(speaker.Scopes) != 0 {
		return invalid("scopes", "A withdrawn speaker has no scopes.")
	}
	if speaker.ConsentAudio != nil {
		return invalid("consent_audio", "A withdrawn speaker has no spoken consent.")
	}
	return nil
}

// CheckSpeakerChange refuses a change to what a stored speaker row may not change.
func CheckSpeakerChange(stored, incoming Speaker) error {
	if incoming.Variety != stored.Variety {
		return &Error{Code: CodeImmutable, Field: "variety", Message: "A speaker's variety cannot change."}
	}
	if incoming.ConsentedOn != stored.ConsentedOn {
		return &Error{Code: CodeImmutable, Field: "consented_on", Message: "A speaker's consent day cannot change."}
	}
	if !equalOptional(incoming.ConsentVersion, stored.ConsentVersion) {
		return &Error{Code: CodeImmutable, Field: "consent_version", Message: "The consent explanation a speaker heard cannot change."}
	}
	return nil
}
