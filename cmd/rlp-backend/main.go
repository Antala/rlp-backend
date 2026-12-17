// Command rlp-backend receives uploads from rlp-app phones and writes snapshots in the app's export format.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

const usage = `usage: rlp-backend <command> [options]

Commands:
  serve                               run the device API and the dashboard
  enrol --label LABEL                 print a single-use join text for a new phone
  enrol --device ID                   print a single-use join text that rejoins a device, keeping its uploads
  withdraw SPEAKER                    delete everything held from a speaker, as the privacy officer asks
  snapshot --out FILE                 write everything held as an export zip for rlp-asr
  admin invite --name NAME --role R   print a one-time URL to become an admin with roles R, open until the end
                                      of the next day (UTC)
  admin invites                       list each open invitation's number, name, roles and the day it was made
  admin revoke-invite --id N          delete open invitation N, so its URL no longer works
  admin list                          list each admin's number, name, roles and the day they were invited
  admin remove --id N [--allow-last]  delete admin N's passkeys and end their sessions
  admin roles --id N --role R [--allow-last]
                                      replace admin N's roles with R and end their sessions. Each refuses
                                      to leave no admin with a role unless given --allow-last
  backup                              store today's copy of the database and delete those 30 days old
  restore DAY                         replace the database with DAY's backup, then replay later withdrawals;
                                      stop serve first. Without DAY, list the backups
  pack check PATH                     check the language pack in directory or zip PATH, printing each problem;
                                      needs no RLP_DATA

Roles: operator, data-steward, privacy-officer, guardian, comma-separated.

Environment:
  RLP_DATA          directory holding rlp.sqlite, and blobs/ when RLP_BLOB is fs (required)
  RLP_BLOB          where audio, withdrawal markers and backups go: fs (default) or s3
  RLP_S3_ENDPOINT   the S3 service's origin, such as https://s3.fr-par.scw.cloud (s3)
  RLP_S3_REGION     the S3 region, such as fr-par (s3; asked of the service when empty)
  RLP_S3_BUCKET     the bucket, which must exist (s3)
  RLP_S3_ACCESS_KEY, RLP_S3_SECRET_KEY  the S3 credentials (s3)
  RLP_PUBLIC_URL    the URL phones reach the server at (enrol, serve)
  RLP_LISTEN        address the device API listens on (default localhost:8080)
  RLP_ADMIN_LISTEN  address the dashboard listens on (default localhost:8081)
  RLP_ADMIN_URL     the dashboard's origin as admins reach it (default http:// and RLP_ADMIN_LISTEN)
`

// errUsage marks an error in how the command was called, which exits 2 with the usage.
var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(ctx context.Context, arguments []string, getenv func(string) string, output, errorOutput io.Writer) int {
	err := dispatch(ctx, arguments, getenv, output, errorOutput)
	if errors.Is(err, errUsage) {
		fmt.Fprintf(errorOutput, "%v\n\n%s", err, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintf(errorOutput, "rlp-backend: %v\n", err)
		return 1
	}
	return 0
}

func dispatch(ctx context.Context, arguments []string, getenv func(string) string, output, errorOutput io.Writer) error {
	if len(arguments) == 0 {
		return fmt.Errorf("%w: no command", errUsage)
	}
	switch arguments[0] {
	case "serve":
		return serve(ctx, arguments[1:], getenv, errorOutput)
	case "enrol":
		return enrol(ctx, arguments[1:], getenv, output)
	case "snapshot":
		return takeSnapshot(ctx, arguments[1:], getenv)
	case "withdraw":
		return withdraw(ctx, arguments[1:], getenv, output)
	case "backup":
		return takeBackup(ctx, arguments[1:], getenv)
	case "restore":
		return restore(ctx, arguments[1:], getenv, output)
	case "admin":
		return adminCommand(ctx, arguments[1:], getenv, output)
	case "pack":
		return packCommand(arguments[1:], output)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, arguments[0])
	}
}
