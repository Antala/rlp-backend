// Package credential makes the secrets a phone joins and authenticates with. The server keeps only their hashes.
package credential

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"regexp"
)

var (
	enrolmentCodePattern = regexp.MustCompile(`^[A-Z2-7]{26}$`)
	deviceTokenPattern   = regexp.MustCompile(`^rlpd_[A-Za-z0-9_-]{43}$`)
)

// NewEnrolmentCode is 128 random bits as 26 characters of uppercase RFC 4648 base32.
func NewEnrolmentCode() string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(randomBytes(16))
}

func IsEnrolmentCode(text string) bool {
	return enrolmentCodePattern.MatchString(text)
}

// NewDeviceToken is rlpd_ and 256 random bits as 43 characters of base64url.
func NewDeviceToken() string {
	return "rlpd_" + base64.RawURLEncoding.EncodeToString(randomBytes(32))
}

func IsDeviceToken(text string) bool {
	return deviceTokenPattern.MatchString(text)
}

// Hash is what the server stores in place of a code or token.
func Hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

func randomBytes(count int) []byte {
	bytes := make([]byte, count)
	rand.Read(bytes)
	return bytes
}
