package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// page is a dashboard page and the roles that may use it.
type page struct {
	method string
	path   string
	form   url.Values
	roles  []Role
}

var pages = []page{
	{http.MethodGet, "/admin/", nil, everyRole},
	{http.MethodGet, "/admin/devices", nil, []Role{RoleOperator}},
	{http.MethodPost, "/admin/devices", url.Values{"label": {"Phone 1"}}, []Role{RoleOperator}},
	{http.MethodPost, "/admin/devices/1/label", url.Values{"label": {"Phone 2"}}, []Role{RoleOperator}},
	{http.MethodPost, "/admin/devices/1/revoke", nil, []Role{RoleOperator}},
	{http.MethodPost, "/admin/devices/1/reenrol", nil, []Role{RoleOperator}},
	{http.MethodGet, "/admin/withdrawals", nil, []Role{RoleDataSteward, RolePrivacyOfficer}},
	{http.MethodPost, "/admin/withdrawals", url.Values{"speaker": {"spk-0a0b0c"}}, []Role{RolePrivacyOfficer}},
	{http.MethodGet, "/admin/snapshots", nil, []Role{RoleDataSteward}},
	{http.MethodPost, "/admin/snapshots/1/destroyed", nil, []Role{RoleDataSteward}},
	{http.MethodGet, "/admin/breaches", nil, []Role{RolePrivacyOfficer}},
	{http.MethodPost, "/admin/breaches", url.Values{"noticed_on": {"2026-12-14"}, "summary": {"A made-up breach"}}, []Role{RolePrivacyOfficer}},
	{http.MethodGet, "/admin/audit", nil, []Role{RoleDataSteward, RolePrivacyOfficer}},
	{http.MethodGet, "/admin/pack", nil, []Role{RolePrivacyOfficer}},
	{http.MethodGet, "/admin/passkeys", nil, everyRole},
	{http.MethodGet, "/admin/passkeys/new", nil, everyRole},
	{http.MethodGet, "/admin/passkeys/confirm", nil, everyRole},
}

func TestRoleEachPageRefusesEachRoleItDoesNotList(t *testing.T) {
	for _, role := range everyRole {
		for _, page := range pages {
			if slices.Contains(page.roles, role) {
				continue
			}
			f := newFixture(t)
			session := f.signIn(t, role)

			response := f.do(t, request{method: page.method, path: page.path, session: session, form: page.form})

			if response.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s: status %d, want 403", page.method, page.path, role, response.Code)
			}
		}
	}
}

func TestRoleEachPageAdmitsEachRoleItLists(t *testing.T) {
	for _, page := range pages {
		for _, role := range page.roles {
			f := newFixture(t)
			session := f.signIn(t, role)
			givenDeviceAndSnapshot(t, f)

			response := f.do(t, request{method: page.method, path: page.path, session: session, form: page.form})

			if response.Code != http.StatusOK && response.Code != http.StatusSeeOther {
				t.Errorf("%s %s as %s: status %d, want 200 or 303; body %s", page.method, page.path, role, response.Code, response.Body.String())
			}
		}
	}
}

func TestRoleAnAdminWithSeveralRolesHasTheUnionOfTheirPages(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator, RoleDataSteward)

	expectStatus(t, f.get(t, "/admin/devices", session), http.StatusOK)
	expectStatus(t, f.get(t, "/admin/snapshots", session), http.StatusOK)
	expectStatus(t, f.get(t, "/admin/breaches", session), http.StatusForbidden)
}

func TestRoleParseRolesRefusesAnUnknownRole(t *testing.T) {
	roles, err := ParseRoles("operator,privacy-officer")
	if err != nil || !slices.Equal(roles, []Role{RoleOperator, RolePrivacyOfficer}) {
		t.Errorf("roles = %v, error %v", roles, err)
	}
	for _, text := range []string{"", "operator,root", "operator,,guardian", "Operator"} {
		if _, err := ParseRoles(text); err == nil {
			t.Errorf("%q parsed, want refused", text)
		}
	}
}

func TestCsrfCrossOriginPostIsRefused(t *testing.T) {
	for _, headers := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site", "Origin": "https://attacker.example"},
		{"Sec-Fetch-Site": "", "Origin": "https://attacker.example"},
	} {
		f := newFixture(t)
		session := f.signIn(t, RolePrivacyOfficer)

		response := f.do(t, request{method: http.MethodPost, path: "/admin/withdrawals", session: session, form: url.Values{"speaker": {"spk-0a0b0c"}}, headers: headers})

		if response.Code != http.StatusForbidden {
			t.Errorf("headers %v: status %d, want 403", headers, response.Code)
		}
		withdrawals, err := f.rows.Withdrawals(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(withdrawals) != 0 {
			t.Errorf("headers %v: the withdrawal happened", headers)
		}
	}
}

var securityHeaders = map[string]string{
	"Content-Security-Policy":   "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'",
	"Strict-Transport-Security": "max-age=63072000",
	"X-Content-Type-Options":    "nosniff",
	"Referrer-Policy":           "no-referrer",
	"Cache-Control":             "no-store",
}

func TestHeadersArePresentOnEveryAdminResponse(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)
	responses := map[string]*httptest.ResponseRecorder{
		"page":           f.get(t, "/admin/", session),
		"sign-in page":   f.get(t, "/admin/sign-in", ""),
		"redirect":       f.get(t, "/admin/", ""),
		"forbidden":      f.get(t, "/admin/snapshots", session),
		"not found":      f.get(t, "/admin/nowhere", session),
		"script":         f.get(t, "/admin/static/passkey.js", ""),
		"ceremony":       f.postJSON(t, "/admin/sign-in/begin", nil),
		"cross-origin":   f.do(t, request{method: http.MethodPost, path: "/admin/sign-out", session: session, headers: map[string]string{"Sec-Fetch-Site": "cross-site"}}),
		"unknown invite": f.get(t, "/admin/invite/rlpi_unknown", ""),
	}
	for name, response := range responses {
		for header, want := range securityHeaders {
			if got := response.Header().Get(header); got != want {
				t.Errorf("%s (%d): %s = %q, want %q", name, response.Code, header, got, want)
			}
		}
	}
}

func TestLogCarriesTheRoutePatternStatusAndDurationOfFailuresOnly(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)
	f.post(t, "/admin/withdrawals", session, url.Values{"speaker": {"spk-0a0b0c"}})
	f.post(t, "/admin/withdrawals", session, url.Values{"speaker": {"spk-0a0b0"}})
	invite := f.invite(t, RoleGuardian)
	f.get(t, "/admin/invite/"+invite, "")
	f.get(t, "/admin/invite/"+invite+"x", "")

	for _, secret := range []string{"spk-0a0b0", invite, session, "/admin/invite/rlpi"} {
		if strings.Contains(f.log.String(), secret) {
			t.Errorf("log contains %q:\n%s", secret, f.log.String())
		}
	}
	var routes []string
	for line := range strings.SplitSeq(strings.TrimSpace(f.log.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		routes = append(routes, entry["route"].(string))
	}
	if !slices.Equal(routes, []string{"POST /admin/withdrawals", "GET /admin/invite/{token}"}) {
		t.Errorf("routes = %v", routes)
	}
}

// connectSources returns the sources a policy allows fetch() to reach, falling back to default-src as a browser does.
func connectSources(policy string) []string {
	directives := map[string][]string{}
	for directive := range strings.SplitSeq(policy, ";") {
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		directives[strings.ToLower(fields[0])] = fields[1:]
	}
	if sources, ok := directives["connect-src"]; ok {
		return sources
	}
	return directives["default-src"]
}

func TestPolicyAllowsThePasskeyRequestsOfEveryPage(t *testing.T) {
	f := newFixture(t)
	_, session := f.register(t, f.invite(t, RoleOperator))
	responses := map[string]*httptest.ResponseRecorder{
		"sign-in":         f.get(t, "/admin/sign-in", ""),
		"invite":          f.get(t, "/admin/invite/"+f.invite(t, RoleOperator), ""),
		"new passkey":     f.get(t, "/admin/passkeys/new", session),
		"confirm passkey": f.get(t, "/admin/passkeys/confirm", session),
	}
	endpoint := regexp.MustCompile(`data-endpoint="([^"]*)"`)
	for name, response := range responses {
		matches := endpoint.FindAllStringSubmatch(response.Body.String(), -1)
		if len(matches) == 0 {
			t.Errorf("%s (%d): no passkey endpoint on the page", name, response.Code)
			continue
		}
		for _, match := range matches {
			if !strings.HasPrefix(match[1], "/") || strings.HasPrefix(match[1], "//") {
				t.Errorf("%s: endpoint %q is not a path on this origin", name, match[1])
			}
		}
		policy := response.Header().Get("Content-Security-Policy")
		if !slices.Contains(connectSources(policy), "'self'") {
			t.Errorf("%s: policy %q blocks fetch() to this origin", name, policy)
		}
	}
}
