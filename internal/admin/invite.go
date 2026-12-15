package admin

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

const inviteLifetime = 24 * time.Hour

// Invite records an invitation, valid for 24 hours, for someone to become an admin with these roles, and returns its one-time URL on the dashboard.
// It is the only way to create an admin, so no admin can grant a role through the dashboard.
func Invite(ctx context.Context, rows *store.Store, name string, roles []Role, dashboard *url.URL, now time.Time) (string, error) {
	token := newInviteToken()
	if err := rows.CreateInvite(ctx, name, roleNames(roles), credential.Hash(token), now.UTC(), now.Add(inviteLifetime)); err != nil {
		return "", err
	}
	if err := rows.AppendAudit(ctx, 0, "admin-invite", name, now.UTC()); err != nil {
		return "", err
	}
	return dashboard.JoinPath("admin", "invite", token).String(), nil
}

// Remove deletes an admin's passkeys and sessions, so their next request is signed out, and records it in the audit log.
// It fails with store.ErrAdminUnknown for an unknown or removed admin, and, unless allowLast, with store.ErrLastHolder when no other admin holds one of their roles.
func Remove(ctx context.Context, rows *store.Store, admin store.AdminID, allowLast bool, now time.Time) error {
	return rows.RemoveAdmin(ctx, admin, allowLast, store.Audit{Action: "admin-remove", Target: adminTarget(admin), Day: now.UTC()})
}

// SetRoles replaces an admin's roles and ends their sessions, so they next sign in with the new roles, and records it in the audit log.
// It fails with store.ErrAdminUnknown for an unknown or removed admin, and, unless allowLast, with store.ErrLastHolder when it takes away a role no other admin holds.
func SetRoles(ctx context.Context, rows *store.Store, admin store.AdminID, roles []Role, allowLast bool, now time.Time) error {
	names := roleNames(roles)
	target := adminTarget(admin) + ": " + strings.Join(names, ",")
	return rows.SetAdminRoles(ctx, admin, names, allowLast, store.Audit{Action: "admin-roles", Target: target, Day: now.UTC()})
}
