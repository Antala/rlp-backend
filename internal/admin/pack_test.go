package admin

import (
	"bytes"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/packtest"
)

// upload posts archive as the pack field of a multipart form, as the dashboard's upload form does.
func (f *fixture) upload(t *testing.T, session string, archive []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("pack", "made-up.zip")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(archive)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/admin/pack", &body)
	request.Host = host
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Origin", origin)
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	response := httptest.NewRecorder()
	f.server.ServeHTTP(response, request)
	return response
}

func versionOf(version string) packtest.Pack {
	pack := packtest.Valid()
	pack.Manifest["version"] = version
	return pack
}

func (f *fixture) expectLiveVersion(t *testing.T, version string) {
	t.Helper()
	live := f.packs.Current()
	switch {
	case live == nil && version != "":
		t.Errorf("no pack is live, want %s", version)
	case live != nil && live.Pack.Version != version:
		t.Errorf("version %s is live, want %q", live.Pack.Version, version)
	}
}

func TestPackPageSaysWhenNoPackIsLive(t *testing.T) {
	f := newFixture(t)

	response := f.get(t, "/admin/pack", f.signIn(t, RolePrivacyOfficer))

	expectStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), "No language pack is published") {
		t.Errorf("page:\n%s", response.Body.String())
	}
}

func TestPackOfficerPublishesAValidZip(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)

	response := f.upload(t, session, versionOf("v1").Zip(t))

	expectRedirect(t, response, "/admin/pack")
	f.expectLiveVersion(t, "v1")
	expectAudit(t, f, "pack-published", "made-up v1")
	page := f.get(t, "/admin/pack", session).Body.String()
	expectRow(t, page, "Language", "made-up")
	expectRow(t, page, "Version", "v1")
	expectRow(t, page, "Format", "1")
	expectRow(t, page, "Consent explanation version", "made-up-1")
	expectRow(t, page, "Files", "4")
	if !strings.Contains(page, "https://rlp.example/v1/pack/pack.json") {
		t.Errorf("the page does not give the pack's address:\n%s", page)
	}
}

func TestPackAnInvalidZipIsRefusedSayingWhyAndTheOldPackStaysLive(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)
	expectRedirect(t, f.upload(t, session, versionOf("v1").Zip(t)), "/admin/pack")
	broken := versionOf("v2")
	delete(broken.Manifest["prompts"].([]any)[0].(map[string]any)["picture"].(map[string]any), "credit")
	broken.Manifest["prompts"].([]any)[1].(map[string]any)["id"] = "door"
	broken.Files["pictures/door.jpg"] = []byte("made-up picture byteZ")

	response := f.upload(t, session, broken.Zip(t))

	expectStatus(t, response, http.StatusUnprocessableEntity)
	page := html.UnescapeString(response.Body.String())
	for _, want := range []string{"prompts[door].picture.credit", "prompt id door is used twice", "pictures/door.jpg: does not match"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say %q:\n%s", want, page)
		}
	}
	expectRow(t, page, "Version", "v1")
	f.expectLiveVersion(t, "v1")
	expectAudit(t, f, "pack-refused", "made-up v2")
}

func TestPackAZipWithAnUnlistedFileIsRefusedWithoutNamingIt(t *testing.T) {
	f := newFixture(t)
	pack := versionOf("v1")
	pack.Files["recordings/spk-0a0b0c.wav"] = []byte("made-up audio")

	response := f.upload(t, f.signIn(t, RolePrivacyOfficer), pack.Zip(t))

	expectStatus(t, response, http.StatusUnprocessableEntity)
	expectNotContains(t, response.Body.String(), "spk-0a0b0c", "recordings/")
	if !strings.Contains(response.Body.String(), "not listed") {
		t.Errorf("page:\n%s", response.Body.String())
	}
	f.expectLiveVersion(t, "")
	expectAudit(t, f, "pack-refused", "made-up v1")
	f.expectNoAuditNaming(t, "spk-0a0b0c")
}

func (f *fixture) expectNoAuditNaming(t *testing.T, secret string) {
	t.Helper()
	entries, err := f.rows.AuditLog(t.Context(), 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Target, secret) {
			t.Errorf("audit entry %+v names %s", entry, secret)
		}
	}
}

func TestPackAnUnsafeOrNonZipUploadIsRefusedAndAudited(t *testing.T) {
	cases := map[string][]byte{
		"not a zip": []byte("made-up bytes that are not a zip"),
		"zip slip":  packtest.Zip(t, map[string][]byte{"../spk-0a0b0c.wav": []byte("x")}),
		"empty":     nil,
	}
	for name, archive := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)

			response := f.upload(t, f.signIn(t, RolePrivacyOfficer), archive)

			expectStatus(t, response, http.StatusUnprocessableEntity)
			expectNotContains(t, response.Body.String(), "spk-0a0b0c")
			f.expectLiveVersion(t, "")
			expectAudit(t, f, "pack-refused", "")
		})
	}
}

func TestPackAFormWithoutAFileIsRefusedAndAudited(t *testing.T) {
	f := newFixture(t)

	response := f.post(t, "/admin/pack", f.signIn(t, RolePrivacyOfficer), nil)

	expectStatus(t, response, http.StatusUnprocessableEntity)
	expectAudit(t, f, "pack-refused", "")
}

func TestPackAnOversizeUploadIsRefusedAndAudited(t *testing.T) {
	f := newFixture(t)

	response := f.upload(t, f.signIn(t, RolePrivacyOfficer), make([]byte, uploadLimit))

	expectStatus(t, response, http.StatusRequestEntityTooLarge)
	f.expectLiveVersion(t, "")
	expectAudit(t, f, "pack-refused", "")
}

func TestPackNothingIsPublishedWhenTheAuditLogFails(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)
	f.failAuditEntries(t)

	response := f.upload(t, session, versionOf("v1").Zip(t))

	expectStatus(t, response, http.StatusInternalServerError)
	f.expectLiveVersion(t, "")
}

func TestPackOtherRolesMayNotPublish(t *testing.T) {
	for _, role := range []Role{RoleOperator, RoleDataSteward, RoleGuardian} {
		f := newFixture(t)

		response := f.upload(t, f.signIn(t, role), versionOf("v1").Zip(t))

		if response.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", role, response.Code)
		}
		f.expectLiveVersion(t, "")
	}
}
