package admin

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Antala/rlp-backend/internal/store"
)

const passkeyNameLimit = 40

func (server *Server) fresh(session session) bool {
	return server.proofs.fresh(session.hash, server.now())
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

// passkeyRow is a passkey as the Passkeys page shows it, with the credential ID its Remove button sends.
type passkeyRow struct {
	Credential string
	Name       string
	AddedOn    string
}

func (server *Server) passkeys(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	passkeys, err := server.rows.Passkeys(request.Context(), admin.ID)
	if err != nil {
		server.renderFailure(response)
		return
	}
	rows := make([]passkeyRow, 0, len(passkeys))
	for _, passkey := range passkeys {
		rows = append(rows, passkeyRow{Credential: base64.RawURLEncoding.EncodeToString(passkey.CredentialID), Name: passkey.Name, AddedOn: passkey.AddedOn})
	}
	server.render(response, http.StatusOK, "passkeys", view{Title: "Your passkeys", Admin: &admin, Content: rows})
}

// removePasskey removes one of the signed-in admin's own passkeys, other than their last.
// An admin whose sign-in is no longer fresh confirms it is them first, so that a stolen session cannot choose which of their passkeys remain.
func (server *Server) removePasskey(response http.ResponseWriter, request *http.Request, session session) {
	if !server.fresh(session) {
		http.Redirect(response, request, "/admin/passkeys/confirm", http.StatusSeeOther)
		return
	}
	credential, err := base64.RawURLEncoding.DecodeString(request.PostFormValue("credential"))
	if err != nil {
		server.renderMessage(response, http.StatusNotFound, "Not found", "You have no such passkey.")
		return
	}

	removed := store.Audit{Admin: session.ID, Action: "passkey-remove", Target: adminTarget(session.ID), Day: server.today()}
	err = server.rows.RemovePasskey(request.Context(), session.ID, credential, removed)
	if errors.Is(err, store.ErrPasskeyUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "You have no such passkey.")
		return
	}
	if errors.Is(err, store.ErrLastPasskey) {
		server.renderMessage(response, http.StatusConflict, "Your only passkey", "This is your only passkey, so removing it would lock you out. Add another first.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, "/admin/passkeys", http.StatusSeeOther)
}

// newPasskeyPage sends an admin whose sign-in is no longer fresh to confirm it is them first.
func (server *Server) newPasskeyPage(response http.ResponseWriter, request *http.Request, session session) {
	if !server.fresh(session) {
		http.Redirect(response, request, "/admin/passkeys/confirm", http.StatusSeeOther)
		return
	}
	server.render(response, http.StatusOK, "passkey-new", view{Title: "Add a passkey", Admin: &session.Admin, Script: true})
}

func (server *Server) beginAddPasskey(response http.ResponseWriter, request *http.Request, session session) {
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
func (server *Server) finishAddPasskey(response http.ResponseWriter, request *http.Request, session session) {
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

	added := store.Audit{Admin: session.ID, Action: "passkey-add", Target: adminTarget(session.ID), Day: server.today()}
	err = server.rows.AddPasskey(request.Context(), session.ID, created.ID, encoded, started.passkeyName, added)
	if errors.Is(err, store.ErrUnauthorised) {
		writeJSONError(response, http.StatusUnauthorized, "signed_out", "You are signed out. Sign in again.")
		return
	}
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"location": "/admin/passkeys"})
}

func (server *Server) confirmPage(response http.ResponseWriter, request *http.Request, session session) {
	server.render(response, http.StatusOK, "passkey-confirm", view{Title: "Confirm it is you", Admin: &session.Admin, Script: true})
}

func (server *Server) beginConfirm(response http.ResponseWriter, request *http.Request, session session) {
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
func (server *Server) finishConfirm(response http.ResponseWriter, request *http.Request, session session) {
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
	server.proofs.prove(session.hash, server.now())
	writeJSON(response, http.StatusOK, map[string]string{"location": "/admin/passkeys"})
}
