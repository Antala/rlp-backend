package httplog

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewLoggerWritesNoTime(t *testing.T) {
	var output bytes.Buffer

	New(&output).Info("made-up event", "count", 1)

	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if _, found := entry["time"]; found {
		t.Errorf("entry has a time: %s", output.String())
	}
}

func TestHandlerLogsOnlyFailedRequests(t *testing.T) {
	var output bytes.Buffer
	routes := http.NewServeMux()
	routes.HandleFunc("GET /ok", func(http.ResponseWriter, *http.Request) {})
	routes.HandleFunc("GET /moved", func(response http.ResponseWriter, request *http.Request) {
		http.Redirect(response, request, "/ok", http.StatusSeeOther)
	})
	routes.HandleFunc("GET /refused", func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusUnauthorized)
	})
	routes.HandleFunc("GET /broken", func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusInternalServerError)
	})
	handler := Handler(New(&output), time.Now, routes)

	for _, path := range []string{"/ok", "/moved", "/refused", "/broken"} {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	var routesLogged []string
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		routesLogged = append(routesLogged, entry["route"].(string))
	}
	if want := []string{"GET /refused", "GET /broken"}; !slices.Equal(routesLogged, want) {
		t.Errorf("logged %v, want %v", routesLogged, want)
	}
}
