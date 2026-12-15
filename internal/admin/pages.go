package admin

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Antala/rlp-backend/internal/enrolment"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/store"
)

const auditPageLength = 500

func (server *Server) overview(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	overview, err := server.rows.Overview(request.Context())
	if err != nil {
		server.renderFailure(response)
		return
	}
	tallies := []tallyTable{
		{"Recordings by text status", overview.ByTextStatus},
		{"Recordings by variety", overview.ByVariety},
		{"Recordings by scope the speaker allows", overview.ByScope},
	}
	// Hide small counts from an admin who is only a guardian, as a count below 5 can point at a person.
	hideSmall := !holdsAny(admin.Roles, []Role{RoleOperator, RoleDataSteward, RolePrivacyOfficer})
	server.render(response, http.StatusOK, "overview", view{Title: "Overview", Admin: &admin, Content: struct {
		Overview  store.Overview
		Tallies   []tallyTable
		HideSmall bool
	}{overview, tallies, hideSmall}})
}

type tallyTable struct {
	Caption string
	Rows    []store.Tally
}

func (server *Server) devices(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	server.renderDevices(response, request, admin, http.StatusOK, "")
}

func (server *Server) renderDevices(response http.ResponseWriter, request *http.Request, admin store.Admin, status int, problem string) {
	devices, err := server.rows.Devices(request.Context())
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, status, "devices", view{Title: "Devices", Admin: &admin, Error: problem, Content: devices})
}

const labelProblem = "A label is 1 to 64 printable characters, such as “Phone 3”."

func (server *Server) enrolDevice(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	label := strings.TrimSpace(request.PostFormValue("label"))
	if !enrolment.IsLabel(label) {
		server.renderDevices(response, request, admin, http.StatusBadRequest, labelProblem)
		return
	}
	text, err := enrolment.New(request.Context(), server.rows, label, server.publicURL, server.now())
	if err != nil {
		server.renderFailure(response)
		return
	}
	if err := server.audit(request.Context(), admin.ID, "device-enrol", label); err != nil {
		server.renderFailure(response)
		return
	}
	server.renderJoin(response, admin, "Join a new phone: "+label, text)
}

func (server *Server) reenrolDevice(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	device, found := pathID(request)
	if !found {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	text, err := enrolment.ForDevice(request.Context(), server.rows, store.DeviceID(device), server.publicURL, server.now())
	if errors.Is(err, store.ErrDeviceUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	if err := server.audit(request.Context(), admin.ID, "device-reenrol", strconv.FormatInt(device, 10)); err != nil {
		server.renderFailure(response)
		return
	}
	server.renderJoin(response, admin, fmt.Sprintf("Rejoin device %d", device), text)
}

// renderJoin shows a join text once, as a QR code and as text to paste.
func (server *Server) renderJoin(response http.ResponseWriter, admin store.Admin, title, text string) {
	image, err := qrImage(text)
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, http.StatusOK, "join", view{Title: title, Admin: &admin, Content: map[string]any{"Text": text, "Image": image}})
}

func (server *Server) relabelDevice(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	device, found := pathID(request)
	if !found {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	label := strings.TrimSpace(request.PostFormValue("label"))
	if !enrolment.IsLabel(label) {
		server.renderDevices(response, request, admin, http.StatusBadRequest, labelProblem)
		return
	}
	err := server.rows.RelabelDevice(request.Context(), store.DeviceID(device), label)
	if errors.Is(err, store.ErrDeviceUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.auditThenRedirect(response, request, admin, "device-label", strconv.FormatInt(device, 10), "/admin/devices")
}

func (server *Server) revokeDevice(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	device, found := pathID(request)
	if !found {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	if err := server.rows.RevokeDevice(request.Context(), store.DeviceID(device), server.today()); err != nil {
		server.renderFailure(response)
		return
	}
	server.auditThenRedirect(response, request, admin, "device-revoke", strconv.FormatInt(device, 10), "/admin/devices")
}

// withdrawalProgress is a withdrawal as the page words each stage.
type withdrawalProgress struct {
	Speaker     string
	WithdrawnOn string
	Server      string
	Snapshots   string
	Backups     string
}

func describeWithdrawal(withdrawal store.Withdrawal, today string) withdrawalProgress {
	progress := withdrawalProgress{Speaker: withdrawal.Speaker, WithdrawnOn: withdrawal.WithdrawnOn}
	switch withdrawal.BlobsPending {
	case 0:
		progress.Server = "done"
	case 1:
		progress.Server = "1 file to delete"
	default:
		progress.Server = fmt.Sprintf("%d files to delete", withdrawal.BlobsPending)
	}
	if withdrawal.Snapshots == 0 {
		progress.Snapshots = "none held"
	} else {
		progress.Snapshots = fmt.Sprintf("%d of %d destroyed", withdrawal.SnapshotsDestroyed, withdrawal.Snapshots)
	}
	// Days are YYYY-MM-DD, so they compare as strings.
	if withdrawal.BackupsAgeOutOn <= today {
		progress.Backups = "done on " + withdrawal.BackupsAgeOutOn
	} else {
		progress.Backups = "on " + withdrawal.BackupsAgeOutOn
	}
	return progress
}

func (server *Server) withdrawals(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	server.renderWithdrawals(response, request, admin, http.StatusOK, "")
}

func (server *Server) renderWithdrawals(response http.ResponseWriter, request *http.Request, admin store.Admin, status int, problem string) {
	withdrawals, err := server.rows.Withdrawals(request.Context())
	if err != nil {
		server.renderFailure(response)
		return
	}
	today := server.today().Format(time.DateOnly)
	progress := make([]withdrawalProgress, len(withdrawals))
	for index, withdrawal := range withdrawals {
		progress[index] = describeWithdrawal(withdrawal, today)
	}
	server.render(response, status, "withdrawals", view{Title: "Withdrawals", Admin: &admin, Error: problem, Content: progress})
}

func (server *Server) withdrawSpeaker(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	speaker := strings.TrimSpace(request.PostFormValue("speaker"))
	if !record.IsSpeakerID(speaker) {
		server.renderWithdrawals(response, request, admin, http.StatusBadRequest, "A speaker number is spk- and six digits or letters a to f, such as spk-3fa29c.")
		return
	}
	if err := server.rows.WithdrawSpeaker(request.Context(), speaker, server.today()); err != nil {
		server.renderFailure(response)
		return
	}
	server.finishWithdrawals(request.Context())
	server.auditThenRedirect(response, request, admin, "speaker-withdraw", speaker, "/admin/withdrawals")
}

func (server *Server) snapshots(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	snapshots, err := server.rows.Snapshots(request.Context())
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, http.StatusOK, "snapshots", view{Title: "Snapshots", Admin: &admin, Content: snapshots})
}

func (server *Server) markSnapshotDestroyed(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	snapshot, found := pathID(request)
	if !found {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such snapshot.")
		return
	}
	err := server.rows.MarkSnapshotDestroyed(request.Context(), snapshot, server.today())
	if errors.Is(err, store.ErrSnapshotUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such snapshot.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.auditThenRedirect(response, request, admin, "snapshot-destroyed", strconv.FormatInt(snapshot, 10), "/admin/snapshots")
}

func (server *Server) breaches(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	server.renderBreaches(response, request, admin, http.StatusOK, "")
}

func (server *Server) renderBreaches(response http.ResponseWriter, request *http.Request, admin store.Admin, status int, problem string) {
	breaches, err := server.rows.Breaches(request.Context())
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, status, "breaches", view{Title: "Breach log", Admin: &admin, Error: problem, Content: breaches})
}

const summaryLimit = 2000

func (server *Server) recordBreach(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	noticed, err := time.Parse(time.DateOnly, request.PostFormValue("noticed_on"))
	if err != nil || noticed.After(server.today()) {
		server.renderBreaches(response, request, admin, http.StatusBadRequest, "The day noticed must be a date no later than today.")
		return
	}
	summary := strings.TrimSpace(request.PostFormValue("summary"))
	if summary == "" || utf8.RuneCountInString(summary) > summaryLimit {
		server.renderBreaches(response, request, admin, http.StatusBadRequest, "A summary is 1 to 2,000 characters.")
		return
	}
	breach, err := server.rows.RecordBreach(request.Context(), admin.ID, noticed.Format(time.DateOnly), summary, server.today())
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.auditThenRedirect(response, request, admin, "breach-recorded", strconv.FormatInt(breach, 10), "/admin/breaches")
}

func (server *Server) auditLog(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	entries, err := server.rows.AuditLog(request.Context(), auditPageLength)
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, http.StatusOK, "audit", view{Title: "Audit log", Admin: &admin, Content: entries})
}

// auditThenRedirect records a completed action and returns the browser to the page it came from.
func (server *Server) auditThenRedirect(response http.ResponseWriter, request *http.Request, admin store.Admin, action, target, location string) {
	if err := server.audit(request.Context(), admin.ID, action, target); err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, location, http.StatusSeeOther)
}

// pathID reads the {id} path segment as a positive number.
func pathID(request *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}
