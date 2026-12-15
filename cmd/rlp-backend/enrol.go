package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Antala/rlp-backend/internal/credential"
)

// enrol prints the join text a phone redeems, as the dashboard's QR code holds it.
func enrol(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("enrol", flag.ContinueOnError)
	label := flags.String("label", "", `the device's label, such as "Phone 3", never a person's name`)
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if !isLabel(*label) {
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

	code := credential.NewEnrolmentCode()
	if err := rows.CreateEnrolment(ctx, *label, credential.Hash(code), time.Now().Add(time.Hour)); err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(struct {
		RLP  int    `json:"rlp"`
		URL  string `json:"url"`
		Code string `json:"code"`
	}{1, publicURL, code})
}

func isLabel(label string) bool {
	length := utf8.RuneCountInString(label)
	if length < 1 || length > 64 {
		return false
	}
	for _, character := range label {
		if !unicode.IsPrint(character) {
			return false
		}
	}
	return true
}
