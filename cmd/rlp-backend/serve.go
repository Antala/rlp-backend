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
	"path/filepath"
	"sync"
	"time"

	"github.com/Antala/rlp-backend/internal/admin"
	"github.com/Antala/rlp-backend/internal/api"
	"github.com/Antala/rlp-backend/internal/backup"
	"github.com/Antala/rlp-backend/internal/httplog"
	"github.com/Antala/rlp-backend/internal/packstore"
	"github.com/Antala/rlp-backend/internal/reconcile"
	"github.com/Antala/rlp-backend/internal/store"
)

// serve runs the device API and the dashboard until ctx ends, reconciling the blob store, deleting expired join codes and emptying the database's log at the start and every hour, and backing up the database at the start and every day.
// The dashboard listens on its own address, so an operator can keep it off the public internet, unless both addresses are the same.
func serve(ctx context.Context, arguments []string, getenv func(string) string, logOutput io.Writer) error {
	if err := parseFlags(flag.NewFlagSet("serve", flag.ContinueOnError), arguments); err != nil {
		return err
	}
	address := getenv("RLP_LISTEN")
	if address == "" {
		address = "localhost:8080"
	}
	adminAddress := adminListenAddress(getenv)
	dashboard, err := dashboardURL(getenv)
	if err != nil {
		return err
	}
	publicURL, err := required(getenv, "RLP_PUBLIC_URL")
	if err != nil {
		return err
	}
	directory, err := dataDirectory(getenv)
	if err != nil {
		return err
	}
	rows, blobs, release, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer release()

	if err := backup.RemoveInterrupted(databasePath(directory)); err != nil {
		return err
	}

	logger := httplog.New(logOutput)
	// Replay before serving, so that a database restored from backup never serves a speaker who has since withdrawn.
	replayed, err := reconcile.ReplayWithdrawals(ctx, rows, blobs, time.Now().UTC())
	if err != nil {
		return err
	}
	if replayed > 0 {
		logger.Info("replayed withdrawals", "count", replayed)
	}
	if err := rows.DeleteExpiredEnrolments(ctx, time.Now()); err != nil {
		return err
	}
	if err := rows.ClearFreeSpace(ctx); err != nil {
		return err
	}
	packs, problems, err := packstore.Open(filepath.Join(directory, "pack"))
	if err != nil {
		return err
	}
	// The problems name files in the pack, so the log carries only their number.
	if len(problems) > 0 {
		logger.Error("the published language pack fails its check and is not served; upload it again", "problems", len(problems))
	}
	deviceAPI := api.New(api.Config{Rows: rows, Blobs: blobs, Packs: packs, Logger: logger, Now: time.Now})
	dashboardHandler, err := admin.New(admin.Config{
		Rows:              rows,
		Logger:            logger,
		Now:               time.Now,
		URL:               dashboard,
		PublicURL:         publicURL,
		FinishWithdrawals: deviceAPI.FinishWithdrawals,
		Packs:             packs,
	})
	if err != nil {
		return err
	}
	// Stop the background work and wait for it before the database closes.
	ctx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer cancel()
	background.Go(func() { reconcileHourly(ctx, deviceAPI, logger) })
	background.Go(func() { backUpDaily(ctx, rows, blobs, directory, logger) })
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	background.Go(func() { deleteExpiredEnrolmentsOnTick(ctx, rows, hourly.C, logger) })
	emptying := time.NewTicker(time.Hour)
	defer emptying.Stop()
	background.Go(func() { emptyLogOnTick(ctx, rows, emptying.C, logger) })

	handlers := map[string]http.Handler{address: deviceAPI, adminAddress: dashboardHandler}
	if address == adminAddress {
		both := http.NewServeMux()
		both.Handle("/admin/", dashboardHandler)
		both.Handle("/", deviceAPI)
		handlers = map[string]http.Handler{address: both}
	}
	listeners := map[string]net.Listener{}
	for listenAddress := range handlers {
		listener, err := net.Listen("tcp", listenAddress)
		if err != nil {
			closeAll(listeners)
			return err
		}
		listeners[listenAddress] = listener
	}

	logger.Info("serving")
	return serveAll(ctx, handlers, listeners)
}

func closeAll(listeners map[string]net.Listener) {
	for _, listener := range listeners {
		listener.Close()
	}
}

// serveAll serves each handler on its listener until ctx ends or one fails, then shuts every server down.
func serveAll(ctx context.Context, handlers map[string]http.Handler, listeners map[string]net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failures := make(chan error, len(listeners))
	var running sync.WaitGroup
	for listenAddress, listener := range listeners {
		server := newServer(handlers[listenAddress])
		running.Go(func() {
			err := server.Serve(listener)
			if !errors.Is(err, http.ErrServerClosed) {
				failures <- err
				cancel()
			}
		})
		running.Go(func() {
			<-ctx.Done()
			shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			server.Shutdown(shutdown)
		})
	}
	running.Wait()
	close(failures)
	return <-failures
}

func newServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		// net/http's own messages name the client's address, so they are dropped.
		ErrorLog: log.New(io.Discard, "", 0),
	}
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

// emptyLogOnTick empties the database's log on each tick, so that rows a withdrawal deleted while a reader held the log leave it within the hour.
func emptyLogOnTick(ctx context.Context, rows *store.Store, ticks <-chan time.Time, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, open := <-ticks:
			if !open {
				return
			}
		}
		if err := rows.EmptyLog(ctx); err != nil && ctx.Err() == nil {
			logger.Error("emptying the database log failed")
		}
	}
}
