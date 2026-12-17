package api

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/store"
)

type deviceHandler func(http.ResponseWriter, *http.Request, store.DeviceID)

func (server *Server) redeem(response http.ResponseWriter, request *http.Request) {
	if !server.allow(response, server.redemptions) {
		return
	}
	body, err := readJSON(response, request)
	if err != nil {
		writeFailure(response, err)
		return
	}
	code, err := parseRedemption(body)
	if err != nil {
		writeFailure(response, err)
		return
	}
	if !credential.IsEnrolmentCode(code) {
		writeUnauthorised(response)
		return
	}

	token := credential.NewDeviceToken()
	_, err = server.rows.Redeem(request.Context(), credential.Hash(code), credential.Hash(token), server.today())
	if errors.Is(err, store.ErrUnauthorised) {
		writeUnauthorised(response)
		return
	}
	if err != nil {
		writeFailure(response, err)
		return
	}
	writeJSON(response, http.StatusCreated, map[string]string{"device_token": token})
}

// parseRedemption reads {"code": "…"}, refusing any other key.
func parseRedemption(body []byte) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return "", &record.Error{Code: record.CodeBadJSON, Message: "The body is not a JSON object."}
	}
	for key := range fields {
		if key != "code" {
			return "", &record.Error{Code: record.CodeUnknownField, Field: key, Message: "The body has a field the API does not define."}
		}
	}
	var code string
	if err := json.Unmarshal(fields["code"], &code); err != nil {
		return "", &record.Error{Code: record.CodeInvalid, Field: "code", Message: "The code must be a string."}
	}
	return code, nil
}

func (server *Server) checkDevice(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	response.WriteHeader(http.StatusNoContent)
}

func (server *Server) leave(response http.ResponseWriter, request *http.Request, device store.DeviceID) {
	if err := server.rows.LeaveDevice(request.Context(), device, server.today()); err != nil {
		writeFailure(response, err)
		return
	}
	response.WriteHeader(http.StatusNoContent)
}

// authenticated admits a request bearing a device token that is known, not revoked and within its rate limit.
// Missing, malformed and unknown tokens share one limit across every caller.
func (server *Server) authenticated(handler deviceHandler) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		device, err := server.authenticate(request.Context(), request.Header.Get("Authorization"))
		// Refuse a revoked device's token outside the shared limit, so that strangers cannot keep it from learning it was revoked.
		if errors.Is(err, store.ErrRevoked) {
			writeUnauthorised(response)
			return
		}
		if errors.Is(err, store.ErrUnauthorised) {
			if server.allow(response, server.failedAuthentications) {
				writeUnauthorised(response)
			}
			return
		}
		if err != nil {
			writeFailure(response, err)
			return
		}
		restoreNumber, err := server.rows.RestoreNumber(request.Context())
		if err != nil {
			writeFailure(response, err)
			return
		}
		response.Header().Set("RLP-Restore-Number", restoreNumber)
		if !server.allow(response, server.limiter(device)) {
			return
		}
		handler(response, request, device)
	}
}

func (server *Server) authenticate(ctx context.Context, authorization string) (store.DeviceID, error) {
	token, found := strings.CutPrefix(authorization, "Bearer ")
	if !found || !credential.IsDeviceToken(token) {
		return 0, store.ErrUnauthorised
	}
	return server.rows.Authenticate(ctx, credential.Hash(token), server.today())
}

func writeUnauthorised(response http.ResponseWriter) {
	writeError(response, http.StatusUnauthorized, "unauthorised", "The token or code is missing, unknown, used or revoked.", "")
}

// limiter allows each device 120 requests a minute, in bursts of up to 30.
func (server *Server) limiter(device store.DeviceID) *rate.Limiter {
	server.limitersMutex.Lock()
	defer server.limitersMutex.Unlock()
	limiter, found := server.limiters[device]
	if !found {
		limiter = rate.NewLimiter(rate.Every(500*time.Millisecond), 30)
		server.limiters[device] = limiter
	}
	return limiter
}

// allow takes one request from limiter, or answers 429 with the whole seconds until one is free.
func (server *Server) allow(response http.ResponseWriter, limiter *rate.Limiter) bool {
	now := server.now()
	reservation := limiter.ReserveN(now, 1)
	delay := reservation.DelayFrom(now)
	if delay == 0 {
		return true
	}
	reservation.CancelAt(now)
	response.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(delay.Seconds()))))
	writeError(response, http.StatusTooManyRequests, "rate_limited", "Too many requests; retry later.", "")
	return false
}
