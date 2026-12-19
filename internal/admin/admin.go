// Package admin serves the dashboard: passkey sign-in, and aggregate pages for each role.
package admin

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Antala/rlp-backend/internal/httplog"
	"github.com/Antala/rlp-backend/internal/packstore"
	"github.com/Antala/rlp-backend/internal/store"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

type Config struct {
	Rows   *store.Store
	Logger *slog.Logger
	Now    func() time.Time
	// URL is where admins reach the dashboard, such as https://admin.rlp.example. Passkeys are bound to its host.
	URL *url.URL
	// PublicURL is where phones reach the device API, as a join text names it.
	PublicURL string
	// FinishWithdrawals deletes the audio of withdrawn speakers from the blob store.
	FinishWithdrawals func(context.Context)
	// Packs holds the language pack phones install from the device API.
	Packs *packstore.Store
}

type Server struct {
	rows              *store.Store
	now               func() time.Time
	publicURL         string
	finishWithdrawals func(context.Context)
	packs             *packstore.Store
	webAuthn          *webauthn.WebAuthn
	ceremonies        *ceremonies
	activity          *activity
	proofs            *proofs
	templates         map[string]*template.Template
	handler           http.Handler
}

// New ends every session, as only a running server knows when each was last used.
// It fails when the dashboard URL cannot carry passkeys, such as an IP address.
func New(config Config) (*Server, error) {
	if err := config.Rows.DeleteSessions(context.Background()); err != nil {
		return nil, err
	}
	webAuthn, err := webauthn.New(&webauthn.Config{
		RPID:          config.URL.Hostname(),
		RPDisplayName: "Refugee Language Project",
		RPOrigins:     []string{config.URL.Scheme + "://" + config.URL.Host},
	})
	if err != nil {
		return nil, err
	}
	templates, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	server := &Server{
		rows:              config.Rows,
		now:               config.Now,
		publicURL:         config.PublicURL,
		finishWithdrawals: config.FinishWithdrawals,
		packs:             config.Packs,
		webAuthn:          webAuthn,
		ceremonies:        newCeremonies(),
		activity:          newActivity(),
		proofs:            newProofs(),
		templates:         templates,
	}
	routes := server.routes()
	server.handler = httplog.Handler(config.Logger, config.Now, withSecurityHeaders(http.NewCrossOriginProtection().Handler(routes)))
	return server, nil
}

func (server *Server) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	server.handler.ServeHTTP(response, request)
}

func (server *Server) routes() *http.ServeMux {
	routes := http.NewServeMux()
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}
	routes.Handle("GET /admin/static/", http.StripPrefix("/admin/static/", http.FileServerFS(static)))

	routes.HandleFunc("GET /admin/sign-in", server.signInPage)
	routes.HandleFunc("POST /admin/sign-in/begin", server.beginSignIn)
	routes.HandleFunc("POST /admin/sign-in/finish", server.finishSignIn)
	routes.HandleFunc("POST /admin/sign-out", server.page(everyRole, server.signOut))
	routes.HandleFunc("GET /admin/invite/{token}", server.invitePage)
	routes.HandleFunc("POST /admin/invite/{token}/begin", server.beginRegistration)
	routes.HandleFunc("POST /admin/invite/{token}/finish", server.finishRegistration)

	routes.HandleFunc("GET /admin/{$}", server.page(everyRole, server.overview))
	routes.HandleFunc("GET /admin/devices", server.page(operators, server.devices))
	routes.HandleFunc("POST /admin/devices", server.page(operators, server.enrolDevice))
	routes.HandleFunc("POST /admin/devices/{id}/label", server.page(operators, server.relabelDevice))
	routes.HandleFunc("POST /admin/devices/{id}/revoke", server.page(operators, server.revokeDevice))
	routes.HandleFunc("POST /admin/devices/{id}/reenrol", server.page(operators, server.reenrolDevice))
	routes.HandleFunc("GET /admin/withdrawals", server.page(withdrawalReaders, server.withdrawals))
	routes.HandleFunc("POST /admin/withdrawals", server.page(privacyOfficers, server.withdrawSpeaker))
	routes.HandleFunc("GET /admin/snapshots", server.page(dataStewards, server.snapshots))
	routes.HandleFunc("POST /admin/snapshots/{id}/destroyed", server.page(dataStewards, server.markSnapshotDestroyed))
	routes.HandleFunc("GET /admin/breaches", server.page(privacyOfficers, server.breaches))
	routes.HandleFunc("POST /admin/breaches", server.page(privacyOfficers, server.recordBreach))
	routes.HandleFunc("GET /admin/audit", server.page(auditReaders, server.auditLog))
	routes.HandleFunc("GET /admin/pack", server.page(packPublishers, server.packPage))
	routes.HandleFunc("POST /admin/pack", server.page(packPublishers, server.publishPack))
	routes.HandleFunc("GET /admin/passkeys", server.page(everyRole, server.passkeys))
	routes.HandleFunc("GET /admin/passkeys/new", server.sessionPage(server.newPasskeyPage))
	routes.HandleFunc("POST /admin/passkeys/new/begin", server.sessionCeremony(server.beginAddPasskey))
	routes.HandleFunc("POST /admin/passkeys/new/finish", server.sessionCeremony(server.finishAddPasskey))
	routes.HandleFunc("POST /admin/passkeys/remove", server.sessionPage(server.removePasskey))
	routes.HandleFunc("GET /admin/passkeys/confirm", server.sessionPage(server.confirmPage))
	routes.HandleFunc("POST /admin/passkeys/confirm/begin", server.sessionCeremony(server.beginConfirm))
	routes.HandleFunc("POST /admin/passkeys/confirm/finish", server.sessionCeremony(server.finishConfirm))

	routes.HandleFunc("/admin/", func(response http.ResponseWriter, request *http.Request) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such page.")
	})
	return routes
}

// The roles each page admits, from the page table in the plan for issue 23.
var (
	everyRole         = roles
	operators         = []Role{RoleOperator}
	dataStewards      = []Role{RoleDataSteward}
	privacyOfficers   = []Role{RolePrivacyOfficer}
	withdrawalReaders = []Role{RoleDataSteward, RolePrivacyOfficer}
	auditReaders      = []Role{RoleDataSteward, RolePrivacyOfficer}
	// The pack carries the consent explanation, the notice speakers are given, which the privacy officer answers for.
	// TODO(Toby): confirm the role that publishes packs.
	packPublishers = []Role{RolePrivacyOfficer}
)

const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		headers := response.Header()
		headers.Set("Content-Security-Policy", contentSecurityPolicy)
		headers.Set("Strict-Transport-Security", "max-age=63072000")
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("Referrer-Policy", "no-referrer")
		headers.Set("Cache-Control", "no-store")
		next.ServeHTTP(response, request)
	})
}

type adminHandler func(http.ResponseWriter, *http.Request, store.Admin)

type sessionHandler func(http.ResponseWriter, *http.Request, session)

// page admits a request from a signed-in admin holding one of allowed, sending anyone else to sign in.
func (server *Server) page(allowed []Role, handler adminHandler) http.HandlerFunc {
	return server.sessionPage(func(response http.ResponseWriter, request *http.Request, signedIn session) {
		if !holdsAny(signedIn.Roles, allowed) {
			server.renderMessage(response, http.StatusForbidden, "Not allowed", "Your role does not include this page.")
			return
		}
		handler(response, request, signedIn.Admin)
	})
}

// sessionPage admits a request from any signed-in admin, sending anyone else to sign in.
func (server *Server) sessionPage(handler sessionHandler) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		signedIn, err := server.signedIn(request)
		if errors.Is(err, store.ErrUnauthorised) {
			http.Redirect(response, request, "/admin/sign-in", http.StatusSeeOther)
			return
		}
		if err != nil {
			server.renderFailure(response)
			return
		}
		handler(response, request, signedIn)
	}
}

// sessionCeremony admits a passkey ceremony request from any signed-in admin, answering anyone else in JSON.
func (server *Server) sessionCeremony(handler sessionHandler) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		signedIn, err := server.signedIn(request)
		if errors.Is(err, store.ErrUnauthorised) {
			writeJSONError(response, http.StatusUnauthorized, "signed_out", "You are signed out. Sign in again.")
			return
		}
		if err != nil {
			writeCeremonyFailure(response, err)
			return
		}
		handler(response, request, signedIn)
	}
}

func (server *Server) today() time.Time {
	return server.now().UTC()
}
