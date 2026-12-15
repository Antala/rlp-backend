package admin

import (
	"bytes"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/Antala/rlp-backend/internal/store"
)

// view is what the layout needs, with a page's own data in Content.
type view struct {
	Title string
	// Admin is nil on the pages shown before signing in.
	Admin *store.Admin
	// Script loads the passkey script.
	Script  bool
	Error   string
	Content any
}

type link struct {
	Path  string
	Title string
	roles []Role
}

var navigation = []link{
	{"/admin/", "Overview", everyRole},
	{"/admin/devices", "Devices", operators},
	{"/admin/withdrawals", "Withdrawals", withdrawalReaders},
	{"/admin/snapshots", "Snapshots", dataStewards},
	{"/admin/breaches", "Breach log", privacyOfficers},
	{"/admin/audit", "Audit log", auditReaders},
}

// Navigation is the links to the pages the signed-in admin may use.
func (v view) Navigation() []link {
	if v.Admin == nil {
		return nil
	}
	var links []link
	for _, candidate := range navigation {
		if holdsAny(v.Admin.Roles, candidate.roles) {
			links = append(links, candidate)
		}
	}
	return links
}

func (v view) Holds(role string) bool {
	return v.Admin != nil && holdsAny(v.Admin.Roles, []Role{Role(role)})
}

var templateFunctions = template.FuncMap{
	"join":  strings.Join,
	"count": showCount,
	"countHours": func(hideSmall bool, count int, seconds float64) string {
		if hideSmall && isSmall(count) {
			return "hidden"
		}
		return hours(seconds)
	},
}

func hours(seconds float64) string {
	return strconv.FormatFloat(math.Round(seconds/36)/100, 'f', -1, 64)
}

func isSmall(count int) bool {
	return count >= 1 && count <= 4
}

// showCount writes a count, or "fewer than 5" for one from 1 to 4 when hideSmall is set.
func showCount(hideSmall bool, count int) string {
	if hideSmall && isSmall(count) {
		return "fewer than 5"
	}
	return strconv.Itoa(count)
}

// parseTemplates pairs the layout with each page.
func parseTemplates() (map[string]*template.Template, error) {
	names, err := fs.Glob(templateFiles, "templates/*.html")
	if err != nil {
		return nil, err
	}
	templates := map[string]*template.Template{}
	for _, name := range names {
		page := strings.TrimSuffix(path.Base(name), ".html")
		if page == "layout" {
			continue
		}
		parsed, err := template.New("layout.html").Funcs(templateFunctions).ParseFS(templateFiles, "templates/layout.html", name)
		if err != nil {
			return nil, err
		}
		templates[page] = parsed
	}
	return templates, nil
}

// render writes a page whole or not at all, so a template failure cannot leave half a page.
func (server *Server) render(response http.ResponseWriter, status int, page string, data view) {
	var buffer bytes.Buffer
	if err := server.templates[page].Execute(&buffer, data); err != nil {
		http.Error(response, "The server failed.", http.StatusInternalServerError)
		return
	}
	response.Header().Set("Content-Type", "text/html; charset=utf-8")
	response.WriteHeader(status)
	buffer.WriteTo(response)
}

func (server *Server) renderMessage(response http.ResponseWriter, status int, title, message string) {
	server.render(response, status, "message", view{Title: title, Content: message})
}

// renderFailure answers an error it does not show, as the error may name a speaker or a key.
func (server *Server) renderFailure(response http.ResponseWriter) {
	server.renderMessage(response, http.StatusInternalServerError, "Something went wrong", "The server failed. Nothing about the request was logged; try again, and tell the operator if it keeps failing.")
}
