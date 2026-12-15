package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Antala/rlp-backend/internal/store"
)

const (
	// freshSignIn is how recently a session must have used a passkey before its admin may add another.
	freshSignIn      = 5 * time.Minute
	passkeyNameLimit = 40
)

func (server *Server) fresh(session store.Session) bool {
	return server.now().Before(session.ProvedAt.Add(freshSignIn))
}

func writeStale(response http.ResponseWriter) {
	writeJSONError(response, http.StatusForbidden, "sign_in_stale", "More than 5 minutes have passed since you confirmed it is you. Reload the page to confirm again.")
}

func isPasskeyName(name string) bool {
	length := utf8.RuneCountInString(name)
	if length < 1 || length > passkeyNameLimit {
		return false
	}
	for _, character := range name {
		if !unicode.IsPrint(character) {
			return false
		}
	}
	return true
}

func (server *Server) passkeys(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	passkeys, err := server.rows.Passkeys(request.Context(), admin.ID)
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, http.StatusOK, "passkeys", view{Title: "Your passkeys", Admin: &admin, Content: passkeys})
}

// newPasskeyPage sends an admin whose sign-in is no longer fresh to confirm it is them first.
func (server *Server) newPasskeyPage(response http.ResponseWriter, request *http.Request, session store.Session) {
	if !server.fresh(session) {
		http.Redirect(response, request, "/admin/passkeys/confirm", http.StatusSeeOther)
		return
	}
	server.render(response, http.StatusOK, "passkey-new", view{Title: "Add a passkey", Admin: &session.Admin, Script: true})
}

func (server *Server) beginAddPasskey(response http.ResponseWriter, request *http.Request, session store.Session) {
	if !server.fresh(session) {
		writeStale(response)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, ceremonyBodyLimit)).Decode(&body); err != nil {
		writeJSONError(response, http.StatusBadRequest, "bad_request", "The request could not be read.")
		return
	}
	name := strings.TrimSpace(body.Name)
	if !isPasskeyName(name) {
		writeJSONError(response, http.StatusBadRequest, "bad_name", "A name is 1 to 40 printable characters, such as “work laptop”.")
		return
	}
	user, err := userFrom(session.Admin)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	var existing []protocol.CredentialDescriptor
	for _, held := range user.credentials {
		existing = append(existing, held.Descriptor())
	}
	creation, ceremonySession, err := server.webAuthn.BeginRegistration(user, webauthn.WithAuthenticatorSelection(passkeySelection()), webauthn.WithExclusions(existing))
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	started := ceremony{session: *ceremonySession, expires: server.now().Add(ceremonyLifetime), admin: session.ID, passkeyName: name}
	if err := server.ceremonies.add(started, server.now()); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, creation)
}

// finishAddPasskey checks the new passkey against the ceremony this admin began, then stores it under its name.
func (server *Server) finishAddPasskey(response http.ResponseWriter, request *http.Request, session store.Session) {
	if !server.fresh(session) {
		writeStale(response)
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(http.MaxBytesReader(response, request.Body, ceremonyBodyLimit))
	if err != nil {
		writeJSONError(response, http.StatusBadRequest, "bad_passkey", "The passkey response could not be read.")
		return
	}
	started, found := server.ceremonies.take(parsed.Response.CollectedClientData.Challenge, server.now())
	if !found || started.admin != session.ID || started.passkeyName == "" {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	user, err := userFrom(session.Admin)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	created, err := server.webAuthn.CreateCredential(user, started.session, parsed)
	if err != nil {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	encoded, err := json.Marshal(created)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}

	err = server.rows.AddPasskey(request.Context(), session.ID, created.ID, encoded, started.passkeyName, server.today())
	if errors.Is(err, store.ErrUnauthorised) {
		writeJSONError(response, http.StatusUnauthorized, "signed_out", "You are signed out. Sign in again.")
		return
	}
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	if err := server.audit(request.Context(), session.ID, "passkey-add", adminTarget(session.ID)); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"location": "/admin/passkeys"})
}

func (server *Server) confirmPage(response http.ResponseWriter, request *http.Request, session store.Session) {
	server.render(response, http.StatusOK, "passkey-confirm", view{Title: "Confirm it is you", Admin: &session.Admin, Script: true})
}

func (server *Server) beginConfirm(response http.ResponseWriter, request *http.Request, session store.Session) {
	user, err := userFrom(session.Admin)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	assertion, ceremonySession, err := server.webAuthn.BeginLogin(user, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	started := ceremony{session: *ceremonySession, expires: server.now().Add(ceremonyLifetime), admin: session.ID}
	if err := server.ceremonies.add(started, server.now()); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, assertion)
}

// finishConfirm checks the passkey's signature against the ceremony this admin began, then counts the session as freshly signed in.
func (server *Server) finishConfirm(response http.ResponseWriter, request *http.Request, session store.Session) {
	parsed, err := protocol.ParseCredentialRequestResponseBody(http.MaxBytesReader(response, request.Body, ceremonyBodyLimit))
	if err != nil {
		writeJSONError(response, http.StatusBadRequest, "bad_passkey", "The passkey response could not be read.")
		return
	}
	started, found := server.ceremonies.take(parsed.Response.CollectedClientData.Challenge, server.now())
	if !found || started.admin != session.ID || started.passkeyName != "" {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	user, err := userFrom(session.Admin)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	used, err := server.webAuthn.ValidateLogin(user, started.session, parsed)
	if err != nil || used.Authenticator.CloneWarning {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	encoded, err := json.Marshal(used)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}

	if err := server.rows.UpdatePasskey(request.Context(), used.ID, encoded); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	hash, _ := sessionHash(request)
	if err := server.rows.ProveSession(request.Context(), hash, server.now()); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"location": "/admin/passkeys/new"})
}
