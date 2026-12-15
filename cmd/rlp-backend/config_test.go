package main

import (
	"strings"
	"testing"
)

func TestBlobStoreIsTheFileSystemByDefault(t *testing.T) {
	env := newEnvironment(t)
	env["RLP_BLOB"] = "fs"

	if status, _, errorOutput := runCommand(t, env, "backup"); status != 0 {
		t.Errorf("status %d: %s", status, errorOutput)
	}
}

func TestBlobStoreMustBeFSOrS3(t *testing.T) {
	env := newEnvironment(t)
	env["RLP_BLOB"] = "ftp"

	status, _, errorOutput := runCommand(t, env, "backup")

	if status != 1 || !strings.Contains(errorOutput, "RLP_BLOB") {
		t.Errorf("status %d, output %q; want 1 naming RLP_BLOB", status, errorOutput)
	}
}

func TestS3BlobStoreNeedsEachSetting(t *testing.T) {
	for _, name := range []string{"RLP_S3_ENDPOINT", "RLP_S3_BUCKET", "RLP_S3_ACCESS_KEY", "RLP_S3_SECRET_KEY"} {
		env := newEnvironment(t)
		env["RLP_BLOB"] = "s3"
		env["RLP_S3_ENDPOINT"] = "https://s3.example"
		env["RLP_S3_BUCKET"] = "rlp"
		env["RLP_S3_ACCESS_KEY"] = "made-up access key"
		env["RLP_S3_SECRET_KEY"] = "made-up secret key"
		delete(env, name)

		status, _, errorOutput := runCommand(t, env, "restore")

		if status != 1 || !strings.Contains(errorOutput, name) {
			t.Errorf("without %s: status %d, output %q; want 1 naming it", name, status, errorOutput)
		}
	}
}

func TestS3SecretKeyIsNeverPrinted(t *testing.T) {
	env := newEnvironment(t)
	env["RLP_BLOB"] = "s3"
	env["RLP_S3_ENDPOINT"] = "not a url"
	env["RLP_S3_BUCKET"] = "rlp"
	env["RLP_S3_ACCESS_KEY"] = "made-up access key"
	env["RLP_S3_SECRET_KEY"] = "made-up secret key"

	status, _, errorOutput := runCommand(t, env, "restore")

	if status != 1 || strings.Contains(errorOutput, "made-up secret key") {
		t.Errorf("status %d, output %q; want 1 without the secret", status, errorOutput)
	}
}
