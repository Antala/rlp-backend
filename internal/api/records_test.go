package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

func TestSpeakerPutStoresThenIsUnchanged(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()

	expectResult(t, f.putSpeaker(t, token, speaker), "stored")
	expectResult(t, f.putSpeaker(t, token, speaker), "unchanged")
}

func TestSpeakerPutNeedsAToken(t *testing.T) {
	f := newFixture(t)

	expectError(t, f.putSpeaker(t, "", recordtest.Speaker()), http.StatusUnauthorized, "unauthorised", "")
}

func TestSpeakerPutRefusesAnIDThatDiffersFromThePath(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)

	response := f.putJSON(t, token, "/v1/speakers/"+recordtest.SpeakerID(), recordtest.Speaker())

	expectError(t, response, http.StatusUnprocessableEntity, "invalid", "speaker")
}

func TestSpeakerPutRefusesMalformedBodies(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()
	path := "/v1/speakers/" + speaker.Speaker

	expectError(t, f.do(t, request{method: http.MethodPut, path: path, token: token, contentType: "application/json", body: []byte("[")}),
		http.StatusBadRequest, "bad_json", "")
	expectError(t, f.do(t, request{method: http.MethodPut, path: path, token: token, contentType: "application/json", body: []byte(`{"speaker":"` + speaker.Speaker + `","extra":1}`)}),
		http.StatusUnprocessableEntity, "unknown_field", "extra")
	expectError(t, f.do(t, request{method: http.MethodPut, path: path, token: token, body: []byte(`{}`)}),
		http.StatusUnsupportedMediaType, "unsupported_media_type", "")
}

func TestSpeakerPutRefusesABodyOver16KiB(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()
	body := []byte(`{"speaker":"` + strings.Repeat("a", 16*1024) + `"}`)

	response := f.do(t, request{method: http.MethodPut, path: "/v1/speakers/" + speaker.Speaker, token: token, contentType: "application/json", body: body})

	expectError(t, response, http.StatusRequestEntityTooLarge, "too_large", "")
}

func TestSpeakerPutWithNoScopeIsConsentRefused(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()
	speaker.Scopes = []string{}

	expectError(t, f.putSpeaker(t, token, speaker), http.StatusUnprocessableEntity, "consent_refused", "scopes")
}

func TestSpeakerPutWithPhrasebookOnlyIsConsentRefused(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()
	speaker.Scopes = []string{"phrasebook"}

	expectError(t, f.putSpeaker(t, token, speaker), http.StatusUnprocessableEntity, "consent_refused", "scopes")
}

func TestSpeakerPutRefusesAChangedVariety(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	speaker.Variety = "eky"

	expectError(t, f.putSpeaker(t, token, speaker), http.StatusUnprocessableEntity, "immutable", "variety")
}

func TestSpeakerPutRefusesAChangedConsentVersion(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	changed := "made-up-2"
	speaker.ConsentVersion = &changed

	expectError(t, f.putSpeaker(t, token, speaker), http.StatusUnprocessableEntity, "immutable", "consent_version")
}

func TestSpeakerPutRefusesAConsentVersionOver64Characters(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()
	tooLong := strings.Repeat("v", 65)
	speaker.ConsentVersion = &tooLong

	expectError(t, f.putSpeaker(t, token, speaker), http.StatusUnprocessableEntity, "invalid", "consent_version")
}

func TestSpeakerPutFromAnotherDeviceIsOwnedElsewhere(t *testing.T) {
	f := newFixture(t)
	speaker, _ := f.givenSpeaker(t, f.device(t))

	expectError(t, f.putSpeaker(t, f.device(t), speaker), http.StatusConflict, "owned_elsewhere", "")
}

func TestSpeakerWithdrawalAnswersWithdrawnAndThenRefusesTheSpeaker(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)

	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")
	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")

	expectError(t, f.putSpeaker(t, token, speaker), http.StatusGone, "speaker_withdrawn", "")
}

func TestSpeakerWithdrawalDeletesTheAudioAndMarksTheWithdrawal(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, recording := f.givenSpeaker(t, token)
	for _, key := range []string{recording.Audio, *speaker.ConsentAudio} {
		if err := f.blobs.Put(context.Background(), key, bytes.NewReader([]byte("audio"))); err != nil {
			t.Fatal(err)
		}
	}

	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")

	for _, key := range []string{recording.Audio, *speaker.ConsentAudio} {
		if _, err := f.blobs.Open(context.Background(), key); err != blob.ErrNotFound {
			t.Errorf("%s: error = %v, want deleted", key, err)
		}
	}
	marker, err := f.blobs.Open(context.Background(), "withdrawals/"+speaker.Speaker)
	if err != nil {
		t.Fatalf("withdrawal marker: %v", err)
	}
	marker.Close()
}

// failingDeletes refuses to delete anything.
type failingDeletes struct{ blob.Store }

func (failingDeletes) Delete(context.Context, string) error {
	return errors.New("made-up deletion failure")
}

func TestSpeakerWithdrawalIsMarkedWhenItsAudioCannotBeDeleted(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, recording := f.givenSpeaker(t, token)
	if err := f.blobs.Put(context.Background(), recording.Audio, bytes.NewReader([]byte("audio"))); err != nil {
		t.Fatal(err)
	}
	f.server.blobs = failingDeletes{f.blobs}

	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")

	marker, err := f.blobs.Open(context.Background(), "withdrawals/"+speaker.Speaker)
	if err != nil {
		t.Fatalf("withdrawal marker: %v", err)
	}
	marker.Close()
}

func TestRecordingPutStoresThenIsUnchangedThenReplaces(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)

	expectResult(t, f.putRecording(t, token, recording), "unchanged")
	recording.Text = "A corrected made-up sentence"
	expectResult(t, f.putRecording(t, token, recording), "stored")
}

func TestRecordingPutOfAnUnknownSpeakerIsSpeakerUnknown(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)

	response := f.putRecording(t, token, recordtest.Recording(recordtest.SpeakerID()))

	expectError(t, response, http.StatusConflict, "speaker_unknown", "")
}

func TestRecordingPutOfAWithdrawnSpeakerIsSpeakerWithdrawn(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")

	response := f.putRecording(t, token, recordtest.Recording(speaker.Speaker))

	expectError(t, response, http.StatusGone, "speaker_withdrawn", "")
}

func TestRecordingPutOfAnotherDevicesSpeakerIsOwnedElsewhere(t *testing.T) {
	f := newFixture(t)
	speaker, _ := f.givenSpeaker(t, f.device(t))

	response := f.putRecording(t, f.device(t), recordtest.Recording(speaker.Speaker))

	expectError(t, response, http.StatusConflict, "owned_elsewhere", "")
}

func TestRecordingPutRefusesAChangedDay(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	recording.RecordedOn = "2026-12-11"

	expectError(t, f.putRecording(t, token, recording), http.StatusUnprocessableEntity, "immutable", "recorded_on")
}

func TestRecordingPutRefusesAnInvalidField(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	recording := recordtest.Recording(speaker.Speaker)
	recording.SampleRate = 44100

	expectError(t, f.putRecording(t, token, recording), http.StatusUnprocessableEntity, "invalid", "sample_rate")
}

func TestValidationPutStoresThenIsUnchanged(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	validator, _ := f.givenSpeaker(t, token)
	validation := recordtest.Validation(recording.ID, validator.Speaker)

	expectResult(t, f.putValidation(t, token, validation), "stored")
	expectResult(t, f.putValidation(t, token, validation), "unchanged")
}

func TestValidationPutOfAnUnknownRecordingIsRecordingUnknown(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	validator, _ := f.givenSpeaker(t, token)

	response := f.putValidation(t, token, recordtest.Validation(recordtest.RecordingID(), validator.Speaker))

	expectError(t, response, http.StatusConflict, "recording_unknown", "")
}

func TestValidationPutOfAWithdrawnSpeakersRecordingIsRecordingUnknown(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, recording := f.givenSpeaker(t, token)
	validator, _ := f.givenSpeaker(t, token)
	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")

	response := f.putValidation(t, token, recordtest.Validation(recording.ID, validator.Speaker))

	expectError(t, response, http.StatusConflict, "recording_unknown", "")
}

func TestValidationPutByAWithdrawnValidatorIsSpeakerWithdrawn(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	validator, _ := f.givenSpeaker(t, token)
	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(validator)), "withdrawn")

	response := f.putValidation(t, token, recordtest.Validation(recording.ID, validator.Speaker))

	expectError(t, response, http.StatusGone, "speaker_withdrawn", "")
}

func TestValidationPutOfOnesOwnRecordingIsConsentRefused(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, recording := f.givenSpeaker(t, token)

	response := f.putValidation(t, token, recordtest.Validation(recording.ID, speaker.Speaker))

	expectError(t, response, http.StatusUnprocessableEntity, "consent_refused", "validator")
}

func TestValidationPutOfAnotherDevicesRecordingIsOwnedElsewhere(t *testing.T) {
	f := newFixture(t)
	_, recording := f.givenSpeaker(t, f.device(t))
	token := f.device(t)
	validator, _ := f.givenSpeaker(t, token)

	response := f.putValidation(t, token, recordtest.Validation(recording.ID, validator.Speaker))

	expectError(t, response, http.StatusConflict, "owned_elsewhere", "")
}

func TestValidationPutRefusesAPathThatDiffersFromTheBody(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	validator, _ := f.givenSpeaker(t, token)
	validation := recordtest.Validation(recording.ID, validator.Speaker)

	response := f.putJSON(t, token, "/v1/validations/"+recording.ID+"/"+recordtest.SpeakerID(), validation)

	expectError(t, response, http.StatusUnprocessableEntity, "invalid", "validator")
}

func TestSpeakerPutOfAnIDAnOfficerWithdrewIsSpeakerWithdrawnOnEveryDevice(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.Speaker()
	if err := f.rows.WithdrawSpeaker(context.Background(), speaker.Speaker, store.Audit{Action: "speaker-withdraw", Target: speaker.Speaker, Day: start}); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		expectError(t, f.putSpeaker(t, f.device(t), speaker), http.StatusGone, "speaker_withdrawn", "")
	}
}
