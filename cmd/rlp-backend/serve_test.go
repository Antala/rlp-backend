package main

import (
	"net/http"
	"testing"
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
