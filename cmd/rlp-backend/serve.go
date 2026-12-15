package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/Antala/rlp-backend/internal/api"
)

// serve runs the device API until ctx ends, reconciling the blob store at the start and every hour.
func serve(ctx context.Context, arguments []string, getenv func(string) string, logOutput io.Writer) error {
	if err := parseFlags(flag.NewFlagSet("serve", flag.ContinueOnError), arguments); err != nil {
		return err
	}
	address := getenv("RLP_LISTEN")
	if address == "" {
		address = "localhost:8080"
	}
	rows, blobs, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	logger := slog.New(slog.NewJSONHandler(logOutput, nil))
	handler := api.New(api.Config{Rows: rows, Blobs: blobs, Logger: logger, Now: time.Now})
	go reconcileHourly(ctx, handler, logger)

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		// net/http's own messages name the client's address, so they are dropped.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()

	logger.Info("serving")
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func reconcileHourly(ctx context.Context, handler *api.Server, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		// The error may name a blob key, which holds a speaker or recording id, so only the failure is logged.
		if err := handler.Reconcile(ctx); err != nil && ctx.Err() == nil {
			logger.Error("reconcile failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
