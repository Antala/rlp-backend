// Package api serves the device API in docs/api.md.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/reconcile"
	"github.com/Antala/rlp-backend/internal/store"
)

type Config struct {
	Rows   *store.Store
	Blobs  blob.Store
	Logger *slog.Logger
	Now    func() time.Time
}

type Server struct {
	rows   *store.Store
	blobs  blob.Store
	logger *slog.Logger
	now    func() time.Time
	routes *http.ServeMux

	redemptions *rate.Limiter

	limitersMutex sync.Mutex
	limiters      map[store.DeviceID]*rate.Limiter

	// blobMutex keeps an audio upload's write and its row update apart from a reconcile pass.
	blobMutex sync.Mutex
}

func New(config Config) *Server {
	server := &Server{
		rows:        config.Rows,
		blobs:       config.Blobs,
		logger:      config.Logger,
		now:         config.Now,
		routes:      http.NewServeMux(),
		redemptions: rate.NewLimiter(rate.Every(6*time.Second), 10),
		limiters:    map[store.DeviceID]*rate.Limiter{},
	}
	server.routes.HandleFunc("POST /v1/enrolments/redeem", server.redeem)
	server.routes.HandleFunc("GET /v1/device", server.authenticated(server.checkDevice))
	server.routes.HandleFunc("DELETE /v1/device", server.authenticated(server.leave))
	server.routes.HandleFunc("PUT /v1/speakers/{speaker}", server.authenticated(server.putSpeaker))
	server.routes.HandleFunc("PUT /v1/recordings/{id}", server.authenticated(server.putRecording))
	server.routes.HandleFunc("PUT /v1/validations/{recording}/{validator}", server.authenticated(server.putValidation))
	server.routes.HandleFunc("PUT /v1/recordings/{id}/audio", server.authenticated(server.putRecordingAudio))
	server.routes.HandleFunc("PUT /v1/speakers/{speaker}/consent-audio", server.authenticated(server.putConsentAudio))
	server.routes.HandleFunc("/", func(response http.ResponseWriter, request *http.Request) {
		writeError(response, http.StatusNotFound, "not_found", "There is no such endpoint.", "")
	})
	return server
}

// ServeHTTP logs the route pattern, status and duration of each request, and nothing else about it.
func (server *Server) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	started := server.now()
	recorder := &statusRecorder{ResponseWriter: response, status: http.StatusOK}

	server.routes.ServeHTTP(recorder, request)

	route := request.Pattern
	if route == "" || route == "/" {
		route = "unmatched"
	}
	server.logger.Info("request",
		"route", route,
		"status", recorder.status,
		"duration_ms", server.now().Sub(started).Milliseconds(),
	)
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

// Reconcile makes the blob store match the rows. Each pass is safe to repeat.
func (server *Server) Reconcile(ctx context.Context) error {
	server.blobMutex.Lock()
	defer server.blobMutex.Unlock()
	return reconcile.Run(ctx, server.rows, server.blobs)
}

// finishWithdrawals deletes withdrawn audio and marks the withdrawals. A failure leaves the queue for the next pass.
func (server *Server) finishWithdrawals(ctx context.Context) {
	server.blobMutex.Lock()
	defer server.blobMutex.Unlock()
	if err := reconcile.DeleteQueued(ctx, server.rows, server.blobs); err != nil {
		return
	}
	reconcile.MarkWithdrawals(ctx, server.rows, server.blobs)
}

func (server *Server) today() time.Time {
	return server.now().UTC()
}
