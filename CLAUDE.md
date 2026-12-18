# rlp-backend

The Refugee Language Project's upload server: phones that have joined send what an export would hold, and the operator writes snapshots in the export format for `rlp-asr`. Its community data rules, at the end, outrank every other rule here. `docs/api.md` is the device API.

```
cmd/rlp-backend      the binary and its commands
internal/record      parse and check export rows; pure
internal/wav         check a WAV header; pure
internal/wavtest     generated sine WAVs for tests
internal/pack        check a language pack against the app's rules, and unzip an uploaded one; pure but for the files
internal/packtest    made-up language packs for tests
internal/packstore   the published language pack, replaced whole
internal/recordtest  made-up rows with random ids for tests
internal/store       SQLite rows, ownership, withdrawal and tombstones
internal/blob        audio and spoken consent by key
internal/credential  enrolment codes and device tokens
internal/enrolment   issue join codes for new and returning devices
internal/api         the device API
internal/admin       the dashboard: passkeys, sessions, roles and aggregate pages
internal/httplog     log each failed request by route pattern, status and duration, with no time or id
internal/reconcile   make the blob store match the rows
internal/snapshot    write the export zip for rlp-asr
internal/backup      daily database copies in the blob store, kept 30 days, and restore
internal/lock        hold a file alone or shared, across processes, so that a restore has the data directory to itself
docs/api.md          the device API contract
docs/deploy.md       running it: compose, Kubernetes, OpenTofu on Scaleway or Catalyst Cloud; backups and restore
compose.yaml         backend and Caddy; the dev profile adds MinIO
deploy/              Caddyfile, kubernetes/ (Kustomize), tofu/ (Scaleway) and tofu-catalyst/ (Catalyst Cloud); never applied from here
```

Verify with `make test` (vet, race tests, govulncheck, dependency licences), with `make test-asr RLP_ASR=<rlp-asr checkout>` when the snapshot or export format changes, with `make test-app RLP_APP=<rlp-app checkout> [RLP_DOCS=<rlp-docs checkout>]` when the pack format or the pack route changes, and with `make test-s3` (Docker) when `internal/blob` changes.

- The upload bodies are the export rows, so the export format is a contract with `rlp-app` and `rlp-asr`. A change to it or to `docs/api.md` lands in `rlp-app` on the same branch.
- The language pack format is a contract with `rlp-app`, whose parser `internal/pack` mirrors, `rlp-docs`, which describes it, and `rlp-asr`, which writes a pack's `asr_models` entry (`src/rlp_asr/release.py`). A change to it lands in all four on the same branch, app first.
- A withdrawal deletes everywhere the server holds it, in one transaction, and leaves a tombstone. Nothing re-creates a tombstoned speaker. Loosening any consent or withdrawal rule is a community decision, not a fix.
- Logs carry the route pattern, status and duration only: never a path, a speaker id, an IP address or a user agent. Records carry days, never clock times.
- The dashboard shows aggregates only: no recording text, no audio, and no speaker numbers except those of withdrawals. Admins are invited from the command line only, and sign in with passkeys only.
- Tests use generated audio and made-up text. Never commit a recording, a transcript, a snapshot or a database.
- A restore must replay the `withdrawals/` markers before serving; `serve` and `restore` both do. Nothing may serve a database without that replay.
- Caddy writes no access log, and its error loggers that name an address or path stay excluded (`deploy/Caddyfile`).
- Dependencies must be MIT, BSD, Apache-2.0, ISC or MPL-2.0; `make test` checks.

## Community data

The people whose voices this project collects are refugees, some with family in an active conflict zone. Their safety outranks every other goal here.

- Recordings, transcripts, consent, exports and anything else from a speaker never go into git, an issue, a PR, a log or a message. Test with generated audio and made-up text.
- No names, locations, phone numbers, device ids or clock times attach to a recording. A speaker is a random id issued at consent.
- A speaker who withdraws is removed everywhere: on the phone, on the server, in exports and in any dataset built from them.
- Nothing is collected until the community has agreed the variety, script and data licence. Choices the community has not made are TODOs, not defaults.
- Community contacts are named in the repository only once they have agreed to it.
