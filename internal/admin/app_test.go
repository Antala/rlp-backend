package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Antala/rlp-backend/internal/api"
	"github.com/Antala/rlp-backend/internal/enrolment"
	"github.com/Antala/rlp-backend/internal/httplog"
	"github.com/Antala/rlp-backend/internal/pack"
	"github.com/Antala/rlp-backend/internal/packtest"
	"github.com/Antala/rlp-backend/internal/store"
)

// TestServesAppPack runs only from make test-app, which sets RLP_APP to an rlp-app checkout and RLP_DOCS, if given,
// to an rlp-docs checkout. It publishes Karenni, and the starter pack, through the upload form and has the app install
// each from the device API, then has the app join the server that serves Karenni with a join code from it.
func TestServesAppPack(t *testing.T) {
	app := os.Getenv("RLP_APP")
	if app == "" {
		t.Skip("RLP_APP is not set; run make test-app")
	}
	karenni, f := servedPack(t, filepath.Join(app, "packs", "karenni"))
	defines := []string{
		"--dart-define=RLP_PACK_URL=" + karenni + "/v1/pack/pack.json",
		"--dart-define=RLP_JOIN_CODE=" + joinCode(t, f, karenni),
	}
	if docs := os.Getenv("RLP_DOCS"); docs != "" {
		starter, _ := servedPack(t, filepath.Join(docs, "templates", "language-pack-starter"))
		defines = append(defines, "--dart-define=RLP_STARTER_PACK_URL="+starter+"/v1/pack/pack.json")
	}

	command := exec.Command("flutter", append([]string{"test", "test/services/pack_from_backend_test.dart"}, defines...)...)
	command.Dir = app
	output, err := command.CombinedOutput()
	t.Logf("flutter test:\n%s", output)
	if err != nil {
		t.Fatalf("flutter test: %v", err)
	}
	devices, err := f.rows.Devices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 {
		t.Errorf("%d devices enrolled, want the app's 1", len(devices))
	}
}

// joinCode issues an enrolment code for the server at base as the dashboard's enrol does, and returns the text its QR
// code holds.
func joinCode(t *testing.T, f *fixture, base string) string {
	t.Helper()
	operator := f.adminOf(t, f.signIn(t, RoleOperator))
	enrolled := store.Audit{Admin: operator.ID, Action: "device-enrol", Target: "Made-up phone", Day: f.clock.Now().UTC()}
	text, err := enrolment.New(t.Context(), f.rows, "Made-up phone", base, f.clock.Now(), enrolled)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// servedPack zips pack.json and the files it lists from source, checks the zip, publishes it through the dashboard's
// upload form, and serves the device API on 127.0.0.1. It checks that the API gives back each file unchanged, with
// no token, and returns the API's base URL and the fixture behind it.
func servedPack(t *testing.T, source string) (string, *fixture) {
	t.Helper()
	entries := listedFiles(t, source)
	archive := packtest.Zip(t, entries)
	checkZip(t, archive)

	f := newFixture(t)
	expectRedirect(t, f.upload(t, f.signIn(t, RolePrivacyOfficer), archive), "/admin/pack")
	server := httptest.NewServer(api.New(api.Config{Rows: f.rows, Packs: f.packs, Logger: httplog.New(io.Discard), Now: f.clock.Now}))
	t.Cleanup(server.Close)

	for path, content := range entries {
		response, err := http.Get(server.URL + "/v1/pack/" + path)
		if err != nil {
			t.Fatal(err)
		}
		served, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != http.StatusOK || !bytes.Equal(served, content) {
			t.Errorf("%s: status %d, %d bytes served of %d", path, response.StatusCode, len(served), len(content))
		}
	}
	return server.URL, f
}

// listedFiles reads pack.json and each file it lists, by path, leaving out anything else in the directory.
func listedFiles(t *testing.T, source string) map[string][]byte {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join(source, pack.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal(manifest, &listing); err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	entries := map[string][]byte{pack.ManifestName: manifest}
	for _, file := range listing.Files {
		content, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(file.Path)))
		if err != nil {
			t.Fatal(err)
		}
		entries[file.Path] = content
	}
	return entries
}

func checkZip(t *testing.T, archive []byte) {
	t.Helper()
	directory := t.TempDir()
	if err := pack.Unzip(bytes.NewReader(archive), int64(len(archive)), directory); err != nil {
		t.Fatal(err)
	}
	checked, problems := pack.Check(os.DirFS(directory))
	for _, problem := range problems {
		t.Errorf("pack check: %s", problem)
	}
	if len(problems) > 0 {
		t.FailNow()
	}
	t.Logf("pack check: ok %s %s, %d files", checked.ID, checked.Version, len(checked.Files))
}
