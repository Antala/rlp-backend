package admin

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

// authenticator is a passkey held in memory, answering ceremonies as a browser would for origin.
type authenticator struct {
	origin       string
	rpID         string
	key          *ecdsa.PrivateKey
	credentialID []byte
	userHandle   []byte
	signCount    uint32
}

const (
	flagUserPresent  = 0x01
	flagUserVerified = 0x04
	flagAttested     = 0x40
)

func newAuthenticator(t *testing.T, origin, rpID string) *authenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credentialID := make([]byte, 16)
	rand.Read(credentialID)
	return &authenticator{origin: origin, rpID: rpID, key: key, credentialID: credentialID}
}

var encode = base64.RawURLEncoding.EncodeToString

func decodeOptions(t *testing.T, body []byte) (challenge string, userHandle []byte) {
	t.Helper()
	var options struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			User      struct {
				ID string `json:"id"`
			} `json:"user"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(body, &options); err != nil {
		t.Fatalf("options %q: %v", body, err)
	}
	handle, err := base64.RawURLEncoding.DecodeString(options.PublicKey.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	return options.PublicKey.Challenge, handle
}

func (a *authenticator) clientData(t *testing.T, kind, challenge string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": a.origin, "crossOrigin": false})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (a *authenticator) authenticatorData(flags byte) []byte {
	rpIDHash := sha256.Sum256([]byte(a.rpID))
	data := append(rpIDHash[:], flags)
	return binary.BigEndian.AppendUint32(data, a.signCount)
}

// create answers the options of a registration ceremony with a new credential.
func (a *authenticator) create(t *testing.T, options []byte) []byte {
	t.Helper()
	challenge, userHandle := decodeOptions(t, options)
	a.userHandle = userHandle
	publicKey, err := webauthncbor.Marshal(map[int]any{
		1: 2, 3: -7, -1: 1,
		-2: a.key.PublicKey.X.FillBytes(make([]byte, 32)),
		-3: a.key.PublicKey.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	data := a.authenticatorData(flagUserPresent | flagUserVerified | flagAttested)
	data = append(data, make([]byte, 16)...)
	data = binary.BigEndian.AppendUint16(data, uint16(len(a.credentialID)))
	data = append(data, a.credentialID...)
	data = append(data, publicKey...)
	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})
	if err != nil {
		t.Fatal(err)
	}
	return a.respond(t, map[string]any{
		"clientDataJSON":    encode(a.clientData(t, "webauthn.create", challenge)),
		"attestationObject": encode(attestation),
		"transports":        []string{"internal"},
	})
}

// get answers the options of a sign-in ceremony, signing with the credential.
func (a *authenticator) get(t *testing.T, options []byte) []byte {
	t.Helper()
	challenge, _ := decodeOptions(t, options)
	a.signCount++
	clientData := a.clientData(t, "webauthn.get", challenge)
	data := a.authenticatorData(flagUserPresent | flagUserVerified)
	clientDataHash := sha256.Sum256(clientData)
	digest := sha256.Sum256(append(append([]byte{}, data...), clientDataHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return a.respond(t, map[string]any{
		"clientDataJSON":    encode(clientData),
		"authenticatorData": encode(data),
		"signature":         encode(signature),
		"userHandle":        encode(a.userHandle),
	})
}

func (a *authenticator) respond(t *testing.T, response map[string]any) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id":                      encode(a.credentialID),
		"rawId":                   encode(a.credentialID),
		"type":                    "public-key",
		"response":                response,
		"clientExtensionResults":  map[string]any{},
		"authenticatorAttachment": "platform",
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}
