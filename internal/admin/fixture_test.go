package admin

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/httplog"
	"github.com/Antala/rlp-backend/internal/packstore"
	"github.com/Antala/rlp-backend/internal/store"
)

var start = time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

const (
	origin = "http://localhost:8081"
	host   = "localhost:8081"
)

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
	path   string
	clock  *clock
	log    *bytes.Buffer
	packs  *packstore.Store
	server *Server

	finishedMutex sync.Mutex
	finished      int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	rows, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })

	packs, _, err := packstore.Open(filepath.Join(filepath.Dir(path), "pack"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{rows: rows, path: path, clock: &clock{now: start}, log: &bytes.Buffer{}, packs: packs}
	f.restart(t)
	return f
}

// restart replaces the server with a new one on the same database, as a restarted process would be.
func (f *fixture) restart(t *testing.T) {
	t.Helper()
	dashboardURL, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	f.server, err = New(Config{
		Rows:      f.rows,
		Logger:    httplog.New(f.log),
		Now:       f.clock.Now,
		URL:       dashboardURL,
		PublicURL: "https://rlp.example",
		Packs:     f.packs,
		FinishWithdrawals: func(context.Context) {
			f.finishedMutex.Lock()
			defer f.finishedMutex.Unlock()
			f.finished++
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

type request struct {
	method  string
	path    string
	session string
	form    url.Values
	json    []byte
	headers map[string]string
}

// do sends a request as a browser on the dashboard's own origin would, unless headers say otherwise.
func (f *fixture) do(t *testing.T, r request) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	switch {
	case r.form != nil:
		body = strings.NewReader(r.form.Encode())
	case r.json != nil:
		body = bytes.NewReader(r.json)
	}
	httpRequest := httptest.NewRequest(r.method, r.path, body)
	httpRequest.Host = host
	switch {
	case r.form != nil:
		httpRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	case r.json != nil:
		httpRequest.Header.Set("Content-Type", "application/json")
	}
	if r.method != http.MethodGet {
		httpRequest.Header.Set("Origin", origin)
		httpRequest.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if r.session != "" {
		httpRequest.AddCookie(&http.Cookie{Name: sessionCookie, Value: r.session})
	}
	for name, value := range r.headers {
		httpRequest.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	f.server.ServeHTTP(response, httpRequest)
	return response
}

func (f *fixture) get(t *testing.T, path, session string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, request{method: http.MethodGet, path: path, session: session})
}

func (f *fixture) post(t *testing.T, path, session string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	if form == nil {
		form = url.Values{}
	}
	return f.do(t, request{method: http.MethodPost, path: path, session: session, form: form})
}

// invite records an invitation directly in the store and returns its token.
func (f *fixture) invite(t *testing.T, roles ...Role) string {
	t.Helper()
	token := newInviteToken()
	if err := f.rows.CreateInvite(context.Background(), "Made-up Admin", roleNames(roles), credential.Hash(token), store.Audit{Action: "admin-invite", Target: "Made-up Admin", Day: f.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	return token
}

// signIn creates an admin with roles and a session directly in the store, and returns the session's cookie value.
// The server has seen no passkey used on the session, so it is not fresh.
func (f *fixture) signIn(t *testing.T, roles ...Role) string {
	t.Helper()
	invite := f.invite(t, roles...)
	handle := newInviteToken()
	admin, err := f.rows.AcceptInvite(context.Background(), credential.Hash(invite), []byte(handle), []byte(handle), []byte(`{}`), f.clock.Now(), f.server.registration)
	if err != nil {
		t.Fatal(err)
	}
	session := newSessionToken()
	if err := f.rows.CreateSession(context.Background(), credential.Hash(session), admin); err != nil {
		t.Fatal(err)
	}
	f.server.activity.start(credential.Hash(session), f.clock.Now())
	return session
}

func expectStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body %s", response.Code, status, response.Body.String())
	}
}

func expectRedirect(t *testing.T, response *httptest.ResponseRecorder, location string) {
	t.Helper()
	expectStatus(t, response, http.StatusSeeOther)
	if got := response.Header().Get("Location"); got != location {
		t.Fatalf("Location = %q, want %q", got, location)
	}
}

// sessionFrom returns the session cookie a response sets, checking its attributes.
func sessionFrom(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name != sessionCookie {
			continue
		}
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
			t.Errorf("cookie %+v, want Secure, HttpOnly, SameSite=Strict and Path=/", cookie)
		}
		return cookie.Value
	}
	t.Fatalf("no session cookie in %v", response.Header())
	return ""
}

// failAuditEntries makes every later insert into the audit log fail.
func (f *fixture) failAuditEntries(t *testing.T) {
	t.Helper()
	database, err := sql.Open("sqlite", "file:"+f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec("CREATE TRIGGER audit_fails BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'made-up audit failure'); END"); err != nil {
		t.Fatal(err)
	}
}
