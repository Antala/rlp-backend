package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type environment map[string]string

func (e environment) get(name string) string {
	return e[name]
}

func newEnvironment(t *testing.T) environment {
	t.Helper()
	return environment{"RLP_DATA": t.TempDir(), "RLP_PUBLIC_URL": "http://localhost:8080"}
}

func runCommand(t *testing.T, env environment, arguments ...string) (int, string, string) {
	t.Helper()
	var output, errorOutput bytes.Buffer
	status := run(context.Background(), arguments, env.get, &output, &errorOutput)
	return status, output.String(), errorOutput.String()
}

type joinText struct {
	RLP  int    `json:"rlp"`
	URL  string `json:"url"`
	Code string `json:"code"`
}

func enrolDevice(t *testing.T, env environment) joinText {
	t.Helper()
	status, output, errorOutput := runCommand(t, env, "enrol", "--label", "Simulator")
	if status != 0 {
		t.Fatalf("enrol: status %d: %s", status, errorOutput)
	}
	return decodeJoin(t, output)
}

func decodeJoin(t *testing.T, output string) joinText {
	t.Helper()
	var join joinText
	if err := json.Unmarshal([]byte(output), &join); err != nil {
		t.Fatalf("output %q is not JSON: %v", output, err)
	}
	return join
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// startServe runs the serve command on free local ports until the test ends, and returns the device API's base URL.
// The dashboard listens on its own free port unless env already names one.
func startServe(t *testing.T, env environment) string {
	t.Helper()
	address := freeAddress(t)
	if env["RLP_ADMIN_LISTEN"] == "" {
		env["RLP_ADMIN_LISTEN"] = freeAddress(t)
	}
	return startServeAt(t, env, address)
}

// startServeAt runs serve with env, whose RLP_ADMIN_LISTEN must be set, and waits for the device API at address.
func startServeAt(t *testing.T, env environment, address string) string {
	t.Helper()
	base, _ := startServeLogging(t, env, address)
	return base
}

// startServeLogging is startServeAt, also returning what serve logs.
func startServeLogging(t *testing.T, env environment, address string) (string, *lockedBuffer) {
	t.Helper()
	env["RLP_LISTEN"] = address
	env["RLP_ADMIN_URL"] = "http://localhost"

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	errorOutput := &lockedBuffer{}
	go func() {
		done <- run(ctx, []string{"serve"}, env.get, &bytes.Buffer{}, errorOutput)
	}()
	t.Cleanup(func() {
		cancel()
		if status := <-done; status != 0 {
			t.Errorf("serve: status %d: %s", status, errorOutput.String())
		}
	})

	base := "http://" + address
	for range 100 {
		response, err := http.Get(base + "/v1/device")
		if err == nil {
			response.Body.Close()
			return base, errorOutput
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("serve did not answer: %s", errorOutput.String())
	return "", nil
}

// lockedBuffer is a buffer that serve can write while a test reads it.
type lockedBuffer struct {
	lock   sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.lock.Lock()
	defer b.lock.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.lock.Lock()
	defer b.lock.Unlock()
	return b.buffer.String()
}

func TestUnknownCommandPrintsUsage(t *testing.T) {
	status, _, errorOutput := runCommand(t, newEnvironment(t), "no-such-command")

	if status != 2 {
		t.Errorf("status = %d, want 2", status)
	}
	if !strings.Contains(errorOutput, "usage: rlp-backend") {
		t.Errorf("output = %q, want usage", errorOutput)
	}
}

func TestEnrolPrintsTheJoinText(t *testing.T) {
	join := enrolDevice(t, newEnvironment(t))

	if join.RLP != 1 || join.URL != "http://localhost:8080" || !regexp.MustCompile(`^[A-Z2-7]{26}$`).MatchString(join.Code) {
		t.Errorf("join text = %+v, want version 1, the public URL and a 26-character code", join)
	}
}

func TestEnrolNeedsALabel(t *testing.T) {
	for _, arguments := range [][]string{{"enrol"}, {"enrol", "--label", ""}, {"enrol", "--label", strings.Repeat("x", 65)}} {
		status, _, _ := runCommand(t, newEnvironment(t), arguments...)

		if status != 2 {
			t.Errorf("%q: status = %d, want 2", arguments, status)
		}
	}
}

func TestEnrolNeedsThePublicURLAndDataDirectory(t *testing.T) {
	for _, name := range []string{"RLP_PUBLIC_URL", "RLP_DATA"} {
		env := newEnvironment(t)
		delete(env, name)

		status, _, errorOutput := runCommand(t, env, "enrol", "--label", "Simulator")

		if status != 1 || !strings.Contains(errorOutput, name) {
			t.Errorf("without %s: status %d, output %q; want 1 naming it", name, status, errorOutput)
		}
	}
}

func TestServeRedeemsAnEnrolmentAndAuthenticatesItsToken(t *testing.T) {
	env := newEnvironment(t)
	base := startServe(t, env)
	join := enrolDevice(t, env)

	response, err := http.Post(base+"/v1/enrolments/redeem", "application/json", strings.NewReader(fmt.Sprintf(`{"code":%q}`, join.Code)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var redeemed struct {
		DeviceToken string `json:"device_token"`
	}
	if response.StatusCode != http.StatusCreated || json.NewDecoder(response.Body).Decode(&redeemed) != nil {
		t.Fatalf("redeem: status %d, want 201 with a token", response.StatusCode)
	}

	request, _ := http.NewRequest(http.MethodGet, base+"/v1/device", nil)
	request.Header.Set("Authorization", "Bearer "+redeemed.DeviceToken)
	check, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	check.Body.Close()
	if check.StatusCode != http.StatusNoContent {
		t.Errorf("device check: status %d, want 204", check.StatusCode)
	}
}
