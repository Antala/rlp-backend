package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"github.com/Antala/rlp-backend/internal/admin"
)

// adminCommand runs an admin subcommand. Inviting is the only way to make an admin.
func adminCommand(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	if len(arguments) == 0 || arguments[0] != "invite" {
		return fmt.Errorf("%w: the admin command is admin invite", errUsage)
	}
	flags := flag.NewFlagSet("admin invite", flag.ContinueOnError)
	name := flags.String("name", "", "how the dashboard names the admin")
	roleList := flags.String("role", "", "comma-separated roles: operator, data-steward, privacy-officer, guardian")
	if err := parseFlags(flags, arguments[1:]); err != nil {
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
