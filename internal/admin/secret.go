package admin

import (
	"crypto/rand"
	"encoding/base64"
	"regexp"
)

var (
	inviteTokenPattern  = regexp.MustCompile(`^rlpi_[A-Za-z0-9_-]{43}$`)
	sessionTokenPattern = regexp.MustCompile(`^rlps_[A-Za-z0-9_-]{43}$`)
)

// newInviteToken is rlpi_ and 256 random bits as 43 characters of base64url.
func newInviteToken() string {
	return "rlpi_" + base64.RawURLEncoding.EncodeToString(randomBytes(32))
}

// newSessionToken is rlps_ and 256 random bits as 43 characters of base64url.
func newSessionToken() string {
	return "rlps_" + base64.RawURLEncoding.EncodeToString(randomBytes(32))
}

// newUserHandle is the random WebAuthn user id of a new admin, which says nothing about them.
func newUserHandle() []byte {
	return randomBytes(32)
}

func randomBytes(count int) []byte {
	bytes := make([]byte, count)
	rand.Read(bytes)
	return bytes
}
