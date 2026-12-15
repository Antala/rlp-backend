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
  serve                 run the device API
  enrol --label LABEL   create a single-use enrolment and print its join text
  snapshot --out FILE   write everything held as an export zip for rlp-asr

Environment:
  RLP_DATA        directory holding rlp.sqlite and blobs/ (required)
  RLP_PUBLIC_URL  the URL phones reach the server at (enrol)
  RLP_LISTEN      address serve listens on (default localhost:8080)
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
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, arguments[0])
	}
}
