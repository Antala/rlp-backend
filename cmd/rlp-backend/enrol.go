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
	rows, _, release, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer release()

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

// deleteExpiredEnrolmentsOnTick deletes the join codes expired by each tick's time, until ctx ends or ticks closes.
func deleteExpiredEnrolmentsOnTick(ctx context.Context, rows *store.Store, ticks <-chan time.Time, logger *slog.Logger) {
	for {
		var tick time.Time
		select {
		case <-ctx.Done():
			return
		case received, open := <-ticks:
			if !open {
				return
			}
			tick = received
		}
		if err := rows.DeleteExpiredEnrolments(ctx, tick); err != nil && ctx.Err() == nil {
			logger.Error("deleting expired join codes failed")
		}
	}
}
