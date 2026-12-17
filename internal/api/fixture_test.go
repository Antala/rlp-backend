package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/httplog"
	"github.com/Antala/rlp-backend/internal/packstore"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

var start = time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

type clock struct {
	mutex sync.Mutex
	now   time.Time
}

func (c *clock) Now() time.Time {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.now
}

func (c *clock) Advance(duration time.Duration) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.now = c.now.Add(duration)
}

type fixture struct {
	rows   *store.Store
	blobs  *blob.FS
	clock  *clock
	log    *bytes.Buffer
	packs  *packstore.Store
	server *Server
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	directory := t.TempDir()
	rows, err := store.Open(context.Background(), filepath.Join(directory, "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })

	packs, _, err := packstore.Open(filepath.Join(directory, "pack"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{rows: rows, blobs: blob.NewFS(filepath.Join(directory, "blobs")), clock: &clock{now: start}, log: &bytes.Buffer{}, packs: packs}
	f.server = New(Config{
		Rows:   rows,
		Blobs:  f.blobs,
		Packs:  packs,
		Logger: httplog.New(f.log),
		Now:    f.clock.Now,
	})
	return f
}

// device enrols a device directly in the store and returns its token.
func (f *fixture) device(t *testing.T) string {
	t.Helper()
	token := credential.NewDeviceToken()
	if _, err := f.rows.CreateDevice(context.Background(), "Phone", credential.Hash(token), start); err != nil {
		t.Fatal(err)
	}
	return token
}

func (f *fixture) enrolment(t *testing.T) string {
	t.Helper()
	code := credential.NewEnrolmentCode()
	if err := f.rows.CreateEnrolment(context.Background(), "Phone", credential.Hash(code), start.Add(time.Hour), store.Audit{Action: "device-enrol", Target: "Phone", Day: start}); err != nil {
		t.Fatal(err)
	}
	return code
}

type request struct {
	method      string
	path        string
	token       string
	contentType string
	headers     map[string]string
	body        []byte
}

func (f *fixture) do(t *testing.T, r request) *httptest.ResponseRecorder {
	t.Helper()
	httpRequest := httptest.NewRequest(r.method, r.path, bytes.NewReader(r.body))
	if r.token != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+r.token)
	}
	if r.contentType != "" {
		httpRequest.Header.Set("Content-Type", r.contentType)
	}
	for name, value := range r.headers {
		httpRequest.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	f.server.ServeHTTP(response, httpRequest)
	return response
}

func (f *fixture) putJSON(t *testing.T, token, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return f.do(t, request{method: http.MethodPut, path: path, token: token, contentType: "application/json", body: encoded})
}

func (f *fixture) putSpeaker(t *testing.T, token string, speaker record.Speaker) *httptest.ResponseRecorder {
	t.Helper()
	return f.putJSON(t, token, "/v1/speakers/"+speaker.Speaker, speaker)
}

func (f *fixture) putRecording(t *testing.T, token string, recording record.Recording) *httptest.ResponseRecorder {
	t.Helper()
	return f.putJSON(t, token, "/v1/recordings/"+recording.ID, recording)
}

func (f *fixture) putValidation(t *testing.T, token string, validation record.Validation) *httptest.ResponseRecorder {
	t.Helper()
	return f.putJSON(t, token, "/v1/validations/"+validation.Recording+"/"+validation.Validator, validation)
}

// givenSpeaker stores a speaker with one recording, owned by token's device.
func (f *fixture) givenSpeaker(t *testing.T, token string) (record.Speaker, record.Recording) {
	t.Helper()
	speaker := recordtest.Speaker()
	recording := recordtest.Recording(speaker.Speaker)
	expectResult(t, f.putSpeaker(t, token, speaker), "stored")
	expectResult(t, f.putRecording(t, token, recording), "stored")
	return speaker, recording
}

func decode(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not a JSON object: %v", response.Body.String(), err)
	}
	return body
}

func expectStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body %s", response.Code, status, response.Body.String())
	}
}

func expectResult(t *testing.T, response *httptest.ResponseRecorder, result string) {
	t.Helper()
	expectStatus(t, response, http.StatusOK)
	if got := decode(t, response)["result"]; got != result {
		t.Fatalf("result = %v, want %s", got, result)
	}
}

// expectError checks the status and the contract's error shape: a code, a message and, on 422 only, a field.
func expectError(t *testing.T, response *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	expectStatus(t, response, status)
	if contentType := response.Header().Get("Content-Type"); contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}
	body := decode(t, response)
	if body["error"] != code {
		t.Errorf("error = %v, want %s", body["error"], code)
	}
	if message, _ := body["message"].(string); message == "" {
		t.Error("no message")
	}
	gotField, hasField := body["field"]
	if field == "" && hasField {
		t.Errorf("field = %v, want none", gotField)
	}
	if field != "" && gotField != field {
		t.Errorf("field = %v, want %s", gotField, field)
	}
	for key := range body {
		if key != "error" && key != "message" && key != "field" {
			t.Errorf("unexpected key %q", key)
		}
	}
}

func readAll(t *testing.T, reader io.Reader) []byte {
	t.Helper()
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return content
}
