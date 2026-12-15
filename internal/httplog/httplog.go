// Package httplog logs each failed request by its route pattern, status and duration, and nothing else about it.
package httplog

import (
	"io"
	"log/slog"
	"net/http"
	"time"
)

// New writes JSON lines without a time, as an entry's time of day could be matched to a person.
func New(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{ReplaceAttr: dropTime}))
}

func dropTime(groups []string, attribute slog.Attr) slog.Attr {
	if len(groups) == 0 && attribute.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return attribute
}

// Handler logs each request next serves that fails, with a status of 400 or above. next must be, or pass the request unchanged to, the http.ServeMux that sets its pattern.
func Handler(logger *slog.Logger, now func() time.Time, next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		started := now()
		recorder := &statusRecorder{ResponseWriter: response, status: http.StatusOK}

		next.ServeHTTP(recorder, request)

		if recorder.status < http.StatusBadRequest {
			return
		}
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
