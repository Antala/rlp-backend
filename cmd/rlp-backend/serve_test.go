package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

func status(t *testing.T, url string) int {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

func TestServeServesTheDashboardOnItsOwnAddress(t *testing.T) {
	env := newEnvironment(t)
	base := startServe(t, env)
	dashboard := "http://" + env["RLP_ADMIN_LISTEN"]

	if got := status(t, dashboard+"/admin/sign-in"); got != http.StatusOK {
		t.Errorf("dashboard sign-in: status %d, want 200", got)
	}
	if got := status(t, base+"/admin/sign-in"); got != http.StatusNotFound {
		t.Errorf("sign-in on the device API's address: status %d, want 404", got)
	}
	if got := status(t, dashboard+"/v1/device"); got != http.StatusNotFound {
		t.Errorf("device API on the dashboard's address: status %d, want 404", got)
	}
}

func TestServeServesBothOnOneAddressWhenTheyMatch(t *testing.T) {
	env := newEnvironment(t)
	base := startServeOnOneAddress(t, env)

	if got := status(t, base+"/admin/sign-in"); got != http.StatusOK {
		t.Errorf("dashboard sign-in: status %d, want 200", got)
	}
	if got := status(t, base+"/v1/device"); got != http.StatusUnauthorized {
		t.Errorf("device API: status %d, want 401", got)
	}
}

func startServeOnOneAddress(t *testing.T, env environment) string {
	t.Helper()
	address := freeAddress(t)
	env["RLP_ADMIN_LISTEN"] = address
	return startServeAt(t, env, address)
}

// givenDeletedText stores a recording holding a made-up text found nowhere else, deletes it without overwriting it, and returns the text.
func givenDeletedText(t *testing.T, path string) string {
	t.Helper()
	rows, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte(recordtest.SpeakerID()), time.Now())
	if err != nil {
		rows.Close()
		t.Fatal(err)
	}
	speaker := recordtest.Speaker()
	recording := recordtest.Recording(speaker.Speaker)
	recording.Text = "made-up-" + recordtest.RecordingID()
	_, err = rows.PutSpeaker(context.Background(), device, speaker, time.Now())
	if err == nil {
		_, err = rows.PutRecording(context.Background(), device, recording)
	}
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}

	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=secure_delete(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec("DELETE FROM recordings"); err != nil {
		t.Fatal(err)
	}
	return recording.Text
}

func holds(t *testing.T, path, text string) bool {
	t.Helper()
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Contains(content, []byte(text))
}

func TestServeClearsTextDeletedBeforeItStarted(t *testing.T) {
	env := newEnvironment(t)
	path := filepath.Join(env["RLP_DATA"], "rlp.sqlite")
	text := givenDeletedText(t, path)
	if !holds(t, path, text) {
		t.Fatal("the deleted text was overwritten before serve started, so this test proves nothing")
	}

	startServe(t, env)

	for _, file := range []string{path, path + "-wal"} {
		if holds(t, file, text) {
			t.Errorf("%s holds the deleted text", filepath.Base(file))
		}
	}
}

func TestEachTickEmptiesTheLog(t *testing.T) {
	env := newEnvironment(t)
	path := filepath.Join(env["RLP_DATA"], "rlp.sqlite")
	rows, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if _, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("made-up token"), time.Now()); err != nil {
		t.Fatal(err)
	}
	ticks := make(chan time.Time, 1)
	done := make(chan struct{})
	go func() {
		emptyLogOnTick(context.Background(), rows, ticks, slog.New(slog.DiscardHandler))
		close(done)
	}()

	ticks <- time.Now()
	close(ticks)
	<-done

	info, err := os.Stat(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Errorf("log holds %d bytes, want none", info.Size())
	}
}
