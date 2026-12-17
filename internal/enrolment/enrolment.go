// Package enrolment issues the single-use join codes a phone redeems, as the text its QR code holds.
package enrolment

import (
	"context"
	"encoding/json"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

const lifetime = time.Hour

// New issues a code that enrols a new device with this label, records audit's entry with it, and returns the join text.
func New(ctx context.Context, rows *store.Store, label, publicURL string, now time.Time, audit store.Audit) (string, error) {
	code := credential.NewEnrolmentCode()
	if err := rows.CreateEnrolment(ctx, label, credential.Hash(code), now.Add(lifetime), audit); err != nil {
		return "", err
	}
	return joinText(publicURL, code)
}

// ForDevice issues a code that gives an enrolled device a new token, keeping what it owns, records audit's entry with it, and returns the join text.
// It fails with store.ErrDeviceUnknown when there is no such device.
func ForDevice(ctx context.Context, rows *store.Store, device store.DeviceID, publicURL string, now time.Time, audit store.Audit) (string, error) {
	code := credential.NewEnrolmentCode()
	if err := rows.CreateReenrolment(ctx, device, credential.Hash(code), now.Add(lifetime), audit); err != nil {
		return "", err
	}
	return joinText(publicURL, code)
}

func joinText(publicURL, code string) (string, error) {
	text, err := json.Marshal(struct {
		RLP  int    `json:"rlp"`
		URL  string `json:"url"`
		Code string `json:"code"`
	}{1, publicURL, code})
	return string(text), err
}

// IsLabel accepts 1 to 64 printable characters.
func IsLabel(label string) bool {
	length := utf8.RuneCountInString(label)
	if length < 1 || length > 64 {
		return false
	}
	for _, character := range label {
		if !unicode.IsPrint(character) {
			return false
		}
	}
	return true
}
