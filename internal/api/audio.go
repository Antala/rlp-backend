package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/Antala/rlp-backend/internal/store"
	"github.com/Antala/rlp-backend/internal/wav"
)

const audioLimit = 1 << 20

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

var errInvalidAudio = errors.New("api: invalid audio")

// audioTarget is the row an audio upload belongs to.
type audioTarget struct {
	find  func(ctx context.Context) (store.Audio, error)
	check func(content []byte, audio store.Audio) error
	mark  func(ctx context.Context, digest string) error
}

func (server *Server) putRecordingAudio(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	id := request.PathValue("id")
	server.putAudio(response, request, audioTarget{
		find: func(ctx context.Context) (store.Audio, error) {
			return server.rows.RecordingAudio(ctx, device, id)
		},
		check: func(content []byte, audio store.Audio) error {
			return wav.CheckRecording(content, audio.Seconds)
		},
		mark: func(ctx context.Context, digest string) error {
			return server.rows.MarkRecordingAudio(ctx, device, id, digest)
		},
	})
}

func (server *Server) putConsentAudio(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	speaker := request.PathValue("speaker")
	server.putAudio(response, request, audioTarget{
		find: func(ctx context.Context) (store.Audio, error) {
			return server.rows.ConsentAudio(ctx, device, speaker)
		},
		check: func(content []byte, audio store.Audio) error {
			return wav.CheckConsent(content)
		},
		mark: func(ctx context.Context, digest string) error {
			return server.rows.MarkConsentAudio(ctx, device, speaker, digest)
		},
	})
}

// putAudio checks the headers and the row before it reads the body, then stores the audio and marks the row.
func (server *Server) putAudio(response http.ResponseWriter, request *http.Request, target audioTarget) {
	digest, err := checkAudioHeaders(request)
	if err != nil {
		writeAudioFailure(response, err)
		return
	}
	audio, err := target.find(request.Context())
	if err != nil {
		writeAudioFailure(response, err)
		return
	}
	if audio.Digest != "" {
		writeStoredAudio(response, audio, digest)
		return
	}

	content, err := io.ReadAll(http.MaxBytesReader(response, request.Body, audioLimit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeAudioFailure(response, errTooLarge)
		return
	}
	if err != nil {
		writeAudioFailure(response, err)
		return
	}
	if sum := sha256.Sum256(content); hex.EncodeToString(sum[:]) != digest {
		writeAudioFailure(response, errInvalidAudio)
		return
	}
	if err := target.check(content, audio); err != nil {
		writeAudioFailure(response, errInvalidAudio)
		return
	}

	server.storeAudio(response, request.Context(), target, content, digest)
}

// storeAudio writes the blob, then marks the row, deleting the blob again if the row has gone meanwhile.
func (server *Server) storeAudio(response http.ResponseWriter, ctx context.Context, target audioTarget, content []byte, digest string) {
	server.blobMutex.Lock()
	defer server.blobMutex.Unlock()

	audio, err := target.find(ctx)
	if err != nil {
		writeAudioFailure(response, err)
		return
	}
	if audio.Digest != "" {
		writeStoredAudio(response, audio, digest)
		return
	}
	if err := server.blobs.Put(ctx, audio.Key, bytes.NewReader(content)); err != nil {
		writeAudioFailure(response, err)
		return
	}
	if err := target.mark(ctx, digest); err != nil {
		server.blobs.Delete(ctx, audio.Key)
		writeAudioFailure(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, map[string]store.Result{"result": store.Stored})
}

// checkAudioHeaders returns the body's digest from Content-SHA256 once the content type and length are right.
func checkAudioHeaders(request *http.Request) (string, error) {
	if !hasMediaType(request, "audio/wav") {
		return "", errMediaType
	}
	if request.ContentLength > audioLimit {
		return "", errTooLarge
	}
	if request.ContentLength < 1 {
		return "", errInvalidAudio
	}
	digest := request.Header.Get("Content-SHA256")
	if !digestPattern.MatchString(digest) {
		return "", errInvalidAudio
	}
	return digest, nil
}

func writeStoredAudio(response http.ResponseWriter, audio store.Audio, digest string) {
	if audio.Digest != digest {
		writeError(response, http.StatusConflict, "audio_exists", "Other audio is already stored for this row.", "")
		return
	}
	writeResult(response, store.Unchanged)
}

func writeAudioFailure(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errInvalidAudio):
		writeError(response, http.StatusUnprocessableEntity, "invalid_audio", "The audio is not a WAV in the app's format, or does not match its digest, length or row.", "")
	case errors.Is(err, store.ErrNoConsentAudio):
		writeError(response, http.StatusUnprocessableEntity, "invalid", "The speaker row names no spoken consent.", "consent_audio")
	case errors.Is(err, store.ErrAudioExists):
		writeError(response, http.StatusConflict, "audio_exists", "Other audio is already stored for this row.", "")
	default:
		writeFailure(response, err)
	}
}
