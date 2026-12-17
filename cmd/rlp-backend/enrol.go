package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"time"

	"github.com/Antala/rlp-backend/internal/enrolment"
	"github.com/Antala/rlp-backend/internal/store"
)

// enrol prints the join text a phone redeems, as the dashboard's QR code holds it: for a new device, or to rejoin an enrolled one.
func enrol(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("enrol", flag.ContinueOnError)
	label := flags.String("label", "", `a new device's label, such as "Phone 3", never a person's name`)
	device := flags.Int64("device", 0, "an enrolled device to give a new token, keeping what it uploaded")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if (*label == "") == (*device == 0) {
		return fmt.Errorf("%w: give either --label or --device", errUsage)
	}
	if *device == 0 && !enrolment.IsLabel(*label) {
		return fmt.Errorf("%w: --label must be 1 to 64 printable characters", errUsage)
	}
	publicURL, err := required(getenv, "RLP_PUBLIC_URL")
	if err != nil {
		return err
	}
	rows, _, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer rows.Close()

	text, err := issueJoinText(ctx, rows, *label, store.DeviceID(*device), publicURL)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, text)
	return err
}

// issueJoinText enrols a new device with label, or rejoins device when it is not zero, and records it in the audit log.
func issueJoinText(ctx context.Context, rows *store.Store, label string, device store.DeviceID, publicURL string) (string, error) {
	now := time.Now()
	if device == 0 {
		return enrolment.New(ctx, rows, label, publicURL, now, store.Audit{Action: "device-enrol", Target: label, Day: now.UTC()})
	}
	return enrolment.ForDevice(ctx, rows, device, publicURL, now, store.Audit{Action: "device-reenrol", Target: strconv.FormatInt(int64(device), 10), Day: now.UTC()})
}

// deleteExpiredEnrolmentsHourly deletes expired join codes every hour until ctx ends, so that an expiry time is held at most about an hour past it.
func deleteExpiredEnrolmentsHourly(ctx context.Context, rows *store.Store, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := rows.DeleteExpiredEnrolments(ctx, time.Now()); err != nil && ctx.Err() == nil {
			logger.Error("deleting expired join codes failed")
		}
	}
}
