package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/wavtest"
)

func digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func (f *fixture) putAudio(t *testing.T, token, path string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, request{method: http.MethodPut, path: path, token: token, contentType: "audio/wav", headers: map[string]string{"Content-SHA256": digest(content)}, body: content})
}

func recordingAudioPath(recording record.Recording) string {
	return "/v1/recordings/" + recording.ID + "/audio"
}

func consentAudioPath(speaker record.Speaker) string {
	return "/v1/speakers/" + speaker.Speaker + "/consent-audio"
}

func expectCreated(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	expectStatus(t, response, http.StatusCreated)
	if got := decode(t, response)["result"]; got != "stored" {
		t.Fatalf("result = %v, want stored", got)
	}
}

func (f *fixture) expectBlob(t *testing.T, key string, want []byte) {
	t.Helper()
	reader, err := f.blobs.Open(context.Background(), key)
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	defer reader.Close()
	if !bytes.Equal(readAll(t, reader), want) {
		t.Errorf("%s holds other content", key)
	}
}

func (f *fixture) expectNoBlob(t *testing.T, key string) {
	t.Helper()
	if _, err := f.blobs.Open(context.Background(), key); err != blob.ErrNotFound {
		t.Errorf("%s: error = %v, want no blob", key, err)
	}
}

func TestAudioPutStoresARecordingThenIsUnchanged(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	audio := wavtest.Sine(recording.DurationSeconds)

	expectCreated(t, f.putAudio(t, token, recordingAudioPath(recording), audio))
	f.expectBlob(t, recording.Audio, audio)

	expectResult(t, f.putAudio(t, token, recordingAudioPath(recording), audio), "unchanged")
}

func TestAudioPutOfADifferentFileIsAudioExists(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	audio := wavtest.Sine(recording.DurationSeconds)
	expectCreated(t, f.putAudio(t, token, recordingAudioPath(recording), audio))

	response := f.putAudio(t, token, recordingAudioPath(recording), wavtest.Sine(recording.DurationSeconds+0.05))

	expectError(t, response, http.StatusConflict, "audio_exists", "")
	f.expectBlob(t, recording.Audio, audio)
}

func TestAudioPutAcceptsADataChunkThatRunsPastTheEnd(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	audio := wavtest.Sine(recording.DurationSeconds + 1)[:44+int(recording.DurationSeconds*32000)]

	expectCreated(t, f.putAudio(t, token, recordingAudioPath(recording), audio))
}

func TestAudioPutRefusesInvalidAudio(t *testing.T) {
	stereo := wavtest.Encode(wavtest.Options{Seconds: 2.5, Channels: 2})
	cases := map[string]func(recording record.Recording) []byte{
		"not a WAV":          func(record.Recording) []byte { return []byte("not audio at all") },
		"stereo":             func(record.Recording) []byte { return stereo },
		"a different length": func(recording record.Recording) []byte { return wavtest.Sine(recording.DurationSeconds + 0.2) },
	}
	for name, audio := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			token := f.device(t)
			_, recording := f.givenSpeaker(t, token)

			response := f.putAudio(t, token, recordingAudioPath(recording), audio(recording))

			expectError(t, response, http.StatusUnprocessableEntity, "invalid_audio", "")
			f.expectNoBlob(t, recording.Audio)
		})
	}
}

func TestAudioPutRefusesADigestThatDoesNotMatch(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	audio := wavtest.Sine(recording.DurationSeconds)

	for _, header := range []string{digest([]byte("other")), strings.ToUpper(digest(audio)), "", "abc"} {
		response := f.do(t, request{method: http.MethodPut, path: recordingAudioPath(recording), token: token, contentType: "audio/wav", headers: map[string]string{"Content-SHA256": header}, body: audio})

		expectError(t, response, http.StatusUnprocessableEntity, "invalid_audio", "")
	}
	f.expectNoBlob(t, recording.Audio)
}

func TestAudioPutRefusesTheWrongContentType(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	audio := wavtest.Sine(recording.DurationSeconds)

	response := f.do(t, request{method: http.MethodPut, path: recordingAudioPath(recording), token: token, contentType: "application/octet-stream", headers: map[string]string{"Content-SHA256": digest(audio)}, body: audio})

	expectError(t, response, http.StatusUnsupportedMediaType, "unsupported_media_type", "")
}

func TestAudioPutRefusesAnEmptyBodyAndOneOver1MiB(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)

	expectError(t, f.putAudio(t, token, recordingAudioPath(recording), nil), http.StatusUnprocessableEntity, "invalid_audio", "")
	expectError(t, f.putAudio(t, token, recordingAudioPath(recording), make([]byte, 1<<20+1)), http.StatusRequestEntityTooLarge, "too_large", "")
}

func TestAudioPutRefusesABodyWithNoContentLength(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	_, recording := f.givenSpeaker(t, token)
	audio := wavtest.Sine(recording.DurationSeconds)
	request := httptest.NewRequest(http.MethodPut, recordingAudioPath(recording), io.MultiReader(bytes.NewReader(audio)))
	request.ContentLength = -1
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "audio/wav")
	request.Header.Set("Content-SHA256", digest(audio))
	response := httptest.NewRecorder()

	f.server.ServeHTTP(response, request)

	expectError(t, response, http.StatusUnprocessableEntity, "invalid_audio", "")
	f.expectNoBlob(t, recording.Audio)
}

func TestAudioPutNeedsAToken(t *testing.T) {
	f := newFixture(t)
	_, recording := f.givenSpeaker(t, f.device(t))

	response := f.putAudio(t, "", recordingAudioPath(recording), wavtest.Sine(recording.DurationSeconds))

	expectError(t, response, http.StatusUnauthorized, "unauthorised", "")
}

func TestAudioPutOfAnUnknownRecordingIsRecordingUnknown(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	recording := recordtest.Recording(speaker.Speaker)

	response := f.putAudio(t, token, recordingAudioPath(recording), wavtest.Sine(recording.DurationSeconds))

	expectError(t, response, http.StatusConflict, "recording_unknown", "")
}

func TestAudioPutOfAnotherDevicesRecordingIsOwnedElsewhere(t *testing.T) {
	f := newFixture(t)
	_, recording := f.givenSpeaker(t, f.device(t))

	response := f.putAudio(t, f.device(t), recordingAudioPath(recording), wavtest.Sine(recording.DurationSeconds))

	expectError(t, response, http.StatusConflict, "owned_elsewhere", "")
	f.expectNoBlob(t, recording.Audio)
}

func TestAudioPutStoresSpokenConsentOfAtMost30Point5Seconds(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	audio := wavtest.Sine(4)

	expectError(t, f.putAudio(t, token, consentAudioPath(speaker), wavtest.Sine(30.6)), http.StatusUnprocessableEntity, "invalid_audio", "")
	expectCreated(t, f.putAudio(t, token, consentAudioPath(speaker), audio))
	f.expectBlob(t, *speaker.ConsentAudio, audio)
}

func TestAudioPutOfConsentTheRowDoesNotNameIsInvalid(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker := recordtest.Speaker()
	speaker.ConsentAudio = nil
	expectResult(t, f.putSpeaker(t, token, speaker), "stored")

	response := f.putAudio(t, token, consentAudioPath(speaker), wavtest.Sine(4))

	expectError(t, response, http.StatusUnprocessableEntity, "invalid", "consent_audio")
}

func TestAudioPutOfAnUnknownSpeakersConsentIsSpeakerUnknown(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)

	response := f.putAudio(t, token, consentAudioPath(recordtest.Speaker()), wavtest.Sine(4))

	expectError(t, response, http.StatusConflict, "speaker_unknown", "")
}

func TestAudioPutOfAWithdrawnSpeakersConsentIsSpeakerWithdrawn(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	expectResult(t, f.putSpeaker(t, token, recordtest.Withdrawal(speaker)), "withdrawn")

	response := f.putAudio(t, token, consentAudioPath(speaker), wavtest.Sine(4))

	expectError(t, response, http.StatusGone, "speaker_withdrawn", "")
	f.expectNoBlob(t, *speaker.ConsentAudio)
}

// withdrawingBlobs withdraws a speaker as the first blob is written, as a withdrawal arriving mid-upload would.
type withdrawingBlobs struct {
	blob.Store
	withdraw func()
}

func (blobs *withdrawingBlobs) Put(ctx context.Context, key string, content io.Reader) error {
	if blobs.withdraw != nil {
		blobs.withdraw()
		blobs.withdraw = nil
	}
	return blobs.Store.Put(ctx, key, content)
}

func TestAudioPutDuringAWithdrawalLeavesNoBlob(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, recording := f.givenSpeaker(t, token)
	blobs := &withdrawingBlobs{Store: f.blobs}
	f.server.blobs = blobs
	blobs.withdraw = func() {
		device, err := f.rows.Authenticate(context.Background(), credential.Hash(token), start)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.rows.PutSpeaker(context.Background(), device, recordtest.Withdrawal(speaker), start); err != nil {
			t.Fatal(err)
		}
	}

	response := f.putAudio(t, token, recordingAudioPath(recording), wavtest.Sine(recording.DurationSeconds))

	expectError(t, response, http.StatusConflict, "recording_unknown", "")
	f.expectNoBlob(t, recording.Audio)
}

func TestAudioPutAfterSpokenConsentWasDroppedAndAddedSurvivesReconcile(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, _ := f.givenSpeaker(t, token)
	expectCreated(t, f.putAudio(t, token, consentAudioPath(speaker), wavtest.Sine(4)))
	withoutConsent := speaker
	withoutConsent.ConsentAudio = nil
	expectResult(t, f.putSpeaker(t, token, withoutConsent), "stored")
	expectResult(t, f.putSpeaker(t, token, speaker), "stored")
	audio := wavtest.Sine(5)

	expectCreated(t, f.putAudio(t, token, consentAudioPath(speaker), audio))

	if err := f.server.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.expectBlob(t, *speaker.ConsentAudio, audio)
}
