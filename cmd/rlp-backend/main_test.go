package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUnknownCommandPrintsUsage(t *testing.T) {
	var output bytes.Buffer

	status := run([]string{"no-such-command"}, &output)

	if status != 2 {
		t.Errorf("status = %d, want 2", status)
	}
	if !strings.Contains(output.String(), "usage: rlp-backend") {
		t.Errorf("output = %q, want usage", output.String())
	}
}
