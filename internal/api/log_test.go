package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/recordtest"
)

func TestLogCarriesTheRoutePatternStatusAndDurationOnly(t *testing.T) {
	f := newFixture(t)
	token := f.device(t)
	speaker, recording := f.givenSpeaker(t, token)
	f.putSpeaker(t, "", speaker)
	f.do(t, request{method: http.MethodGet, path: "/v1/nowhere/" + speaker.Speaker, token: token})
	f.putSpeaker(t, token, recordtest.Withdrawal(speaker))

	lines := strings.Split(strings.TrimSpace(f.log.String()), "\n")

	if len(lines) != 5 {
		t.Fatalf("%d log lines, want one per request:\n%s", len(lines), f.log.String())
	}
	for _, secret := range []string{speaker.Speaker, recording.ID, token, "192.0.2.1", "/v1/speakers/spk", "/v1/nowhere"} {
		if strings.Contains(f.log.String(), secret) {
			t.Errorf("log contains %q:\n%s", secret, f.log.String())
		}
	}
	var routes []string
	for _, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		keys := make([]string, 0, len(entry))
		for key := range entry {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"duration_ms", "level", "msg", "route", "status", "time"}) {
			t.Errorf("keys = %v, want route, status and duration_ms besides slog's own", keys)
		}
		routes = append(routes, entry["route"].(string))
	}
	want := []string{"PUT /v1/speakers/{speaker}", "PUT /v1/recordings/{id}", "PUT /v1/speakers/{speaker}", "unmatched", "PUT /v1/speakers/{speaker}"}
	if !slices.Equal(routes, want) {
		t.Errorf("routes = %v, want %v", routes, want)
	}
}
