package admin

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func (f *fixture) postJSONAs(t *testing.T, path, session string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	if body == nil {
		body = []byte("{}")
	}
	return f.do(t, request{method: http.MethodPost, path: path, session: session, json: body})
}

func nameBody(t *testing.T, name string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// addPasskey runs the ceremony that adds a new passkey named name to the signed-in admin, and returns the passkey and the finishing response.
func (f *fixture) addPasskey(t *testing.T, session, name string) (*authenticator, *httptest.ResponseRecorder) {
	t.Helper()
	options := f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, name))
	expectStatus(t, options, http.StatusOK)
	passkey := newAuthenticator(t, origin, "localhost")
	return passkey, f.postJSONAs(t, "/admin/passkeys/new/finish", session, passkey.create(t, options.Body.Bytes()))
}

// confirm proves the session again with passkey, and returns the finishing response.
func (f *fixture) confirm(t *testing.T, session string, passkey *authenticator) *httptest.ResponseRecorder {
	t.Helper()
	options := f.postJSONAs(t, "/admin/passkeys/confirm/begin", session, nil)
	expectStatus(t, options, http.StatusOK)
	return f.postJSONAs(t, "/admin/passkeys/confirm/finish", session, passkey.get(t, options.Body.Bytes()))
}

func excludedCredentials(t *testing.T, options []byte) []string {
	t.Helper()
	var decoded struct {
		PublicKey struct {
			ExcludeCredentials []struct {
				ID string `json:"id"`
			} `json:"excludeCredentials"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(options, &decoded); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, credential := range decoded.PublicKey.ExcludeCredentials {
		ids = append(ids, credential.ID)
	}
	return ids
}

func TestPasskeysFreshSessionAddsAPasskeyThatThenSignsIn(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	admin := f.adminOf(t, session)
	expectStatus(t, f.get(t, "/admin/passkeys/new", session), http.StatusOK)

	second, finished := f.addPasskey(t, session, "work laptop")

	expectStatus(t, finished, http.StatusOK)
	expectLocation(t, finished, "/admin/passkeys")
	if !slices.Equal(second.userHandle, first.userHandle) {
		t.Errorf("the new passkey's user handle differs from the admin's")
	}
	signedIn := f.signInWith(t, second)
	expectStatus(t, signedIn, http.StatusOK)
	if got := f.adminOf(t, sessionFrom(t, signedIn)).ID; got != admin.ID {
		t.Errorf("the new passkey signed in admin %d, want %d", got, admin.ID)
	}
	expectStatus(t, f.signInWith(t, first), http.StatusOK)
}

func TestPasskeysAddingExcludesTheAdminsExistingPasskeys(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	second, _ := f.addPasskey(t, session, "work laptop")

	options := f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, "phone"))

	expectStatus(t, options, http.StatusOK)
	want := []string{base64.RawURLEncoding.EncodeToString(first.credentialID), base64.RawURLEncoding.EncodeToString(second.credentialID)}
	if got := excludedCredentials(t, options.Body.Bytes()); !slices.Equal(got, want) {
		t.Errorf("excluded %v, want %v", got, want)
	}
}

func TestPasskeysPageListsTheAdminsOwnPasskeysByNameAndDay(t *testing.T) {
	f := newFixture(t)
	_, other := f.register(t, f.invite(t, RoleOperator))
	f.addPasskey(t, other, "someone else's key")
	passkey, session := f.register(t, f.invite(t, RoleGuardian))
	for range 3 {
		f.clock.Advance(7 * time.Hour)
		expectStatus(t, f.get(t, "/admin/passkeys", session), http.StatusOK)
	}
	expectStatus(t, f.confirm(t, session, passkey), http.StatusOK)
	f.addPasskey(t, session, "work laptop")

	response := f.get(t, "/admin/passkeys", session)

	expectStatus(t, response, http.StatusOK)
	body := response.Body.String()
	expectRow(t, body, "first passkey", "2026-12-15")
	expectRow(t, body, "work laptop", "2026-12-16")
	expectNotContains(t, body, "someone else", "09:30", "T09")
	if !strings.Contains(body, `href="/admin/passkeys/new"`) {
		t.Errorf("no Add a passkey link in:\n%s", body)
	}
}

func TestPasskeysStaleSessionIsSentToConfirmThenBackToThePage(t *testing.T) {
	f := newFixture(t)
	passkey, session := f.register(t, f.invite(t, RoleGuardian))
	f.clock.Advance(5 * time.Minute)

	expectRedirect(t, f.get(t, "/admin/passkeys/new", session), "/admin/passkeys/confirm")
	expectStatus(t, f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, "work laptop")), http.StatusForbidden)
	expectStatus(t, f.get(t, "/admin/passkeys/confirm", session), http.StatusOK)

	confirmed := f.confirm(t, session, passkey)

	expectStatus(t, confirmed, http.StatusOK)
	expectLocation(t, confirmed, "/admin/passkeys")
	expectStatus(t, f.get(t, "/admin/passkeys/new", session), http.StatusOK)
	_, finished := f.addPasskey(t, session, "work laptop")
	expectStatus(t, finished, http.StatusOK)
}

func TestPasskeysConfirmRefusesAnotherAdminsPasskey(t *testing.T) {
	f := newFixture(t)
	stranger, _ := f.register(t, f.invite(t, RoleOperator))
	_, session := f.register(t, f.invite(t, RoleGuardian))
	f.clock.Advance(time.Hour)

	expectStatus(t, f.confirm(t, session, stranger), http.StatusUnauthorized)

	expectRedirect(t, f.get(t, "/admin/passkeys/new", session), "/admin/passkeys/confirm")
}

func TestPasskeysAddingIsRefusedWhenTheSignInGrowsStaleDuringTheCeremony(t *testing.T) {
	f := newFixture(t)
	_, session := f.register(t, f.invite(t, RoleGuardian))
	options := f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, "work laptop"))
	expectStatus(t, options, http.StatusOK)
	f.clock.Advance(5 * time.Minute)

	passkey := newAuthenticator(t, origin, "localhost")
	finished := f.postJSONAs(t, "/admin/passkeys/new/finish", session, passkey.create(t, options.Body.Bytes()))

	expectStatus(t, finished, http.StatusForbidden)
	expectStatus(t, f.signInWith(t, passkey), http.StatusUnauthorized)
}

func TestPasskeysACeremonyBegunByOneAdminCannotBeFinishedByAnother(t *testing.T) {
	f := newFixture(t)
	_, first := f.register(t, f.invite(t, RoleOperator))
	_, second := f.register(t, f.invite(t, RoleGuardian))
	options := f.postJSONAs(t, "/admin/passkeys/new/begin", first, nameBody(t, "work laptop"))

	passkey := newAuthenticator(t, origin, "localhost")
	finished := f.postJSONAs(t, "/admin/passkeys/new/finish", second, passkey.create(t, options.Body.Bytes()))

	expectStatus(t, finished, http.StatusUnauthorized)
	expectStatus(t, f.signInWith(t, passkey), http.StatusUnauthorized)
}

func TestPasskeysNameIsOneTo40CharactersTrimmed(t *testing.T) {
	f := newFixture(t)
	_, session := f.register(t, f.invite(t, RoleGuardian))

	for _, name := range []string{"", "   ", strings.Repeat("a", 41), "work\nlaptop"} {
		response := f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, name))
		if response.Code != http.StatusBadRequest {
			t.Errorf("name %q: status %d, want 400", name, response.Code)
		}
	}
	f.addPasskey(t, session, "  work laptop  ")
	f.addPasskey(t, session, strings.Repeat("ā", 40))

	body := f.get(t, "/admin/passkeys", session).Body.String()
	expectRow(t, body, "work laptop", "2026-12-15")
	expectRow(t, body, strings.Repeat("ā", 40), "2026-12-15")
}

func TestPasskeysAddIsAudited(t *testing.T) {
	f := newFixture(t)
	_, session := f.register(t, f.invite(t, RoleGuardian))
	admin := f.adminOf(t, session)

	f.addPasskey(t, session, "work laptop")

	entries, err := f.rows.AuditLog(t.Context(), 1)
	if err != nil || len(entries) != 1 || entries[0].Action != "passkey-add" || entries[0].Admin != "Made-up Admin" || entries[0].Target != adminTarget(admin.ID) {
		t.Errorf("audit log %+v (%v), want passkey-add of %s by Made-up Admin", entries, err, adminTarget(admin.ID))
	}
}

func TestPasskeysRemovedAdminCannotReachThePage(t *testing.T) {
	f := newFixture(t)
	f.signIn(t, RoleGuardian)
	_, session := f.register(t, f.invite(t, RoleGuardian))
	if err := Remove(t.Context(), f.rows, f.adminOf(t, session).ID, false, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	expectRedirect(t, f.get(t, "/admin/passkeys", session), "/admin/sign-in")
	expectRedirect(t, f.get(t, "/admin/passkeys/new", session), "/admin/sign-in")
	expectStatus(t, f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, "work laptop")), http.StatusUnauthorized)
	expectStatus(t, f.postJSONAs(t, "/admin/passkeys/confirm/begin", session, nil), http.StatusUnauthorized)
}

func TestCsrfCrossOriginPasskeyCeremoniesAreRefused(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleGuardian)
	crossSite := map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://attacker.example"}

	for _, path := range []string{"/admin/passkeys/new/begin", "/admin/passkeys/new/finish", "/admin/passkeys/confirm/begin", "/admin/passkeys/confirm/finish"} {
		response := f.do(t, request{method: http.MethodPost, path: path, session: session, json: nameBody(t, "work laptop"), headers: crossSite})
		if response.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", path, response.Code)
		}
	}
}

func TestPasskeysSignInWithAPasskeyIsFresh(t *testing.T) {
	f := newFixture(t)
	passkey, _ := f.register(t, f.invite(t, RoleGuardian))
	f.clock.Advance(time.Hour)

	signedIn := f.signInWith(t, passkey)

	expectStatus(t, signedIn, http.StatusOK)
	expectStatus(t, f.get(t, "/admin/passkeys/new", sessionFrom(t, signedIn)), http.StatusOK)
}

func TestPasskeysConfirmedSessionStaysFreshFor5Minutes(t *testing.T) {
	f := newFixture(t)
	passkey, session := f.register(t, f.invite(t, RoleGuardian))
	f.clock.Advance(time.Hour)

	expectStatus(t, f.confirm(t, session, passkey), http.StatusOK)

	f.clock.Advance(5*time.Minute - time.Second)
	expectStatus(t, f.get(t, "/admin/passkeys/new", session), http.StatusOK)
	f.clock.Advance(time.Second)
	expectRedirect(t, f.get(t, "/admin/passkeys/new", session), "/admin/passkeys/confirm")
}

func TestPasskeysSessionTheServerSawNoPasskeyUsedOnIsStale(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleGuardian)

	expectRedirect(t, f.get(t, "/admin/passkeys/new", session), "/admin/passkeys/confirm")
	expectStatus(t, f.postJSONAs(t, "/admin/passkeys/new/begin", session, nameBody(t, "work laptop")), http.StatusForbidden)
}

func removeForm(passkey *authenticator) url.Values {
	return url.Values{"credential": {base64.RawURLEncoding.EncodeToString(passkey.credentialID)}}
}

func TestPasskeysFreshSessionRemovesOneThatThenCannotSignIn(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	second, _ := f.addPasskey(t, session, "work laptop")

	response := f.post(t, "/admin/passkeys/remove", session, removeForm(first))

	expectRedirect(t, response, "/admin/passkeys")
	body := f.get(t, "/admin/passkeys", session).Body.String()
	expectNotContains(t, body, "first passkey")
	expectRow(t, body, "work laptop", "2026-12-15")
	if f.signInWith(t, first).Code == http.StatusOK {
		t.Error("the removed passkey still signs in")
	}
	expectStatus(t, f.signInWith(t, second), http.StatusOK)
}

func TestPasskeysPageOffersRemovalOnlyWhenThereIsAnotherPasskey(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	button := `action="/admin/passkeys/remove"`

	expectNotContains(t, f.get(t, "/admin/passkeys", session).Body.String(), button)

	f.addPasskey(t, session, "work laptop")
	body := f.get(t, "/admin/passkeys", session).Body.String()
	if strings.Count(body, button) != 2 || !strings.Contains(body, removeForm(first).Get("credential")) {
		t.Errorf("want a Remove button for each of the two passkeys in:\n%s", body)
	}
}

func TestPasskeysTheLastPasskeyCannotBeRemoved(t *testing.T) {
	f := newFixture(t)
	only, session := f.register(t, f.invite(t, RoleGuardian))

	expectStatus(t, f.post(t, "/admin/passkeys/remove", session, removeForm(only)), http.StatusConflict)

	expectStatus(t, f.signInWith(t, only), http.StatusOK)
}

func TestPasskeysAnotherAdminsPasskeyCannotBeRemoved(t *testing.T) {
	f := newFixture(t)
	others, otherSession := f.register(t, f.invite(t, RoleOperator))
	f.addPasskey(t, otherSession, "phone")
	_, session := f.register(t, f.invite(t, RoleGuardian))
	f.addPasskey(t, session, "work laptop")

	for _, form := range []url.Values{removeForm(others), {"credential": {"not base64!"}}} {
		response := f.post(t, "/admin/passkeys/remove", session, form)
		expectStatus(t, response, http.StatusNotFound)
		if !strings.Contains(response.Body.String(), "You have no such passkey.") {
			t.Errorf("%v: no passkey message in:\n%s", form, response.Body.String())
		}
	}

	expectStatus(t, f.signInWith(t, others), http.StatusOK)
}

func TestPasskeysStaleSessionMustConfirmBeforeRemoving(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	f.addPasskey(t, session, "work laptop")
	f.clock.Advance(5 * time.Minute)

	expectRedirect(t, f.post(t, "/admin/passkeys/remove", session, removeForm(first)), "/admin/passkeys/confirm")
	expectStatus(t, f.signInWith(t, first), http.StatusOK)

	expectLocation(t, f.confirm(t, session, first), "/admin/passkeys")
	expectRedirect(t, f.post(t, "/admin/passkeys/remove", session, removeForm(first)), "/admin/passkeys")
}

func TestPasskeysRemoveIsAudited(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	admin := f.adminOf(t, session)
	f.addPasskey(t, session, "work laptop")

	f.post(t, "/admin/passkeys/remove", session, removeForm(first))

	expectAudit(t, f, "passkey-remove", adminTarget(admin.ID))
}

func TestPasskeysRemovedAdminCannotRemoveAPasskey(t *testing.T) {
	f := newFixture(t)
	f.signIn(t, RoleGuardian)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	if err := Remove(t.Context(), f.rows, f.adminOf(t, session).ID, false, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	expectRedirect(t, f.post(t, "/admin/passkeys/remove", session, removeForm(first)), "/admin/sign-in")
}

func TestCsrfCrossOriginPasskeyRemovalIsRefused(t *testing.T) {
	f := newFixture(t)
	first, session := f.register(t, f.invite(t, RoleGuardian))
	f.addPasskey(t, session, "work laptop")
	crossSite := map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://attacker.example"}

	response := f.do(t, request{method: http.MethodPost, path: "/admin/passkeys/remove", session: session, form: removeForm(first), headers: crossSite})

	expectStatus(t, response, http.StatusForbidden)
	expectStatus(t, f.signInWith(t, first), http.StatusOK)
}
