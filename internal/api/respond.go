package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/store"
)

const jsonBodyLimit = 16 * 1024

type errorBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func writeJSON(response http.ResponseWriter, status int, body any) {
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(status)
	json.NewEncoder(response).Encode(body)
}

// writeError answers in the contract's error shape. message must never contain a submitted value.
func writeError(response http.ResponseWriter, status int, code, message, field string) {
	writeJSON(response, status, errorBody{Error: code, Message: message, Field: field})
}

func writeResult(response http.ResponseWriter, result store.Result) {
	writeJSON(response, http.StatusOK, map[string]store.Result{"result": result})
}

// writeFailure answers for an error from parsing or storing a row.
func writeFailure(response http.ResponseWriter, err error) {
	var recordError *record.Error
	switch {
	case errors.As(err, &recordError) && recordError.Code == record.CodeBadJSON:
		writeError(response, http.StatusBadRequest, recordError.Code, recordError.Message, "")
	case errors.As(err, &recordError):
		writeError(response, http.StatusUnprocessableEntity, recordError.Code, recordError.Message, recordError.Field)
	case errors.Is(err, store.ErrOwnedElsewhere):
		writeError(response, http.StatusConflict, "owned_elsewhere", "Another device uploaded this first.", "")
	case errors.Is(err, store.ErrSpeakerUnknown):
		writeError(response, http.StatusConflict, "speaker_unknown", "The server does not hold the speaker yet.", "")
	case errors.Is(err, store.ErrRecordingUnknown):
		writeError(response, http.StatusConflict, "recording_unknown", "The server does not hold the recording.", "")
	case errors.Is(err, store.ErrSpeakerWithdrawn):
		writeError(response, http.StatusGone, "speaker_withdrawn", "The speaker has withdrawn.", "")
	case errors.Is(err, errTooLarge):
		writeError(response, http.StatusRequestEntityTooLarge, "too_large", "The body is too large.", "")
	case errors.Is(err, errMediaType):
		writeError(response, http.StatusUnsupportedMediaType, "unsupported_media_type", "The body has the wrong content type.", "")
	default:
		writeError(response, http.StatusInternalServerError, "internal", "The server failed.", "")
	}
}

var (
	errTooLarge  = errors.New("api: body too large")
	errMediaType = errors.New("api: wrong content type")
)

// readJSON reads a JSON request body of at most 16 KiB.
func readJSON(response http.ResponseWriter, request *http.Request) ([]byte, error) {
	if !hasMediaType(request, "application/json") {
		return nil, errMediaType
	}
	body, err := io.ReadAll(http.MaxBytesReader(response, request.Body, jsonBodyLimit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, errTooLarge
	}
	return body, err
}

func hasMediaType(request *http.Request, want string) bool {
	mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	return err == nil && mediaType == want
}
