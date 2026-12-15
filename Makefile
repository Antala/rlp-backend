.PHONY: test test-asr

# The module itself is AGPL-3.0, so the licence check covers dependencies only.
test:
	go vet ./...
	go test -race ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	go run github.com/google/go-licenses/v2@latest check ./... --ignore github.com/Antala/rlp-backend --allowed_licenses=MIT,BSD-2-Clause,BSD-3-Clause,Apache-2.0,ISC,MPL-2.0

# Needs an rlp-asr checkout and uv, so it is not part of make test.
test-asr:
	@test -n "$(RLP_ASR)" || { echo "set RLP_ASR to an rlp-asr checkout"; exit 2; }
	RLP_ASR="$(abspath $(RLP_ASR))" go test ./cmd/rlp-backend -run '^TestSnapshotImportsIntoRlpAsr$$' -count=1 -v
