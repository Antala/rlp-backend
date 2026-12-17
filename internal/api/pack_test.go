package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/packtest"
)

func expectNotFound(t *testing.T, f *fixture, path string) {
	t.Helper()
	response := f.do(t, request{method: http.MethodGet, path: path})
	if response.Code != http.StatusNotFound {
		t.Fatalf("GET %s: status %d, want 404", path, response.Code)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error != "not_found" {
		t.Errorf("GET %s: body %s, want not_found", path, response.Body.String())
	}
}

func (f *fixture) publish(t *testing.T, pack packtest.Pack) {
	t.Helper()
	if _, err := f.packs.Publish(pack.Directory(t)); err != nil {
		t.Fatal(err)
	}
}

func TestPackIsNotFoundBeforeOneIsPublished(t *testing.T) {
	f := newFixture(t)

	expectNotFound(t, f, "/v1/pack/pack.json")
}

func TestPackServesTheManifestAndListedFilesWithoutAToken(t *testing.T) {
	f := newFixture(t)
	pack := packtest.Valid()
	f.publish(t, pack)

	manifest := f.do(t, request{method: http.MethodGet, path: "/v1/pack/pack.json"})
	picture := f.do(t, request{method: http.MethodGet, path: "/v1/pack/pictures/door.jpg"})

	if manifest.Code != http.StatusOK || manifest.Body.String() != string(pack.JSON(t)) {
		t.Errorf("pack.json: status %d, body %q", manifest.Code, manifest.Body.String())
	}
	if got := manifest.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("pack.json Cache-Control = %q, want no-cache", got)
	}
	if got := manifest.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("pack.json Content-Type = %q", got)
	}
	if picture.Code != http.StatusOK || picture.Body.String() != string(pack.Files["pictures/door.jpg"]) {
		t.Errorf("door.jpg: status %d, body %q", picture.Code, picture.Body.String())
	}
	if manifest.Header().Get("RLP-Restore-Number") != "" {
		t.Error("the pack answer carries the restore number")
	}
}

func TestPackRefusesAnUnlistedOrEscapingPath(t *testing.T) {
	f := newFixture(t)
	f.publish(t, packtest.Valid())

	for _, path := range []string{"/v1/pack/pictures/other.jpg", "/v1/pack/", "/v1/pack", "/v1/pack/fonts/%2E%2E/pack.json", "/v1/pack/PACK.JSON"} {
		expectNotFound(t, f, path)
	}
	if response := f.do(t, request{method: http.MethodGet, path: "/v1/pack/../rlp.sqlite"}); response.Code == http.StatusOK {
		t.Errorf("../rlp.sqlite: status %d", response.Code)
	}
}

func TestPackLogsANotFoundByRouteOnly(t *testing.T) {
	f := newFixture(t)

	f.do(t, request{method: http.MethodGet, path: "/v1/pack/pictures/made-up-secret.jpg"})

	if !strings.Contains(f.log.String(), `"route":"GET /v1/pack/{path...}"`) || strings.Contains(f.log.String(), "made-up-secret") {
		t.Errorf("log:\n%s", f.log.String())
	}
}
