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
	"github.com/Antala/rlp-backend/internal/httplog"
	"github.com/Antala/rlp-backend/internal/packstore"
	"github.com/Antala/rlp-backend/internal/reconcile"
	"github.com/Antala/rlp-backend/internal/store"
)

type Config struct {
	Rows   *store.Store
	Blobs  blob.Store
	Packs  *packstore.Store
	Logger *slog.Logger
	Now    func() time.Time
}

type Server struct {
	rows    *store.Store
	blobs   blob.Store
	packs   *packstore.Store
	logger  *slog.Logger
	now     func() time.Time
	routes  *http.ServeMux
	handler http.Handler

	redemptions           *rate.Limiter
	failedAuthentications *rate.Limiter

	limitersMutex sync.Mutex
	limiters      map[store.DeviceID]*rate.Limiter

	// blobMutex keeps an audio upload's write and its row update apart from a reconcile pass.
	blobMutex sync.Mutex
}

func New(config Config) *Server {
	server := &Server{
		rows:                  config.Rows,
		blobs:                 config.Blobs,
		packs:                 config.Packs,
		logger:                config.Logger,
		now:                   config.Now,
		routes:                http.NewServeMux(),
		redemptions:           rate.NewLimiter(rate.Every(6*time.Second), 10),
		failedAuthentications: rate.NewLimiter(rate.Every(6*time.Second), 10),
		limiters:              map[store.DeviceID]*rate.Limiter{},
	}
	server.routes.HandleFunc("POST /v1/enrolments/redeem", server.redeem)
	server.routes.HandleFunc("GET /v1/device", server.authenticated(server.checkDevice))
	server.routes.HandleFunc("DELETE /v1/device", server.authenticated(server.leave))
	server.routes.HandleFunc("PUT /v1/speakers/{speaker}", server.authenticated(server.putSpeaker))
	server.routes.HandleFunc("PUT /v1/recordings/{id}", server.authenticated(server.putRecording))
	server.routes.HandleFunc("PUT /v1/validations/{recording}/{validator}", server.authenticated(server.putValidation))
	server.routes.HandleFunc("PUT /v1/recordings/{id}/audio", server.authenticated(server.putRecordingAudio))
	server.routes.HandleFunc("PUT /v1/speakers/{speaker}/consent-audio", server.authenticated(server.putConsentAudio))
	server.routes.HandleFunc("GET /v1/pack/{path...}", server.getPack)
	// Without this, the mux would redirect to /v1/pack/.
	server.routes.HandleFunc("GET /v1/pack", server.getPack)
	server.routes.HandleFunc("/", func(response http.ResponseWriter, request *http.Request) {
		writeError(response, http.StatusNotFound, "not_found", "There is no such endpoint.", "")
	})
	server.handler = httplog.Handler(server.logger, server.now, server.routes)
	return server
}

// ServeHTTP logs the route pattern, status and duration of each failed request, and nothing else about it.
func (server *Server) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	server.handler.ServeHTTP(response, request)
}

// Reconcile makes the blob store match the rows. Each pass is safe to repeat.
func (server *Server) Reconcile(ctx context.Context) error {
	server.blobMutex.Lock()
	defer server.blobMutex.Unlock()
	return reconcile.Run(ctx, server.rows, server.blobs)
}

// FinishWithdrawals marks the withdrawals and deletes withdrawn audio. A failure leaves the work for the next reconcile.
func (server *Server) FinishWithdrawals(ctx context.Context) {
	server.blobMutex.Lock()
	defer server.blobMutex.Unlock()
	reconcile.MarkWithdrawals(ctx, server.rows, server.blobs)
	reconcile.DeleteQueued(ctx, server.rows, server.blobs)
}

func (server *Server) today() time.Time {
	return server.now().UTC()
}
