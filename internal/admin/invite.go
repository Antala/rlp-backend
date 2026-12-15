package admin

import (
	"context"
	"net/url"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
	"github.com/Antala/rlp-backend/internal/store"
)

const inviteLifetime = 24 * time.Hour

// Invite records an invitation, valid for 24 hours, for someone to become an admin with these roles, and returns its one-time URL on the dashboard.
// It is the only way to create an admin, so no admin can grant a role through the dashboard.
func Invite(ctx context.Context, rows *store.Store, name string, roles []Role, dashboard *url.URL, now time.Time) (string, error) {
	token := newInviteToken()
	names := make([]string, len(roles))
	for index, role := range roles {
		names[index] = string(role)
	}
	if err := rows.CreateInvite(ctx, name, names, credential.Hash(token), now.Add(inviteLifetime)); err != nil {
		return "", err
	}
	if err := rows.AppendAudit(ctx, 0, "admin-invite", name, now.UTC()); err != nil {
		return "", err
	}
	return dashboard.JoinPath("admin", "invite", token).String(), nil
}
