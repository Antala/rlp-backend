package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/recordtest"
)

func redeem(t *testing.T, f *fixture, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, request{method: http.MethodPost, path: "/v1/enrolments/redeem", contentType: "application/json", body: []byte(body)})
}

func codeBody(code string) string {
	encoded, _ := json.Marshal(map[string]string{"code": code})
	return string(encoded)
}

func TestDeviceRedeemReturnsATokenThatAuthenticates(t *testing.T) {
	f := newFixture(t)

	response := redeem(t, f, codeBody(f.enrolment(t)))

	expectStatus(t, response, http.StatusCreated)
	token, _ := decode(t, response)["device_token"].(string)
	if !credential.IsDeviceToken(token) {
		t.Fatalf("device_token = %q, want rlpd_ and 43 base64url characters", token)
	}
	expectStatus(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusNoContent)
}

func TestDeviceRedeemRefusesAUsedCode(t *testing.T) {
	f := newFixture(t)
	code := f.enrolment(t)
	expectStatus(t, redeem(t, f, codeBody(code)), http.StatusCreated)

	expectError(t, redeem(t, f, codeBody(code)), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceRedeemRefusesAnExpiredCode(t *testing.T) {
	f := newFixture(t)
	code := f.enrolment(t)
	f.clock.Advance(time.Hour)

	expectError(t, redeem(t, f, codeBody(code)), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceRedeemRefusesALowercaseCode(t *testing.T) {
	f := newFixture(t)
	code := f.enrolment(t)

	expectError(t, redeem(t, f, codeBody(strings.ToLower(code))), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceRedeemRefusesAMalformedBody(t *testing.T) {
	f := newFixture(t)
	code := f.enrolment(t)

	expectError(t, redeem(t, f, "{"), http.StatusBadRequest, "bad_json", "")
	expectError(t, redeem(t, f, `{"code":"`+code+`","label":"x"}`), http.StatusUnprocessableEntity, "unknown_field", "label")
	expectError(t, redeem(t, f, `{"code":7}`), http.StatusUnprocessableEntity, "invalid", "code")
	expectError(t, f.do(t, request{method: http.MethodPost, path: "/v1/enrolments/redeem", contentType: "text/plain", body: []byte(codeBody(code))}),
		http.StatusUnsupportedMediaType, "unsupported_media_type", "")
}

func TestDeviceRedeemIsLimitedTo10AMinuteInTotal(t *testing.T) {
	f := newFixture(t)
	for range 10 {
		expectError(t, redeem(t, f, codeBody(credential.NewEnrolmentCode())), http.StatusUnauthorized, "unauthorised", "")
	}

	response := redeem(t, f, codeBody(f.enrolment(t)))

	expectError(t, response, http.StatusTooManyRequests, "rate_limited", "")
	if retry := response.Header().Get("Retry-After"); retry != "6" {
		t.Errorf("Retry-After = %q, want 6", retry)
	}
	f.clock.Advance(6 * time.Second)
	expectStatus(t, redeem(t, f, codeBody(f.enrolment(t))), http.StatusCreated)
}

func TestDeviceGetRefusesAMissingMalformedOrUnknownToken(t *testing.T) {
	f := newFixture(t)
	f.device(t)

	for _, header := range []string{"", "Bearer", "Bearer nonsense", "Basic " + credential.NewDeviceToken(), "Bearer " + credential.NewDeviceToken()} {
		response := f.do(t, request{method: http.MethodGet, path: "/v1/device", headers: map[string]string{"Authorization": header}})

		expectError(t, response, http.StatusUnauthorized, "unauthorised", "")
	}
}

func TestDeviceFailedAuthenticationsAreLimitedTo10AMinuteInTotal(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	unknown := request{method: http.MethodGet, path: "/v1/device", token: credential.NewDeviceToken()}
	for range 10 {
		expectError(t, f.do(t, unknown), http.StatusUnauthorized, "unauthorised", "")
	}

	response := f.do(t, unknown)

	expectError(t, response, http.StatusTooManyRequests, "rate_limited", "")
	if retry := response.Header().Get("Retry-After"); retry != "6" {
		t.Errorf("Retry-After = %q, want 6", retry)
	}
	expectStatus(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusNoContent)
	f.clock.Advance(6 * time.Second)
	expectError(t, f.do(t, unknown), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceDeleteRevokesTheToken(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)

	expectStatus(t, f.do(t, request{method: http.MethodDelete, path: "/v1/device", token: token}), http.StatusNoContent)

	expectError(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceRevokedTokenIsRefusedPastTheFailedAuthenticationLimit(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	expectStatus(t, f.do(t, request{method: http.MethodDelete, path: "/v1/device", token: token}), http.StatusNoContent)
	unknown := request{method: http.MethodGet, path: "/v1/device", token: credential.NewDeviceToken()}
	for range 10 {
		expectError(t, f.do(t, unknown), http.StatusUnauthorized, "unauthorised", "")
	}
	expectError(t, f.do(t, unknown), http.StatusTooManyRequests, "rate_limited", "")

	expectError(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceRevokedTokenDoesNotCountAgainstTheFailedAuthenticationLimit(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	expectStatus(t, f.do(t, request{method: http.MethodDelete, path: "/v1/device", token: token}), http.StatusNoContent)
	for range 10 {
		expectError(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusUnauthorized, "unauthorised", "")
	}

	expectError(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: credential.NewDeviceToken()}), http.StatusUnauthorized, "unauthorised", "")
}

func TestDeviceRequestsAreLimitedPerTokenToABurstOf30(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	other := f.device(t)
	for range 30 {
		expectStatus(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusNoContent)
	}

	response := f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token})

	expectError(t, response, http.StatusTooManyRequests, "rate_limited", "")
	if retry := response.Header().Get("Retry-After"); retry != "1" {
		t.Errorf("Retry-After = %q, want 1", retry)
	}
	expectStatus(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: other}), http.StatusNoContent)
	f.clock.Advance(500 * time.Millisecond)
	expectStatus(t, f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token}), http.StatusNoContent)
}

func TestDeviceUnknownRouteIsNotFound(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)

	response := f.do(t, request{method: http.MethodGet, path: "/v1/speakers", token: token})

	expectStatus(t, response, http.StatusNotFound)
}

func expectRestoreNumber(t *testing.T, f *fixture, response *httptest.ResponseRecorder) {
	t.Helper()
	want, err := f.rows.RestoreNumber(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Header().Get("RLP-Restore-Number"); got != want {
		t.Errorf("%d answer: RLP-Restore-Number = %q, want %q", response.Code, got, want)
	}
}

func expectNoRestoreNumber(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if values := response.Header().Values("RLP-Restore-Number"); len(values) != 0 {
		t.Errorf("%d answer: RLP-Restore-Number = %q, want none", response.Code, values)
	}
}

func TestDeviceAnswersCarryTheRestoreNumber(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	refused := recordtest.Speaker()
	refused.Scopes = []string{"phrasebook"}

	check := f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token})
	expectStatus(t, check, http.StatusNoContent)
	expectRestoreNumber(t, f, check)
	stored := f.putSpeaker(t, token, recordtest.Speaker())
	expectResult(t, stored, "stored")
	expectRestoreNumber(t, f, stored)
	consentRefused := f.putSpeaker(t, token, refused)
	expectError(t, consentRefused, http.StatusUnprocessableEntity, "consent_refused", "scopes")
	expectRestoreNumber(t, f, consentRefused)
	unknown := f.putRecording(t, token, recordtest.Recording(recordtest.SpeakerID()))
	expectError(t, unknown, http.StatusConflict, "speaker_unknown", "")
	expectRestoreNumber(t, f, unknown)
	for range 30 {
		f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token})
	}
	limited := f.do(t, request{method: http.MethodGet, path: "/v1/device", token: token})
	expectError(t, limited, http.StatusTooManyRequests, "rate_limited", "")
	expectRestoreNumber(t, f, limited)
}

func TestAnswersWithoutAValidTokenCarryNoRestoreNumber(t *testing.T) {
	f := newFixture(t)
	revoked := f.device(t)
	expectStatus(t, f.do(t, request{method: http.MethodDelete, path: "/v1/device", token: revoked}), http.StatusNoContent)

	redeemed := redeem(t, f, codeBody(f.enrolment(t)))
	expectStatus(t, redeemed, http.StatusCreated)
	expectNoRestoreNumber(t, redeemed)
	revokedAnswer := f.do(t, request{method: http.MethodGet, path: "/v1/device", token: revoked})
	expectError(t, revokedAnswer, http.StatusUnauthorized, "unauthorised", "")
	expectNoRestoreNumber(t, revokedAnswer)
	unknown := request{method: http.MethodGet, path: "/v1/device", token: credential.NewDeviceToken()}
	for range 10 {
		unknownAnswer := f.do(t, unknown)
		expectError(t, unknownAnswer, http.StatusUnauthorized, "unauthorised", "")
		expectNoRestoreNumber(t, unknownAnswer)
	}
	limited := f.do(t, unknown)
	expectError(t, limited, http.StatusTooManyRequests, "rate_limited", "")
	expectNoRestoreNumber(t, limited)
	notFound := f.do(t, request{method: http.MethodGet, path: "/v1/speakers", token: f.device(t)})
	expectStatus(t, notFound, http.StatusNotFound)
	expectNoRestoreNumber(t, notFound)
}
