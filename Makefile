.PHONY: test test-asr test-app test-s3 no-workspace-refs

# The module itself is AGPL-3.0, so the licence check covers dependencies only.
test: no-workspace-refs
	go vet ./...
	go test -race ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	go run github.com/google/go-licenses/v2@latest check ./... --ignore github.com/Antala/rlp-backend --allowed_licenses=MIT,BSD-2-Clause,BSD-3-Clause,Apache-2.0,ISC,MPL-2.0

# Needs an rlp-asr checkout and uv, so it is not part of make test.
test-asr:
	@test -n "$(RLP_ASR)" || { echo "set RLP_ASR to an rlp-asr checkout"; exit 2; }
	RLP_ASR="$(abspath $(RLP_ASR))" go test ./cmd/rlp-backend -run '^TestSnapshotImportsIntoRlpAsr$$' -count=1 -v

# Needs an rlp-app checkout and Flutter, so it is not part of make test. RLP_DOCS, an rlp-docs checkout, adds its starter pack.
test-app:
	@test -n "$(RLP_APP)" || { echo "set RLP_APP to an rlp-app checkout"; exit 2; }
	RLP_APP="$(abspath $(RLP_APP))" RLP_DOCS="$(if $(RLP_DOCS),$(abspath $(RLP_DOCS)))" go test ./internal/admin -run '^TestServesAppPack$$' -count=1 -v -timeout 20m

# Needs Docker: runs the S3 blob store's tests against MinIO from compose.yaml's dev profile, then stops it.
test-s3:
	RLP_DOMAIN=localhost docker compose --profile dev up --detach minio
	until curl -fs http://localhost:9000/minio/health/live > /dev/null; do sleep 1; done
	RLP_S3_TEST_ENDPOINT=http://localhost:9000 RLP_S3_TEST_ACCESS_KEY=rlp-dev RLP_S3_TEST_SECRET_KEY=rlp-dev-only \
		go test -tags s3 -race -count=1 -run S3 -v ./internal/blob; \
		status=$$?; RLP_DOMAIN=localhost docker compose --profile dev stop minio; exit $$status

# The public repositories never name the private planning workspace. The name is split so that this file does not.
no-workspace-refs:
	@! git grep -n -i "rlp-""software"
