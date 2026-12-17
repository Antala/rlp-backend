package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

func (f *fixture) postJSON(t *testing.T, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	if body == nil {
		body = []byte("{}")
	}
	return f.do(t, request{method: http.MethodPost, path: path, json: body})
}

// register accepts an invitation with a new passkey and returns the passkey and the session cookie.
func (f *fixture) register(t *testing.T, invite string) (*authenticator, string) {
	t.Helper()
	passkey := newAuthenticator(t, origin, "localhost")
	options := f.postJSON(t, "/admin/invite/"+invite+"/begin", nil)
	expectStatus(t, options, http.StatusOK)

	finished := f.postJSON(t, "/admin/invite/"+invite+"/finish", passkey.create(t, options.Body.Bytes()))

	expectStatus(t, finished, http.StatusOK)
	expectLocation(t, finished, "/admin/")
	return passkey, sessionFrom(t, finished)
}

func (f *fixture) signInWith(t *testing.T, passkey *authenticator) *httptest.ResponseRecorder {
	t.Helper()
	options := f.postJSON(t, "/admin/sign-in/begin", nil)
	expectStatus(t, options, http.StatusOK)
	return f.postJSON(t, "/admin/sign-in/finish", passkey.get(t, options.Body.Bytes()))
}

func expectLocation(t *testing.T, response *httptest.ResponseRecorder, location string) {
	t.Helper()
	var body struct {
		Location string `json:"location"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Location != location {
		t.Fatalf("body %s, want location %s", response.Body.String(), location)
	}
}

func TestAuthInvitePageNamesTheInviteeAndLoadsOnlyTheScript(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)

	response := f.get(t, "/admin/invite/"+invite, "")

	expectStatus(t, response, http.StatusOK)
	body := response.Body.String()
	if !strings.Contains(body, "Made-up Admin") || !strings.Contains(body, `<script src="/admin/static/passkey.js"`) {
		t.Errorf("page does not name the invitee or load the script:\n%s", body)
	}
}

func TestAuthInviteRegistersAPasskeyAndSignsIn(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)

	_, session := f.register(t, invite)

	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)
}

func TestAuthInviteIsSingleUse(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)
	f.register(t, invite)

	expectStatus(t, f.get(t, "/admin/invite/"+invite, ""), http.StatusNotFound)
	expectStatus(t, f.postJSON(t, "/admin/invite/"+invite+"/begin", nil), http.StatusNotFound)
}

func TestAuthInviteExpiresAfterTheNextDay(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)
	options := f.postJSON(t, "/admin/invite/"+invite+"/begin", nil)
	f.clock.Advance(39 * time.Hour)

	passkey := newAuthenticator(t, origin, "localhost")
	response := f.postJSON(t, "/admin/invite/"+invite+"/finish", passkey.create(t, options.Body.Bytes()))

	expectStatus(t, response, http.StatusNotFound)
}

func TestAuthInviteRefusesAPasskeyForAnotherOrigin(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)
	options := f.postJSON(t, "/admin/invite/"+invite+"/begin", nil)

	passkey := newAuthenticator(t, "http://localhost:9999", "localhost")
	response := f.postJSON(t, "/admin/invite/"+invite+"/finish", passkey.create(t, options.Body.Bytes()))

	expectStatus(t, response, http.StatusUnauthorized)
}

func TestAuthSignInWithAPasskey(t *testing.T) {
	f := newFixture(t)
	passkey, _ := f.register(t, f.invite(t, RoleOperator))

	response := f.signInWith(t, passkey)

	expectStatus(t, response, http.StatusOK)
	expectLocation(t, response, "/admin/")
	expectStatus(t, f.get(t, "/admin/", sessionFrom(t, response)), http.StatusOK)
}

func TestAuthSignInRefusesAnUnknownPasskey(t *testing.T) {
	f := newFixture(t)
	passkey, _ := f.register(t, f.invite(t, RoleOperator))
	stranger := newAuthenticator(t, origin, "localhost")
	stranger.userHandle = passkey.userHandle

	expectStatus(t, f.signInWith(t, stranger), http.StatusUnauthorized)
}

func TestAuthSignInRefusesAReplayedChallenge(t *testing.T) {
	f := newFixture(t)
	passkey, _ := f.register(t, f.invite(t, RoleOperator))
	options := f.postJSON(t, "/admin/sign-in/begin", nil)
	answer := passkey.get(t, options.Body.Bytes())
	expectStatus(t, f.postJSON(t, "/admin/sign-in/finish", answer), http.StatusOK)

	expectStatus(t, f.postJSON(t, "/admin/sign-in/finish", answer), http.StatusUnauthorized)
}

func TestAuthSignInChallengeExpiresAfterFiveMinutes(t *testing.T) {
	f := newFixture(t)
	passkey, _ := f.register(t, f.invite(t, RoleOperator))
	options := f.postJSON(t, "/admin/sign-in/begin", nil)
	f.clock.Advance(5 * time.Minute)

	expectStatus(t, f.postJSON(t, "/admin/sign-in/finish", passkey.get(t, options.Body.Bytes())), http.StatusUnauthorized)
}

func TestAuthPagesWithoutASessionGoToSignIn(t *testing.T) {
	f := newFixture(t)

	expectRedirect(t, f.get(t, "/admin/", ""), "/admin/sign-in")
	expectRedirect(t, f.get(t, "/admin/", "rlps_unknown"), "/admin/sign-in")
	expectStatus(t, f.get(t, "/admin/sign-in", ""), http.StatusOK)
}

func TestAuthSessionEndsAfterEightIdleHours(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)
	f.clock.Advance(7 * time.Hour)
	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)
	f.clock.Advance(7 * time.Hour)
	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)

	f.clock.Advance(8 * time.Hour)

	expectRedirect(t, f.get(t, "/admin/", session), "/admin/sign-in")
}

func TestAuthSignOutEndsTheSession(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)

	response := f.post(t, "/admin/sign-out", session, nil)

	expectRedirect(t, response, "/admin/sign-in")
	expectRedirect(t, f.get(t, "/admin/", session), "/admin/sign-in")
}

func TestAuthSignInAndSignOutAreAudited(t *testing.T) {
	f := newFixture(t)
	passkey, _ := f.register(t, f.invite(t, RoleOperator))
	session := sessionFrom(t, f.signInWith(t, passkey))
	f.post(t, "/admin/sign-out", session, nil)

	entries, err := f.rows.AuditLog(t.Context(), 10)

	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, entry := range entries {
		actions = append(actions, entry.Action)
	}
	if strings.Join(actions, ",") != "sign-out,sign-in,passkey-registered,admin-invite" {
		t.Errorf("actions = %v", actions)
	}
}

func TestAuthChallengeIsAnsweredOnce(t *testing.T) {
	held := newCeremonies()
	if err := held.add(ceremony{session: webauthn.SessionData{Challenge: "challenge"}, expires: start.Add(ceremonyLifetime)}, start); err != nil {
		t.Fatal(err)
	}

	if _, found := held.take("challenge", start); !found {
		t.Fatal("the challenge was not found")
	}
	if _, found := held.take("challenge", start); found {
		t.Error("the challenge was found again")
	}
}

func TestAuthCeremoniesInProgressAreBounded(t *testing.T) {
	held := newCeremonies()
	for index := range ceremonyLimit {
		if err := held.add(ceremony{session: webauthn.SessionData{Challenge: strconv.Itoa(index)}, expires: start.Add(ceremonyLifetime)}, start); err != nil {
			t.Fatal(err)
		}
	}

	if err := held.add(ceremony{session: webauthn.SessionData{Challenge: "one more"}, expires: start.Add(ceremonyLifetime)}, start); err != errBusy {
		t.Errorf("error = %v, want busy", err)
	}
	if err := held.add(ceremony{session: webauthn.SessionData{Challenge: "later"}, expires: start.Add(2 * ceremonyLifetime)}, start.Add(ceremonyLifetime)); err != nil {
		t.Errorf("after the others expired: %v, want room", err)
	}
}

func TestAuthInviteRefusesAPasskeyMadeForAnotherInvite(t *testing.T) {
	f := newFixture(t)
	first := f.invite(t, RoleGuardian)
	second := f.invite(t, RolePrivacyOfficer)
	options := f.postJSON(t, "/admin/invite/"+first+"/begin", nil)

	passkey := newAuthenticator(t, origin, "localhost")
	response := f.postJSON(t, "/admin/invite/"+second+"/finish", passkey.create(t, options.Body.Bytes()))

	expectStatus(t, response, http.StatusUnauthorized)
}

func TestAuthRevokedInviteIsRefusedAtEveryStep(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)
	options := f.postJSON(t, "/admin/invite/"+invite+"/begin", nil)
	expectStatus(t, options, http.StatusOK)
	invites, err := f.rows.OpenInvites(context.Background(), f.clock.Now())
	if err != nil || len(invites) != 1 {
		t.Fatalf("invites = %+v (%v), want one", invites, err)
	}

	if _, err := RevokeInvite(context.Background(), f.rows, invites[0].ID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	expectStatus(t, f.get(t, "/admin/invite/"+invite, ""), http.StatusNotFound)
	expectStatus(t, f.postJSON(t, "/admin/invite/"+invite+"/begin", nil), http.StatusNotFound)
	passkey := newAuthenticator(t, origin, "localhost")
	expectStatus(t, f.postJSON(t, "/admin/invite/"+invite+"/finish", passkey.create(t, options.Body.Bytes())), http.StatusNotFound)
}

func TestAuthSessionEndsWhenTheServerRestarts(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)
	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)

	f.restart(t)

	expectRedirect(t, f.get(t, "/admin/", session), "/admin/sign-in")
}

func TestAuthInviteWorksUntilTheEndOfTheNextDay(t *testing.T) {
	f := newFixture(t)
	invite := f.invite(t, RoleOperator)
	f.clock.Advance(38*time.Hour + 29*time.Minute)
	expectStatus(t, f.get(t, "/admin/invite/"+invite, ""), http.StatusOK)

	f.clock.Advance(time.Minute)

	expectStatus(t, f.get(t, "/admin/invite/"+invite, ""), http.StatusNotFound)
}

func TestAuthRestartDeletesEverySession(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)

	f.restart(t)

	_, err := f.rows.Session(t.Context(), credential.Hash(session))
	if !errors.Is(err, store.ErrUnauthorised) {
		t.Errorf("session after a restart: %v, want it deleted", err)
	}
}

func TestAuthSignOutThatCannotBeAuditedKeepsTheSession(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)
	f.failAuditEntries(t)

	expectStatus(t, f.post(t, "/admin/sign-out", session, nil), http.StatusInternalServerError)
	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)
}
