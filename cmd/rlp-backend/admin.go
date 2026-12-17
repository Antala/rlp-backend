package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/Antala/rlp-backend/internal/admin"
	"github.com/Antala/rlp-backend/internal/store"
)

// adminCommand runs an admin subcommand. Inviting is the only way to make an admin.
func adminCommand(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	if len(arguments) == 0 {
		return fmt.Errorf("%w: the admin commands are invite, invites, revoke-invite, list, remove and roles", errUsage)
	}
	switch arguments[0] {
	case "invite":
		return adminInvite(ctx, arguments[1:], getenv, output)
	case "invites":
		return adminInvites(ctx, arguments[1:], getenv, output)
	case "revoke-invite":
		return adminRevokeInvite(ctx, arguments[1:], getenv, output)
	case "list":
		return adminList(ctx, arguments[1:], getenv, output)
	case "remove":
		return adminRemove(ctx, arguments[1:], getenv, output)
	case "roles":
		return adminRoles(ctx, arguments[1:], getenv, output)
	default:
		return fmt.Errorf("%w: the admin commands are invite, invites, revoke-invite, list, remove and roles", errUsage)
	}
}

func adminInvite(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("admin invite", flag.ContinueOnError)
	name := flags.String("name", "", "how the dashboard names the admin")
	roleList := flags.String("role", "", "comma-separated roles: operator, data-steward, privacy-officer, guardian")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if length := utf8.RuneCountInString(*name); length < 1 || length > 64 {
		return fmt.Errorf("%w: --name must be 1 to 64 characters", errUsage)
	}
	roles, err := admin.ParseRoles(*roleList)
	if err != nil {
		return fmt.Errorf("%w: --role: %v", errUsage, err)
	}
	dashboard, err := dashboardURL(getenv)
	if err != nil {
		return err
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	invitation, err := admin.Invite(ctx, rows, *name, roles, dashboard, time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, invitation)
	return err
}

func adminInvites(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	if err := parseFlags(flag.NewFlagSet("admin invites", flag.ContinueOnError), arguments); err != nil {
		return err
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	invites, err := rows.OpenInvites(ctx, time.Now())
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "INVITE\tNAME\tROLES\tINVITED")
	for _, listed := range invites {
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\n", listed.ID, listed.Name, strings.Join(listed.Roles, ","), listed.InvitedOn)
	}
	return table.Flush()
}

func adminRevokeInvite(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("admin revoke-invite", flag.ContinueOnError)
	id := flags.Int64("id", 0, "the invitation's number, as admin invites shows it")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if *id <= 0 {
		return fmt.Errorf("%w: give the invitation's number with --id, as admin invites shows it", errUsage)
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	now := time.Now()
	invites, err := rows.OpenInvites(ctx, now)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(invites, func(invite store.InviteSummary) bool { return invite.ID == store.InviteID(*id) })
	if index < 0 {
		return store.ErrInviteUnknown
	}
	if err := admin.RevokeInvite(ctx, rows, invites[index], now); err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, "revoked invitation", *id)
	return err
}

func adminList(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	if err := parseFlags(flag.NewFlagSet("admin list", flag.ContinueOnError), arguments); err != nil {
		return err
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	admins, err := rows.Admins(ctx)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ADMIN\tNAME\tROLES\tINVITED")
	for _, listed := range admins {
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\n", listed.ID, listed.Name, strings.Join(listed.Roles, ","), listed.InvitedOn)
	}
	return table.Flush()
}

func adminRemove(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("admin remove", flag.ContinueOnError)
	id := flags.Int64("id", 0, "the admin's number, as admin list shows it")
	allowLast := flags.Bool("allow-last", false, "remove the admin even when no other admin holds one of their roles")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if *id <= 0 {
		return fmt.Errorf("%w: give the admin's number with --id, as admin list shows it", errUsage)
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	if err := admin.Remove(ctx, rows, store.AdminID(*id), *allowLast, time.Now()); err != nil {
		return explainLastHolder(err)
	}
	_, err = fmt.Fprintln(output, "removed admin", *id)
	return err
}

func adminRoles(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("admin roles", flag.ContinueOnError)
	id := flags.Int64("id", 0, "the admin's number, as admin list shows it")
	roleList := flags.String("role", "", "the admin's new roles, comma-separated, replacing those they hold")
	allowLast := flags.Bool("allow-last", false, "take a role away even when no other admin holds it")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if *id <= 0 {
		return fmt.Errorf("%w: give the admin's number with --id, as admin list shows it", errUsage)
	}
	roles, err := admin.ParseRoles(*roleList)
	if err != nil {
		return fmt.Errorf("%w: --role: %v", errUsage, err)
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	if err := admin.SetRoles(ctx, rows, store.AdminID(*id), roles, *allowLast, time.Now()); err != nil {
		return explainLastHolder(err)
	}
	_, err = fmt.Fprintf(output, "admin %d now has %s\n", *id, *roleList)
	return err
}

func explainLastHolder(err error) error {
	if errors.Is(err, store.ErrLastHolder) {
		return fmt.Errorf("%w; pass --allow-last to leave the server without one", err)
	}
	return err
}
