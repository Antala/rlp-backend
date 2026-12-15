package api

import (
	"net/http"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/store"
)

func (server *Server) putSpeaker(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	body, err := readJSON(response, request)
	if err != nil {
		writeFailure(response, err)
		return
	}
	speaker, err := record.ParseSpeaker(body, request.PathValue("speaker"), server.today())
	if err != nil {
		writeFailure(response, err)
		return
	}
	result, err := server.rows.PutSpeaker(request.Context(), device, speaker, server.today())
	if err != nil {
		writeFailure(response, err)
		return
	}

	if result == store.Withdrawn {
		server.finishWithdrawals(request.Context())
	}
	writeResult(response, result)
}

func (server *Server) putRecording(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	body, err := readJSON(response, request)
	if err != nil {
		writeFailure(response, err)
		return
	}
	recording, err := record.ParseRecording(body, request.PathValue("id"), server.today())
	if err != nil {
		writeFailure(response, err)
		return
	}
	result, err := server.rows.PutRecording(request.Context(), device, recording)
	if err != nil {
		writeFailure(response, err)
		return
	}
	writeResult(response, result)
}

func (server *Server) putValidation(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	body, err := readJSON(response, request)
	if err != nil {
		writeFailure(response, err)
		return
	}
	validation, err := record.ParseValidation(body, request.PathValue("recording"), request.PathValue("validator"))
	if err != nil {
		writeFailure(response, err)
		return
	}
	result, err := server.rows.PutValidation(request.Context(), device, validation)
	if err != nil {
		writeFailure(response, err)
		return
	}
	writeResult(response, result)
}
