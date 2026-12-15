package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/Antala/rlp-backend/internal/reconcile"
	"github.com/Antala/rlp-backend/internal/record"
)

// withdraw withdraws a speaker on a privacy officer's word, deleting what the server holds from them, as the dashboard's withdrawal does.
func withdraw(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("withdraw", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if err := flags.Parse(arguments); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if flags.NArg() != 1 || !record.IsSpeakerID(flags.Arg(0)) {
		return fmt.Errorf("%w: give one speaker number, such as spk-3fa29c", errUsage)
	}
	speaker := flags.Arg(0)
	rows, blobs, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	today := time.Now().UTC()
	if err := rows.WithdrawSpeaker(ctx, speaker, today); err != nil {
		return err
	}
	if err := rows.AppendAudit(ctx, 0, "speaker-withdraw", speaker, today); err != nil {
		return err
	}
	// A running server's hourly reconcile finishes any deletion that fails here.
	if err := reconcile.DeleteQueued(ctx, rows, blobs); err != nil {
		return err
	}
	if err := reconcile.MarkWithdrawals(ctx, rows, blobs); err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, "withdrawn", speaker)
	return err
}
