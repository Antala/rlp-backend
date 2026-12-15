# rlp-backend

Upload server for the [Refugee Language Project](../rlp-software). Phones running [rlp-app](../rlp-app) that have joined send their speakers, recordings, checks and audio here, and the operator takes snapshots in the app's export format for [rlp-asr](../rlp-asr).

TODO: the commands `withdraw` and `backup`, S3 storage and the admin dashboard are not built yet (issue Antala/rlp-software#23).

## Run

```sh
export RLP_DATA=./data RLP_PUBLIC_URL=http://localhost:8080
go run ./cmd/rlp-backend serve                  # the device API on localhost:8080
go run ./cmd/rlp-backend enrol --label "Phone 3" # print a join text, valid 1 hour, for one phone
go run ./cmd/rlp-backend snapshot --out snap.zip # everything held, as an export zip for rlp-asr
```

A snapshot holds what an export would: every speaker, withdrawn ones as a withdrawn row only, every recording whose audio has arrived, the checks of those recordings, and spoken consent where it has arrived. Each snapshot is recorded with the speakers it holds, so a later withdrawal can list the snapshots still to destroy. Treat the zip as the recordings themselves.

| Variable | Meaning |
|---|---|
| `RLP_DATA` | Directory holding `rlp.sqlite` and `blobs/`. Required. |
| `RLP_PUBLIC_URL` | The URL phones reach the server at, put in the join text. |
| `RLP_LISTEN` | Address `serve` listens on; `localhost:8080` by default. |

Label a device with something like "Phone 3", never a person's name.

## Device API

[`docs/api.md`](docs/api.md) is the contract between the server and the app. Upload bodies are the export's own rows; audio is a plain `PUT`, retried whole.

## Data safety

Recordings come from refugees whose families may still be in a conflict zone.

- The server holds the same set an export holds: every speaker who has not withdrawn, their recordings, checks, recording audio and spoken consent. Whoever runs it takes the data keeper's place.
- Each speaker and recording belongs to the device that first uploaded it, by a server-issued enrolment id, never a hardware id. Only that device can change or withdraw them. The enrolment id never appears in a snapshot.
- A withdrawal, from the phone or the privacy officer, deletes the speaker's audio, spoken consent, recordings and every check touching them, in one transaction. A tombstone keeps the speaker id, variety, consent day and withdrawal day, so the speaker is never re-created, and an empty `withdrawals/<speaker>` object is written to the blob store so a restore from backup can replay the withdrawal.
- Audio that no row accounts for is deleted.
- The server never stores IP addresses or user agents, and never logs a request path. Records carry days only.
- Tests use generated sine waves and made-up text, never real speech.

## Licences

- **Code:** [AGPL-3.0](LICENSE).
- **Dependencies:** MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, ISC or MPL-2.0 only; `make test` checks.

## Development

Requires Go 1.27 or later; `go.mod` pins the toolchain to Go 1.27.5, which Go downloads on first use, as does `make test` with `govulncheck` and `go-licenses`.

```sh
make test                                # go vet, go test -race, govulncheck, licence check
make test-asr RLP_ASR=../rlp-asr          # a snapshot from a running server passes rlp-asr import-export (needs uv)
```
