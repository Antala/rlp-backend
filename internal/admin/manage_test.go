package admin

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

func (f *fixture) adminOf(t *testing.T, session string) store.Admin {
	t.Helper()
	signedIn, err := f.rows.Session(t.Context(), credential.Hash(session), f.clock.Now(), sessionIdleLimit)
	if err != nil {
		t.Fatal(err)
	}
	return signedIn.Admin
}

func (f *fixture) expectLastAudit(t *testing.T, action, target string) {
	t.Helper()
	entries, err := f.rows.AuditLog(t.Context(), 1)
	if err != nil || len(entries) != 1 || entries[0].Action != action || entries[0].Target != target || entries[0].Admin != "" {
		t.Errorf("audit log %+v (%v), want %s of %s from the command line", entries, err, action, target)
	}
}

func TestManageRemovedAdminIsSignedOutAndTheirPasskeyNoLongerSignsIn(t *testing.T) {
	f := newFixture(t)
	f.signIn(t, RoleOperator)
	passkey, session := f.register(t, f.invite(t, RoleOperator))
	admin := f.adminOf(t, session)

	if err := Remove(t.Context(), f.rows, admin.ID, false, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	expectRedirect(t, f.get(t, "/admin/", session), "/admin/sign-in")
	expectStatus(t, f.signInWith(t, passkey), http.StatusUnauthorized)
	f.expectLastAudit(t, "admin-remove", adminTarget(admin.ID))
}

func TestManageRemoveRefusesTheLastHolderOfARoleUnlessAllowed(t *testing.T) {
	f := newFixture(t)
	f.signIn(t, RoleOperator)
	session := f.signIn(t, RoleOperator, RolePrivacyOfficer)
	admin := f.adminOf(t, session)

	err := Remove(t.Context(), f.rows, admin.ID, false, f.clock.Now())

	if !errors.Is(err, store.ErrLastHolder) {
		t.Fatalf("error = %v, want the last holder refused", err)
	}
	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)
	if err := Remove(t.Context(), f.rows, admin.ID, true, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	expectRedirect(t, f.get(t, "/admin/", session), "/admin/sign-in")
}

func TestManageSetRolesSignsTheAdminOutAndTheirNextSignInHasTheNewRoles(t *testing.T) {
	f := newFixture(t)
	f.signIn(t, RoleOperator)
	passkey, session := f.register(t, f.invite(t, RoleOperator))
	admin := f.adminOf(t, session)

	if err := SetRoles(t.Context(), f.rows, admin.ID, []Role{RoleGuardian, RoleDataSteward}, false, f.clock.Now()); err != nil {
		t.Fatal(err)
	}

	f.expectLastAudit(t, "admin-roles", adminTarget(admin.ID)+": guardian,data-steward")
	expectRedirect(t, f.get(t, "/admin/", session), "/admin/sign-in")
	signedIn := f.signInWith(t, passkey)
	expectStatus(t, signedIn, http.StatusOK)
	if roles := f.adminOf(t, sessionFrom(t, signedIn)).Roles; !slices.Equal(roles, []string{"guardian", "data-steward"}) {
		t.Errorf("roles = %v, want guardian and data steward", roles)
	}
}

func TestManageSetRolesRefusesToTakeARoleFromItsLastHolderUnlessAllowed(t *testing.T) {
	f := newFixture(t)
	session := f.signIn(t, RolePrivacyOfficer)
	admin := f.adminOf(t, session)

	err := SetRoles(t.Context(), f.rows, admin.ID, []Role{RoleGuardian}, false, f.clock.Now())

	if !errors.Is(err, store.ErrLastHolder) {
		t.Fatalf("error = %v, want the last holder refused", err)
	}
	expectStatus(t, f.get(t, "/admin/", session), http.StatusOK)
	if err := SetRoles(t.Context(), f.rows, admin.ID, []Role{RoleGuardian}, true, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}
