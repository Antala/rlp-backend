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
	server.render(response, http.StatusOK, "overview", view{Title: "Overview", Admin: &admin, Content: overviewFor(admin.Roles, overview)})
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
	enrolled := store.Audit{Admin: admin.ID, Action: "device-enrol", Target: label, Day: server.today()}
	text, err := enrolment.New(request.Context(), server.rows, label, server.publicURL, server.now(), enrolled)
	if err != nil {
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
	reenrolled := store.Audit{Admin: admin.ID, Action: "device-reenrol", Target: strconv.FormatInt(device, 10), Day: server.today()}
	text, err := enrolment.ForDevice(request.Context(), server.rows, store.DeviceID(device), server.publicURL, server.now(), reenrolled)
	if errors.Is(err, store.ErrDeviceUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	if err != nil {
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
	relabelled := store.Audit{Admin: admin.ID, Action: "device-label", Target: strconv.FormatInt(device, 10), Day: server.today()}
	err := server.rows.RelabelDevice(request.Context(), store.DeviceID(device), label, relabelled)
	if errors.Is(err, store.ErrDeviceUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, "/admin/devices", http.StatusSeeOther)
}

func (server *Server) revokeDevice(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	device, found := pathID(request)
	if !found {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	revoked := store.Audit{Admin: admin.ID, Action: "device-revoke", Target: strconv.FormatInt(device, 10), Day: server.today()}
	err := server.rows.RevokeDevice(request.Context(), store.DeviceID(device), revoked)
	if errors.Is(err, store.ErrDeviceUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such device.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, "/admin/devices", http.StatusSeeOther)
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
	switch {
	case withdrawal.Snapshots == 0:
		progress.Snapshots = "none held"
	case len(withdrawal.SnapshotsHolding) == 0:
		progress.Snapshots = fmt.Sprintf("%d of %d destroyed", withdrawal.SnapshotsDestroyed, withdrawal.Snapshots)
	default:
		progress.Snapshots = fmt.Sprintf("%d of %d destroyed; destroy %s", withdrawal.SnapshotsDestroyed, withdrawal.Snapshots, joinNumbers(withdrawal.SnapshotsHolding))
	}
	// Days are YYYY-MM-DD, so they compare as strings.
	if withdrawal.BackupsAgeOutOn <= today {
		progress.Backups = "done on " + withdrawal.BackupsAgeOutOn
	} else {
		progress.Backups = "on " + withdrawal.BackupsAgeOutOn
	}
	return progress
}

func joinNumbers(numbers []int64) string {
	words := make([]string, len(numbers))
	for index, number := range numbers {
		words[index] = strconv.FormatInt(number, 10)
	}
	return strings.Join(words, ", ")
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
	withdrawn := store.Audit{Admin: admin.ID, Action: "speaker-withdraw", Target: speaker, Day: server.today()}
	if err := server.rows.WithdrawSpeaker(request.Context(), speaker, withdrawn); err != nil {
		server.renderFailure(response)
		return
	}
	server.finishWithdrawals(request.Context())
	http.Redirect(response, request, "/admin/withdrawals", http.StatusSeeOther)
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
	destroyed := store.Audit{Admin: admin.ID, Action: "snapshot-destroyed", Target: strconv.FormatInt(snapshot, 10), Day: server.today()}
	err := server.rows.MarkSnapshotDestroyed(request.Context(), snapshot, destroyed)
	if errors.Is(err, store.ErrSnapshotUnknown) {
		server.renderMessage(response, http.StatusNotFound, "Not found", "There is no such snapshot.")
		return
	}
	if err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, "/admin/snapshots", http.StatusSeeOther)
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
	recorded := func(breach int64) store.Audit {
		return store.Audit{Admin: admin.ID, Action: "breach-recorded", Target: strconv.FormatInt(breach, 10), Day: server.today()}
	}
	if _, err := server.rows.RecordBreach(request.Context(), admin.ID, noticed.Format(time.DateOnly), summary, server.today(), recorded); err != nil {
		server.renderFailure(response)
		return
	}
	http.Redirect(response, request, "/admin/breaches", http.StatusSeeOther)
}

func (server *Server) auditLog(response http.ResponseWriter, request *http.Request, admin store.Admin) {
	entries, err := server.rows.AuditLog(request.Context(), auditPageLength)
	if err != nil {
		server.renderFailure(response)
		return
	}
	server.render(response, http.StatusOK, "audit", view{Title: "Audit log", Admin: &admin, Content: entries})
}

// pathID reads the {id} path segment as a positive number.
func pathID(request *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}
