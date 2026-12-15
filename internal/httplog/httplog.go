// Package httplog logs each request by its route pattern, status and duration, and nothing else about it.
package httplog

import (
	"log/slog"
	"net/http"
	"time"
)

// Handler logs each request next serves. next must be, or pass the request unchanged to, the http.ServeMux that sets its pattern.
func Handler(logger *slog.Logger, now func() time.Time, next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		started := now()
		recorder := &statusRecorder{ResponseWriter: response, status: http.StatusOK}

		next.ServeHTTP(recorder, request)

		route := request.Pattern
		if route == "" || route == "/" {
			route = "unmatched"
		}
		logger.Info("request",
			"route", route,
			"status", recorder.status,
			"duration_ms", now().Sub(started).Milliseconds(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (recorder *statusRecorder) WriteHeader(status int) {
	recorder.status = status
	recorder.ResponseWriter.WriteHeader(status)
}

func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}
