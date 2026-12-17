package admin

import (
	"context"
	"net/http"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

const (
	// The __Host- prefix makes browsers refuse the cookie unless it is Secure, for the whole host and from no other domain.
	sessionCookie = "__Host-rlp-session"
)

// sessionHash is the stored form of the session token the request carries, if it carries one.
func sessionHash(request *http.Request) ([]byte, bool) {
	cookie, err := request.Cookie(sessionCookie)
	if err != nil || !sessionTokenPattern.MatchString(cookie.Value) {
		return nil, false
	}
	return credential.Hash(cookie.Value), true
}

// session is a signed-in admin, and the stored form of their session token.
type session struct {
	store.Admin
	hash []byte
}

// signedIn finds the session the request carries, extending it.
// It fails with store.ErrUnauthorised when there is no live session.
func (server *Server) signedIn(request *http.Request) (session, error) {
	hash, found := sessionHash(request)
	if !found {
		return session{}, store.ErrUnauthorised
	}
	if !server.activity.use(hash, server.now()) {
		server.proofs.forget(hash)
		if err := server.rows.DeleteSession(request.Context(), hash); err != nil {
			return session{}, err
		}
		return session{}, store.ErrUnauthorised
	}
	admin, err := server.rows.Session(request.Context(), hash)
	return session{Admin: admin, hash: hash}, err
}

// startSession signs the admin in on this browser, with a passkey just used.
func (server *Server) startSession(ctx context.Context, response http.ResponseWriter, admin store.AdminID) error {
	token := newSessionToken()
	if err := server.rows.CreateSession(ctx, credential.Hash(token), admin); err != nil {
		return err
	}
	server.giveSession(response, token)
	return nil
}

// giveSession hands this browser a session just recorded, as freshly signed in.
func (server *Server) giveSession(response http.ResponseWriter, token string) {
	hash := credential.Hash(token)
	server.activity.start(hash, server.now())
	server.proofs.prove(hash, server.now())
	http.SetCookie(response, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (server *Server) signOut(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	cookie, err := request.Cookie(sessionCookie)
	if err != nil {
		server.renderFailure(response)
		return
	}
	hash := credential.Hash(cookie.Value)
	signedOut := store.Audit{Admin: admin.ID, Action: "sign-out", Target: adminTarget(admin.ID), Day: server.today()}
	if err := server.rows.SignOut(request.Context(), hash, signedOut); err != nil {
		server.renderFailure(response)
		return
	}
	server.activity.forget(hash)
	server.proofs.forget(hash)
	http.SetCookie(response, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(response, request, "/admin/sign-in", http.StatusSeeOther)
}
