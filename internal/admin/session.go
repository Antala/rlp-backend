package admin

import (
	"context"
	"net/http"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

const (
	// The __Host- prefix makes browsers refuse the cookie unless it is Secure, for the whole host and from no other domain.
	sessionCookie    = "__Host-rlp-session"
	sessionIdleLimit = 8 * time.Hour
)

// sessionHash is the stored form of the session token the request carries, if it carries one.
func sessionHash(request *http.Request) ([]byte, bool) {
	cookie, err := request.Cookie(sessionCookie)
	if err != nil || !sessionTokenPattern.MatchString(cookie.Value) {
		return nil, false
	}
	return credential.Hash(cookie.Value), true
}

// signedIn finds the session the request carries, extending it.
// It fails with store.ErrUnauthorised when there is no live session.
func (server *Server) signedIn(request *http.Request) (store.Session, error) {
	hash, found := sessionHash(request)
	if !found {
		return store.Session{}, store.ErrUnauthorised
	}
	return server.rows.Session(request.Context(), hash, server.now(), sessionIdleLimit)
}

// startSession signs the admin in on this browser.
func (server *Server) startSession(ctx context.Context, response http.ResponseWriter, admin store.AdminID) error {
	token := newSessionToken()
	if err := server.rows.CreateSession(ctx, credential.Hash(token), admin, server.now(), server.now().Add(sessionIdleLimit)); err != nil {
		return err
	}
	http.SetCookie(response, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}

func (server *Server) signOut(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	cookie, err := request.Cookie(sessionCookie)
	if err != nil {
		server.renderFailure(response)
		return
	}
	if err := server.rows.DeleteSession(request.Context(), credential.Hash(cookie.Value)); err != nil {
		server.renderFailure(response)
		return
	}
	if err := server.audit(request.Context(), admin.ID, "sign-out", adminTarget(admin.ID)); err != nil {
		server.renderFailure(response)
		return
	}
	http.SetCookie(response, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(response, request, "/admin/sign-in", http.StatusSeeOther)
}
