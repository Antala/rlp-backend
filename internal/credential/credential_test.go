package credential

import (
	"bytes"
	"crypto/sha256"
	"regexp"
	"testing"
)

func TestEnrolmentCodeIs26UppercaseBase32Characters(t *testing.T) {
	code := NewEnrolmentCode()

	if !regexp.MustCompile(`^[A-Z2-7]{26}$`).MatchString(code) {
		t.Errorf("code = %q, want 26 uppercase base32 characters", code)
	}
	if !IsEnrolmentCode(code) {
		t.Error("IsEnrolmentCode refuses a new code")
	}
}

func TestEnrolmentCodesDiffer(t *testing.T) {
	if NewEnrolmentCode() == NewEnrolmentCode() {
		t.Error("two codes are equal")
	}
}

func TestIsEnrolmentCodeRefusesAnyOtherShape(t *testing.T) {
	code := NewEnrolmentCode()
	for _, text := range []string{"", code[:25], code + "A", "abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXY1", " " + code[1:]} {
		if IsEnrolmentCode(text) {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestDeviceTokenIsRlpdAnd43Base64URLCharacters(t *testing.T) {
	token := NewDeviceToken()

	if !regexp.MustCompile(`^rlpd_[A-Za-z0-9_-]{43}$`).MatchString(token) {
		t.Errorf("token = %q, want rlpd_ and 43 base64url characters", token)
	}
	if !IsDeviceToken(token) {
		t.Error("IsDeviceToken refuses a new token")
	}
}

func TestIsDeviceTokenRefusesAnyOtherShape(t *testing.T) {
	token := NewDeviceToken()
	for _, text := range []string{"", token[5:], token[:47], token + "A", "rlpd_" + string(bytes.Repeat([]byte("+"), 43))} {
		if IsDeviceToken(text) {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestHashIsSHA256(t *testing.T) {
	want := sha256.Sum256([]byte("secret"))

	if !bytes.Equal(Hash("secret"), want[:]) {
		t.Error("hash is not the SHA-256 of the text")
	}
}
