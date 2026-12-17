package admin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"html"
	"image/png"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
)

// givenDeviceAndSnapshot gives the pages that act on device 1 and snapshot 1 something to act on.
func givenDeviceAndSnapshot(t *testing.T, f *fixture) {
	t.Helper()
	f.givenDevice(t, "Phone 1")
	if err := f.rows.RecordSnapshot(context.Background(), start, nil); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) givenDevice(t *testing.T, label string) (store.DeviceID, string) {
	t.Helper()
	token := credential.NewDeviceToken()
	device, err := f.rows.CreateDevice(context.Background(), label, credential.Hash(token), start)
	if err != nil {
		t.Fatal(err)
	}
	return device, token
}

func (f *fixture) givenSpeaker(t *testing.T, device store.DeviceID, speaker record.Speaker) {
	t.Helper()
	if _, err := f.rows.PutSpeaker(context.Background(), device, speaker, start); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) givenRecording(t *testing.T, device store.DeviceID, recording record.Recording) {
	t.Helper()
	if _, err := f.rows.PutRecording(context.Background(), device, recording); err != nil {
		t.Fatal(err)
	}
}

// expectRow checks that the page has a table row headed key with these cells.
func expectRow(t *testing.T, body, key string, cells ...string) {
	t.Helper()
	pattern := `<th scope="row">` + regexp.QuoteMeta(key) + `</th>`
	for _, cell := range cells {
		pattern += `\s*<td>` + regexp.QuoteMeta(cell) + `</td>`
	}
	if !regexp.MustCompile(pattern).MatchString(body) {
		t.Errorf("no row %s %v in:\n%s", key, cells, body)
	}
}

func expectNotContains(t *testing.T, body string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(body, secret) {
			t.Errorf("page contains %q", secret)
		}
	}
}

func expectAudit(t *testing.T, f *fixture, action, target string) {
	t.Helper()
	entries, err := f.rows.AuditLog(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Action == action && entry.Target == target && entry.Admin == "Made-up Admin" {
			return
		}
	}
	t.Errorf("no audit entry %s %s in %+v", action, target, entries)
}

func TestOverviewShowsAggregatesAndNoRecordingText(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")
	speaker := recordtest.Speaker()
	f.givenSpeaker(t, device, speaker)
	checker := recordtest.Speaker()
	checker.Variety = "eky"
	checker.Scopes = []string{"share"}
	f.givenSpeaker(t, device, checker)
	var recordings []record.Recording
	for index := range 3 {
		recording := recordtest.Recording(speaker.Speaker)
		recording.Text = "A made-up private sentence " + strconv.Itoa(index)
		recording.DurationSeconds = 1800
		f.givenRecording(t, device, recording)
		recordings = append(recordings, recording)
	}
	correction := "A made-up private correction"
	validation := recordtest.Validation(recordings[0].ID, checker.Speaker)
	validation.Verdict = "bad"
	validation.CorrectedText = &correction
	if _, err := f.rows.PutValidation(context.Background(), device, validation); err != nil {
		t.Fatal(err)
	}

	response := f.get(t, "/admin/", f.signIn(t, RoleDataSteward))

	expectStatus(t, response, http.StatusOK)
	body := response.Body.String()
	expectRow(t, body, "Speakers", "2")
	expectRow(t, body, "Recordings", "3")
	expectRow(t, body, "Hours", "1.5")
	expectRow(t, body, "transcribed", "3", "1.5")
	expectRow(t, body, "kyu", "3", "1.5")
	expectRow(t, body, "training", "3", "1.5")
	expectRow(t, body, "bad", "1")
	expectNotContains(t, body, "A made-up", speaker.Speaker, checker.Speaker, recordings[0].ID, "Phone 1")
}

// givenVarieties stores, for each variety in order, a speaker with the scopes given and that many half-hour recordings,
// and returns the device, the speakers and the first recording of each.
func givenVarieties(t *testing.T, f *fixture, varieties []varietyRecordings) (store.DeviceID, []record.Speaker, []record.Recording) {
	t.Helper()
	device, _ := f.givenDevice(t, "Phone 1")
	var speakers []record.Speaker
	var firsts []record.Recording
	for _, variety := range varieties {
		speaker := recordtest.Speaker()
		speaker.Variety = variety.name
		if variety.scopes != nil {
			speaker.Scopes = variety.scopes
		}
		f.givenSpeaker(t, device, speaker)
		speakers = append(speakers, speaker)
		for index := range variety.recordings {
			recording := recordtest.Recording(speaker.Speaker)
			recording.DurationSeconds = 1800
			f.givenRecording(t, device, recording)
			if index == 0 {
				firsts = append(firsts, recording)
			}
		}
	}
	return device, speakers, firsts
}

type varietyRecordings struct {
	name       string
	recordings int
	scopes     []string
}

// guardianVarieties seeds speakers 3, recordings 23 (11.5 hours), kyu 8 (4 hours), eky 13 (6.5 hours), abc 2 (1 hour), training 21 (10.5 hours) and share 23.
var guardianVarieties = []varietyRecordings{{"kyu", 8, nil}, {"eky", 13, nil}, {"abc", 2, []string{"phrasebook", "share"}}}

func TestOverviewShowsAGuardianOnlyTheTotalsRoundedToFiveAndHoursToTheHour(t *testing.T) {
	f := newFixture(t)
	device, speakers, recordings := givenVarieties(t, f, guardianVarieties)
	validation := recordtest.Validation(recordings[0].ID, speakers[1].Speaker)
	if _, err := f.rows.PutValidation(context.Background(), device, validation); err != nil {
		t.Fatal(err)
	}

	body := f.get(t, "/admin/", f.signIn(t, RoleGuardian)).Body.String()

	expectRow(t, body, "Speakers", "fewer than 5")
	expectRow(t, body, "Withdrawn", "0")
	expectRow(t, body, "Recordings", "25")
	expectRow(t, body, "With audio received", "0")
	expectRow(t, body, "Hours", "12")
	expectRow(t, body, "Checks", "fewer than 5")
	keys := regexp.MustCompile(`<th scope="row">([^<]*)</th>`).FindAllStringSubmatch(body, -1)
	var shown []string
	for _, key := range keys {
		shown = append(shown, key[1])
	}
	if want := []string{"Speakers", "Withdrawn", "Recordings", "With audio received", "Hours", "Checks"}; !slices.Equal(shown, want) {
		t.Errorf("rows %v; want only the totals %v", shown, want)
	}
	expectNotContains(t, body, "<caption>Recordings by", "kyu", "eky", "abc", "transcribed", "phrasebook", "training", "share", "with a correction")
}

func TestOverviewShowsAGuardianNoExactSmallOrUnroundedCount(t *testing.T) {
	f := newFixture(t)
	givenVarieties(t, f, guardianVarieties)

	body := f.get(t, "/admin/", f.signIn(t, RoleGuardian)).Body.String()

	rows := regexp.MustCompile(`<th scope="row">([^<]*)</th>((?:\s*<td>[^<]*</td>)*)`).FindAllStringSubmatch(body, -1)
	if len(rows) == 0 {
		t.Fatalf("no rows in:\n%s", body)
	}
	cell := regexp.MustCompile(`<td>([^<]*)</td>`)
	for _, row := range rows {
		cells := cell.FindAllStringSubmatch(row[2], -1)
		for index, match := range cells {
			value := match[1]
			if row[1] == "Hours" || index == 1 {
				expectWholeHoursOrHidden(t, row[1], value)
				continue
			}
			expectRoundedCount(t, row[1], value)
		}
	}
}

func expectRoundedCount(t *testing.T, key, value string) {
	t.Helper()
	if value == "fewer than 5" {
		return
	}
	count, err := strconv.Atoi(value)
	if err != nil || count%5 != 0 {
		t.Errorf("row %s shows count %q, not a multiple of 5 or \"fewer than 5\"", key, value)
	}
}

func expectWholeHoursOrHidden(t *testing.T, key, value string) {
	t.Helper()
	if value == "hidden" {
		return
	}
	if _, err := strconv.Atoi(value); err != nil {
		t.Errorf("row %s shows hours %q, not whole hours or \"hidden\"", key, value)
	}
}

func TestOverviewShowsExactCountsToAnAdminWhoIsNotOnlyAGuardian(t *testing.T) {
	f := newFixture(t)
	givenVarieties(t, f, guardianVarieties)

	body := f.get(t, "/admin/", f.signIn(t, RoleGuardian, RolePrivacyOfficer)).Body.String()

	expectRow(t, body, "Speakers", "3")
	expectRow(t, body, "Recordings", "23")
	expectRow(t, body, "Hours", "11.5")
	expectRow(t, body, "kyu", "8", "4")
	expectRow(t, body, "eky", "13", "6.5")
	expectRow(t, body, "abc", "2", "1")
	expectRow(t, body, "training", "21", "10.5")
}

func TestOverviewNavigationOffersOnlyTheRolesPages(t *testing.T) {
	f := newFixture(t)

	body := f.get(t, "/admin/", f.signIn(t, RoleGuardian)).Body.String()

	expectNotContains(t, body, `href="/admin/devices"`, `href="/admin/withdrawals"`, `href="/admin/snapshots"`, `href="/admin/breaches"`, `href="/admin/audit"`)
}

func TestDevicesPageListsEachDeviceWithItsUploads(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")
	speaker := recordtest.Speaker()
	f.givenSpeaker(t, device, speaker)
	f.givenRecording(t, device, recordtest.Recording(speaker.Speaker))

	response := f.get(t, "/admin/devices", f.signIn(t, RoleOperator))

	expectStatus(t, response, http.StatusOK)
	expectRow(t, response.Body.String(), "Phone 1", "1", "1", "2026-12-15", "", "")
	expectNotContains(t, response.Body.String(), speaker.Speaker)
}

// joinFrom reads the join text and QR code a page shows, checking the QR code is a PNG.
func joinFrom(t *testing.T, page string) string {
	t.Helper()
	body := html.UnescapeString(page)
	text := regexp.MustCompile(`<pre id="join-text">([^<]*)</pre>`).FindStringSubmatch(body)
	if text == nil {
		t.Fatalf("no join text in:\n%s", body)
	}
	var join struct {
		RLP  int    `json:"rlp"`
		URL  string `json:"url"`
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(text[1]), &join); err != nil || join.RLP != 1 || join.URL != "https://rlp.example" || !credential.IsEnrolmentCode(join.Code) {
		t.Fatalf("join text %q (%v), want version 1, the public URL and a code", text[1], err)
	}
	image := regexp.MustCompile(`<img id="join-qr" src="data:image/png;base64,([A-Za-z0-9+/=]+)"`).FindStringSubmatch(body)
	if image == nil {
		t.Fatalf("no QR code in:\n%s", body)
	}
	content, err := base64.StdEncoding.DecodeString(image[1])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(content)); err != nil {
		t.Fatalf("QR code is not a PNG: %v", err)
	}
	return join.Code
}

func TestDevicesEnrolShowsAJoinCodeForANewDevice(t *testing.T) {
	f := newFixture(t)

	response := f.post(t, "/admin/devices", f.signIn(t, RoleOperator), url.Values{"label": {"Phone 3"}})

	expectStatus(t, response, http.StatusOK)
	code := joinFrom(t, response.Body.String())
	device, err := f.rows.Redeem(context.Background(), credential.Hash(code), []byte("token"), start.Add(59*time.Minute))
	if err != nil {
		t.Fatalf("redeem within the hour: %v", err)
	}
	devices, err := f.rows.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].ID != device || devices[0].Label != "Phone 3" {
		t.Errorf("devices = %+v, want Phone 3", devices)
	}
	expectAudit(t, f, "device-enrol", "Phone 3")
}

func TestDevicesEnrolRefusesABadLabel(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleOperator)

	for _, label := range []string{"", strings.Repeat("x", 65), "Phone\n3"} {
		response := f.post(t, "/admin/devices", session, url.Values{"label": {label}})

		expectStatus(t, response, http.StatusBadRequest)
	}
}

func TestDevicesReenrolGivesTheDeviceANewTokenAndKeepsItsSpeakers(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")
	speaker := recordtest.Speaker()
	f.givenSpeaker(t, device, speaker)

	response := f.post(t, "/admin/devices/"+strconv.FormatInt(int64(device), 10)+"/reenrol", f.signIn(t, RoleOperator), nil)

	expectStatus(t, response, http.StatusOK)
	redeemed, err := f.rows.Redeem(context.Background(), credential.Hash(joinFrom(t, response.Body.String())), []byte("new token"), start)
	if err != nil || redeemed != device {
		t.Fatalf("redeemed device %d (%v), want %d", redeemed, err, device)
	}
	if result, err := f.rows.PutSpeaker(context.Background(), redeemed, speaker, start); err != nil || result != store.Unchanged {
		t.Errorf("speaker after re-enrolment: %s, %v; want unchanged", result, err)
	}
	expectAudit(t, f, "device-reenrol", strconv.FormatInt(int64(device), 10))
}

func TestDevicesReenrolOfAnUnknownDeviceIsNotFound(t *testing.T) {
	f := newFixture(t)

	expectStatus(t, f.post(t, "/admin/devices/42/reenrol", f.signIn(t, RoleOperator), nil), http.StatusNotFound)
	expectStatus(t, f.post(t, "/admin/devices/x/reenrol", f.signIn(t, RoleOperator), nil), http.StatusNotFound)
}

func TestDevicesRelabel(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")

	response := f.post(t, "/admin/devices/1/label", f.signIn(t, RoleOperator), url.Values{"label": {"Phone 7"}})

	expectRedirect(t, response, "/admin/devices")
	devices, err := f.rows.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if devices[0].ID != device || devices[0].Label != "Phone 7" {
		t.Errorf("devices = %+v, want Phone 7", devices)
	}
	expectAudit(t, f, "device-label", "1")
}

func TestDevicesRevokeStopsTheToken(t *testing.T) {
	f := newFixture(t)
	_, token := f.givenDevice(t, "Phone 1")

	response := f.post(t, "/admin/devices/1/revoke", f.signIn(t, RoleOperator), nil)

	expectRedirect(t, response, "/admin/devices")
	if _, err := f.rows.Authenticate(context.Background(), credential.Hash(token), start); err == nil {
		t.Error("the revoked token still authenticates")
	}
	expectAudit(t, f, "device-revoke", "1")
}

func TestWithdrawalsPageShowsHowFarEachWithdrawalHasGone(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")
	speaker := recordtest.Speaker()
	f.givenSpeaker(t, device, speaker)
	for range 2 {
		if err := f.rows.RecordSnapshot(context.Background(), start, []string{speaker.Speaker}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.rows.MarkSnapshotDestroyed(context.Background(), 2, store.Audit{Action: "snapshot-destroyed", Target: "2", Day: start}); err != nil {
		t.Fatal(err)
	}
	if err := f.rows.WithdrawSpeaker(context.Background(), speaker.Speaker, store.Audit{Action: "speaker-withdraw", Target: speaker.Speaker, Day: start}); err != nil {
		t.Fatal(err)
	}

	response := f.get(t, "/admin/withdrawals", f.signIn(t, RoleDataSteward))

	expectStatus(t, response, http.StatusOK)
	expectRow(t, response.Body.String(), speaker.Speaker, "2026-12-15", "1 file to delete", "1 of 2 destroyed; destroy 1", "on 2027-01-14")
	expectNotContains(t, response.Body.String(), `name="speaker"`)
}

func TestWithdrawalsPageNamesTheSnapshotsStillHoldingTheSpeaker(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.SpeakerID()
	for _, speakers := range [][]string{{recordtest.SpeakerID()}, {speaker}} {
		if err := f.rows.RecordSnapshot(context.Background(), start, speakers); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.rows.WithdrawSpeaker(context.Background(), speaker, store.Audit{Action: "speaker-withdraw", Target: speaker, Day: start}); err != nil {
		t.Fatal(err)
	}

	response := f.get(t, "/admin/withdrawals", f.signIn(t, RoleDataSteward))

	expectRow(t, response.Body.String(), speaker, "2026-12-15", "done", "0 of 1 destroyed; destroy 2", "on 2027-01-14")
}

func TestWithdrawalsPageShowsCompletion(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.SpeakerID()
	if err := f.rows.WithdrawSpeaker(context.Background(), speaker, store.Audit{Action: "speaker-withdraw", Target: speaker, Day: start.AddDate(0, 0, -31)}); err != nil {
		t.Fatal(err)
	}

	response := f.get(t, "/admin/withdrawals", f.signIn(t, RolePrivacyOfficer))

	expectRow(t, response.Body.String(), speaker, "2026-11-14", "done", "none held", "done on 2026-12-14")
}

func TestWithdrawalsOfficerWithdrawsAHeldSpeaker(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")
	speaker := recordtest.Speaker()
	f.givenSpeaker(t, device, speaker)
	f.givenRecording(t, device, recordtest.Recording(speaker.Speaker))

	response := f.post(t, "/admin/withdrawals", f.signIn(t, RolePrivacyOfficer), url.Values{"speaker": {speaker.Speaker}})

	expectRedirect(t, response, "/admin/withdrawals")
	overview, err := f.rows.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if overview.Speakers != 0 || overview.Recordings != 0 || overview.Withdrawn != 1 {
		t.Errorf("overview = %+v, want the speaker and recording gone", overview)
	}
	if f.finished != 1 {
		t.Errorf("withdrawals finished %d times, want once", f.finished)
	}
	expectAudit(t, f, "speaker-withdraw", speaker.Speaker)
}

func TestWithdrawalsOfficerWithdrawsASpeakerTheServerNeverHeld(t *testing.T) {
	f := newFixture(t)
	device, _ := f.givenDevice(t, "Phone 1")
	speaker := recordtest.Speaker()

	f.post(t, "/admin/withdrawals", f.signIn(t, RolePrivacyOfficer), url.Values{"speaker": {" " + speaker.Speaker + " "}})

	if _, err := f.rows.PutSpeaker(context.Background(), device, speaker, start); err != store.ErrSpeakerWithdrawn {
		t.Errorf("a later upload: %v, want withdrawn", err)
	}
}

func TestWithdrawalsOfficerWithdrawalRefusesAMalformedNumber(t *testing.T) {
	f := newFixture(t)

	response := f.post(t, "/admin/withdrawals", f.signIn(t, RolePrivacyOfficer), url.Values{"speaker": {"spk-12345"}})

	expectStatus(t, response, http.StatusBadRequest)
	if withdrawals, _ := f.rows.Withdrawals(context.Background()); len(withdrawals) != 0 {
		t.Errorf("withdrawals = %+v, want none", withdrawals)
	}
}

func TestSnapshotsPageListsTheRegisterAndMarksOneDestroyed(t *testing.T) {
	f := newFixture(t)
	if err := f.rows.RecordSnapshot(context.Background(), start, []string{recordtest.SpeakerID(), recordtest.SpeakerID()}); err != nil {
		t.Fatal(err)
	}
	session := f.signIn(t, RoleDataSteward)
	expectRow(t, f.get(t, "/admin/snapshots", session).Body.String(), "1", "2026-12-15", "2", "")
	f.clock.Advance(24 * time.Hour)
	session = f.signIn(t, RoleDataSteward)

	response := f.post(t, "/admin/snapshots/1/destroyed", session, nil)

	expectRedirect(t, response, "/admin/snapshots")
	expectRow(t, f.get(t, "/admin/snapshots", session).Body.String(), "1", "2026-12-15", "2", "2026-12-16")
	expectAudit(t, f, "snapshot-destroyed", "1")
	expectStatus(t, f.post(t, "/admin/snapshots/9/destroyed", session, nil), http.StatusNotFound)
}

func TestBreachLogRecordsAndListsEntries(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)

	response := f.post(t, "/admin/breaches", session, url.Values{"noticed_on": {"2026-12-14"}, "summary": {"A made-up lost laptop"}})

	expectRedirect(t, response, "/admin/breaches")
	expectRow(t, f.get(t, "/admin/breaches", session).Body.String(), "2026-12-14", "2026-12-15", "Made-up Admin", "A made-up lost laptop")
	expectAudit(t, f, "breach-recorded", "1")
}

func TestBreachLogRefusesABadEntry(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)

	for _, form := range []url.Values{
		{"noticed_on": {"14/12/2026"}, "summary": {"A made-up breach"}},
		{"noticed_on": {"2026-12-17"}, "summary": {"A made-up breach"}},
		{"noticed_on": {"2026-12-14"}, "summary": {""}},
		{"noticed_on": {"2026-12-14"}, "summary": {strings.Repeat("x", 2001)}},
	} {
		expectStatus(t, f.post(t, "/admin/breaches", session, form), http.StatusBadRequest)
	}
}

func TestAuditPageListsActions(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RoleDataSteward, RolePrivacyOfficer)
	f.post(t, "/admin/withdrawals", session, url.Values{"speaker": {"spk-0a0b0c"}})

	response := f.get(t, "/admin/audit", session)

	expectRow(t, response.Body.String(), "2026-12-15", "Made-up Admin", "speaker-withdraw", "spk-0a0b0c")
}

func TestDevicesRevokeOfAnUnknownDeviceIsNotFound(t *testing.T) {
	f := newFixture(t)

	response := f.post(t, "/admin/devices/9/revoke", f.signIn(t, RoleOperator), nil)

	expectStatus(t, response, http.StatusNotFound)
}

func TestDevicesRevokeThatCannotBeAuditedFailsAndLeavesTheDevice(t *testing.T) {
	f := newFixture(t)
	_, token := f.givenDevice(t, "Phone 1")
	session := f.signIn(t, RoleOperator)
	f.failAuditEntries(t)

	response := f.post(t, "/admin/devices/1/revoke", session, nil)

	expectStatus(t, response, http.StatusInternalServerError)
	if _, err := f.rows.Authenticate(context.Background(), credential.Hash(token), start); err != nil {
		t.Errorf("token after a refused revoke: %v, want it still authenticating", err)
	}
}
