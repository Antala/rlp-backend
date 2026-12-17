package admin

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

const ceremonyBodyLimit = 64 * 1024

// passkeyUser is an admin as WebAuthn sees them.
type passkeyUser struct {
	handle      []byte
	name        string
	credentials []webauthn.Credential
}

func (user passkeyUser) WebAuthnID() []byte                         { return user.handle }
func (user passkeyUser) WebAuthnName() string                       { return user.name }
func (user passkeyUser) WebAuthnDisplayName() string                { return user.name }
func (user passkeyUser) WebAuthnCredentials() []webauthn.Credential { return user.credentials }

func userFrom(admin store.Admin) (passkeyUser, error) {
	user := passkeyUser{handle: admin.UserHandle, name: admin.Name}
	for _, encoded := range admin.Credentials {
		var decoded webauthn.Credential
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			return passkeyUser{}, err
		}
		user.credentials = append(user.credentials, decoded)
	}
	return user, nil
}

// passkeySelection asks for a discoverable passkey that verifies its user, as every admin passkey is.
func passkeySelection() protocol.AuthenticatorSelection {
	required := true
	return protocol.AuthenticatorSelection{
		ResidentKey:        protocol.ResidentKeyRequirementRequired,
		RequireResidentKey: &required,
		UserVerification:   protocol.VerificationRequired,
	}
}

func adminTarget(admin store.AdminID) string {
	return "admin " + strconv.FormatInt(int64(admin), 10)
}

// invite finds the invitation a request's path names. It fails with store.ErrUnauthorised for one that is malformed, unknown, accepted or expired.
func (server *Server) invite(request *http.Request) ([]byte, store.Invite, error) {
	token := request.PathValue("token")
	if !inviteTokenPattern.MatchString(token) {
		return nil, store.Invite{}, store.ErrUnauthorised
	}
	hash := credential.Hash(token)
	invite, err := server.rows.Invite(request.Context(), hash, server.now())
	return hash, invite, err
}

func (server *Server) invitePage(response http.ResponseWriter, request *http.Request) {
	_, invite, err := server.invite(request)
	if errors.Is(err, store.ErrUnauthorised) {
		server.renderMessage(response, http.StatusNotFound, "Invitation not found", "This invitation is unknown, used, revoked or past the end of the day after it was made (UTC). Ask the operator for a new one.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, http.StatusOK, "invite", view{Title: "Accept your invitation", Script: true, Content: struct {
		Name     string
		Roles    []string
		Endpoint string
	}{invite.Name, invite.Roles, "/admin/invite/" + request.PathValue("token")}})
}

func (server *Server) beginRegistration(response http.ResponseWriter, request *http.Request) {
	hash, invite, err := server.invite(request)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	user := passkeyUser{handle: newUserHandle(), name: invite.Name}
	creation, session, err := server.webAuthn.BeginRegistration(user, webauthn.WithAuthenticatorSelection(passkeySelection()))
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	started := ceremony{session: *session, expires: server.now().Add(ceremonyLifetime), inviteHash: hash, userHandle: user.handle}
	if err := server.ceremonies.add(started, server.now()); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, creation)
}

// finishRegistration checks the new passkey against its ceremony, then creates the admin and signs them in.
func (server *Server) finishRegistration(response http.ResponseWriter, request *http.Request) {
	hash, invite, err := server.invite(request)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(http.MaxBytesReader(response, request.Body, ceremonyBodyLimit))
	if err != nil {
		writeJSONError(response, http.StatusBadRequest, "bad_passkey", "The passkey response could not be read.")
		return
	}
	started, found := server.ceremonies.take(parsed.Response.CollectedClientData.Challenge, server.now())
	if !found || !bytes.Equal(started.inviteHash, hash) {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	created, err := server.webAuthn.CreateCredential(passkeyUser{handle: started.userHandle, name: invite.Name}, started.session, parsed)
	if err != nil {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	encoded, err := json.Marshal(created)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}

	admin, err := server.rows.AcceptInvite(request.Context(), hash, started.userHandle, created.ID, encoded, server.now(), server.registration)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	server.finishCeremony(response, request, admin)
}

// registration is the audit entry for an admin who has just accepted their invitation.
func (server *Server) registration(admin store.AdminID) store.Audit {
	return store.Audit{Admin: admin, Action: "passkey-registered", Target: adminTarget(admin), Day: server.today()}
}

func (server *Server) signInPage(response http.ResponseWriter, request *http.Request) {
	server.render(response, http.StatusOK, "sign-in", view{Title: "Sign in", Script: true})
}

func (server *Server) beginSignIn(response http.ResponseWriter, request *http.Request) {
	assertion, session, err := server.webAuthn.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	if err := server.ceremonies.add(ceremony{session: *session, expires: server.now().Add(ceremonyLifetime)}, server.now()); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, assertion)
}

// finishSignIn checks the passkey's signature against its ceremony and the admin it belongs to, then signs them in.
func (server *Server) finishSignIn(response http.ResponseWriter, request *http.Request) {
	parsed, err := protocol.ParseCredentialRequestResponseBody(http.MaxBytesReader(response, request.Body, ceremonyBodyLimit))
	if err != nil {
		writeJSONError(response, http.StatusBadRequest, "bad_passkey", "The passkey response could not be read.")
		return
	}
	started, found := server.ceremonies.take(parsed.Response.CollectedClientData.Challenge, server.now())
	if !found {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	var admin store.Admin
	findUser := func(rawID, userHandle []byte) (webauthn.User, error) {
		var err error
		if admin, err = server.rows.AdminByUserHandle(request.Context(), userHandle); err != nil {
			return nil, err
		}
		return userFrom(admin)
	}
	used, err := server.webAuthn.ValidateDiscoverableLogin(findUser, started.session, parsed)
	if err != nil || used.Authenticator.CloneWarning {
		writeCeremonyFailure(response, errCeremonyRefused)
		return
	}
	encoded, err := json.Marshal(used)
	if err != nil {
		writeCeremonyFailure(response, err)
		return
	}

	token := newSessionToken()
	signedIn := store.Audit{Admin: admin.ID, Action: "sign-in", Target: adminTarget(admin.ID), Day: server.today()}
	if err := server.rows.SignIn(request.Context(), used.ID, encoded, credential.Hash(token), admin.ID, signedIn); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	server.giveSession(response, token)
	writeJSON(response, http.StatusOK, map[string]string{"location": "/admin/"})
}

// finishCeremony signs the admin in and tells the script where to go.
func (server *Server) finishCeremony(response http.ResponseWriter, request *http.Request, admin store.AdminID) {
	if err := server.startSession(request.Context(), response, admin); err != nil {
		writeCeremonyFailure(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"location": "/admin/"})
}

var errCeremonyRefused = errors.New("admin: passkey refused")

func writeCeremonyFailure(response http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrUnauthorised):
		writeJSONError(response, http.StatusNotFound, "invite_not_found", "This invitation is unknown, used, revoked or past the end of the day after it was made (UTC).")
	case errors.Is(err, errCeremonyRefused):
		writeJSONError(response, http.StatusUnauthorized, "passkey_refused", "The passkey was not accepted. Try again.")
	case errors.Is(err, errBusy):
		writeJSONError(response, http.StatusServiceUnavailable, "busy", "Too many sign-ins are in progress. Try again in a few minutes.")
	default:
		writeJSONError(response, http.StatusInternalServerError, "internal", "The server failed.")
	}
}

func writeJSON(response http.ResponseWriter, status int, body any) {
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(status)
	json.NewEncoder(response).Encode(body)
}

func writeJSONError(response http.ResponseWriter, status int, code, message string) {
	writeJSON(response, status, map[string]string{"error": code, "message": message})
}
