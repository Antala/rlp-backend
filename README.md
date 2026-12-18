# rlp-backend

Upload server for the Refugee Language Project. Phones running [rlp-app](https://github.com/Antala/rlp-app) that have joined send their speakers, recordings, checks and audio here, and the operator takes snapshots in the app's export format for [rlp-asr](https://github.com/Antala/rlp-asr). Templates for consent, stewardship and the decisions a community makes first are in [rlp-docs](https://github.com/Antala/rlp-docs).

## Documentation

- **Running the server:** [`docs/deploy.md`](docs/deploy.md), for whoever runs it for a community: Docker on one server (recommended), Kubernetes, or OpenTofu on Scaleway or Catalyst Cloud; updates, backups and restore.
- **Using the dashboard:** [`docs/dashboard-guide.md`](docs/dashboard-guide.md), for operators, data stewards, privacy officers and guardians.
- **The device API:** [`docs/api.md`](docs/api.md), for developers of the app and the server.

## Run

```sh
export RLP_DATA=./data RLP_PUBLIC_URL=http://localhost:8080
go run ./cmd/rlp-backend serve                  # the device API on localhost:8080, the dashboard on localhost:8081
go run ./cmd/rlp-backend admin invite --name "Operator" --role operator   # print a one-time URL to become an admin
go run ./cmd/rlp-backend admin invites          # each open invitation's number, name, roles and day
go run ./cmd/rlp-backend admin revoke-invite --id 2   # make invitation 2's URL stop working
go run ./cmd/rlp-backend admin list             # each admin's number, name, roles and the day they were invited
go run ./cmd/rlp-backend admin remove --id 3    # delete admin 3's passkeys and end their sessions
go run ./cmd/rlp-backend admin roles --id 3 --role guardian   # replace admin 3's roles and end their sessions
go run ./cmd/rlp-backend enrol --label "Phone 3" # print a join text, valid 1 hour, for one phone
go run ./cmd/rlp-backend enrol --device 3        # print a join text that rejoins device 3, keeping its uploads
go run ./cmd/rlp-backend withdraw spk-3fa29c     # delete everything held from a speaker, as the privacy officer asks
go run ./cmd/rlp-backend snapshot --out snap.zip # everything held, as an export zip for rlp-asr
go run ./cmd/rlp-backend backup                  # store today's copy of the database; serve does this daily
go run ./cmd/rlp-backend restore 2026-12-14      # with serve stopped: restore a day's backup, then replay later withdrawals
go run ./cmd/rlp-backend pack check <pack>       # check a language pack, a directory or zip, such as packs/karenni in rlp-app; needs no RLP_DATA
```

A snapshot holds what an export would: every speaker, withdrawn ones as a withdrawn row only (except a number a privacy officer withdrew that the server never held, which has no variety or consent day to write), every recording whose audio has arrived, the checks of those recordings, and spoken consent where it has arrived. Each snapshot is recorded with the speakers it holds, checkers included, so a later withdrawal can list the snapshots still to destroy. Treat the zip as the recordings themselves.

| Variable | Meaning |
|---|---|
| `RLP_DATA` | Directory holding `rlp.sqlite`, the published language pack in `pack/`, and `blobs/` when `RLP_BLOB` is `fs`. Required. |
| `RLP_BLOB` | Where audio, withdrawal markers and backups go: `fs` (the default) under `RLP_DATA`, or `s3`. |
| `RLP_S3_ENDPOINT`, `RLP_S3_REGION`, `RLP_S3_BUCKET`, `RLP_S3_ACCESS_KEY`, `RLP_S3_SECRET_KEY` | With `RLP_BLOB=s3`: the service's origin, such as `https://s3.fr-par.scw.cloud` (`http://` for a local MinIO only), its region (asked of the service when empty), and a bucket that exists, with versioning off. |
| `RLP_PUBLIC_URL` | The URL phones reach the server at, put in the join text. Required by `serve` and `enrol`. |
| `RLP_LISTEN` | Address the device API listens on; `localhost:8080` by default. |
| `RLP_ADMIN_LISTEN` | Address the dashboard listens on; `localhost:8081` by default, so it is reachable from this machine only. Set it to `RLP_LISTEN`'s value to serve both on one address, the dashboard under `/admin/`. |
| `RLP_ADMIN_URL` | The dashboard's origin as admins' browsers reach it, such as `https://admin.rlp.example`; `http://` and `RLP_ADMIN_LISTEN` by default. Passkeys are bound to its host name, which cannot be an IP address. |

Label a device with something like "Phone 3", never a person's name.

## Dashboard

The dashboard shows what the server holds in aggregate, and lets each role do its own job; [`docs/dashboard-guide.md`](docs/dashboard-guide.md) walks through each page. It never shows recording text, audio or a list of speakers; the only speaker numbers on it are those of withdrawals.

| Page | operator | data-steward | privacy-officer | guardian |
|---|---|---|---|---|
| Overview: recordings and hours by text status, variety and scope; speakers; checks (guardians: rounded totals only) | yes | yes | yes | yes |
| Devices: join code (QR), rejoin code, rename, revoke; uploads and last-seen day | yes | | | |
| Withdrawals: each with its progress (server copies, snapshots destroyed, backups aged out) | | yes | yes | |
| Withdraw a speaker by number | | | yes | |
| Snapshots: the register; mark one destroyed | | yes | | |
| Breach log | | | yes | |
| Audit log | | yes | yes | |
| Language pack: the published one; upload a zip to check and publish it | | | yes | |
| Passkeys: your own, by name and day added; add or remove one | yes | yes | yes | yes |

- **Guardians see totals only:** an admin whose only role is guardian sees the Overview's totals (speakers, withdrawn, recordings, recordings with audio, hours and checks) and no breakdown, so no small group can be worked out by subtraction. Each total is rounded to the nearest 5, except that a count from 1 to 4 shows as "fewer than 5" and 0 as 0; hours are rounded to the nearest whole hour, and hidden where their count is from 1 to 4. Other roles see exact numbers and every breakdown.
- **Admins** are invited from the command line only, so no one can grant themselves a role through the dashboard. `admin invite --name NAME --role ROLES` prints a URL that works once, until the end of the day after it was made (UTC); whoever opens it creates a passkey and is signed in. `admin invites` lists the invitations not yet used or expired, and `admin revoke-invite --id N` makes one stop working. An admin may hold several roles, comma-separated. `admin remove --id N` deletes an admin's passkeys and ends their sessions, keeping their name in the audit and breach logs; `admin roles --id N --role ROLES` replaces their roles and ends their sessions. Neither leaves a role with no admin unless given `--allow-last`.
- **Sign-in** is by passkey only. A session is a random cookie, stored hashed, `Secure`, `HttpOnly` and `SameSite=Strict`, and ends after 8 hours without use or on signing out. Adding or removing a passkey needs a passkey used on the session within the last 5 minutes; an older session confirms with one first. When a session and a passkey on it were last used is held in server memory only, never stored, so a restart signs every admin out.
- **Keeping it private:** by default the dashboard listens on `localhost:8081` only. Reach it from elsewhere through an SSH tunnel (`ssh -L 8081:localhost:8081 server`), or put it behind TLS on its own host name and set `RLP_ADMIN_LISTEN` and `RLP_ADMIN_URL`.
- **Requests from other sites** that change anything are refused (`net/http.CrossOriginProtection`). Every response carries a strict Content-Security-Policy, HSTS, `nosniff` and `Referrer-Policy: no-referrer`. The only script is the passkey ceremony, one static file.
- **The audit log** records the day, the admin, the action and its target (a device, speaker, snapshot or admin number, for `admin roles` the roles granted, and for `admin revoke-invite` the invitation's number and the invitee's name) for each change, sign-in and sign-out, and for `admin invite`, `admin revoke-invite`, `admin remove`, `admin roles`, `enrol`, `withdraw` and `restore` on the command line. Each entry is written with its change, so a change that cannot be recorded does not happen: a withdrawal is either done and recorded, or refused, to be tried again, and a restore that cannot be recorded leaves the database as it was. It cannot be changed or deleted, and records no address or time of day.
- **A privacy officer's withdrawal** deletes what the server holds from the speaker at once, as a phone's withdrawal does. A phone that later uploads that speaker number is answered `410 speaker_withdrawn` and withdraws the speaker itself; see [`docs/api.md`](docs/api.md).
- **The language pack** is the one pack phones install from this server, at `/v1/pack/pack.json`. A privacy officer uploads it as a zip with `pack.json` at its top. The server unzips it into `RLP_DATA/pack/`, refusing links, paths that leave the zip and more than 66 MiB, then checks it against the app's rules, as `pack check` does, and refuses any file `pack.json` does not list. A pack that passes replaces the published one whole; one that fails leaves it in place and the page lists each problem. A published pack that fails its check when the server starts, as a newer server's rules may make it, is not served: the server logs that and runs on, and the next upload replaces it. Both are audited as `pack-published` or `pack-refused` with the pack's id and version, never a file name from the zip. Publishing falls to the privacy officer because the pack carries the consent explanation. TODO(Toby): confirm the role that publishes packs.
- **Withdrawal progress:** the server's copies are done once the speaker's audio files are deleted; snapshots taken before the withdrawal count as done once the data steward marks each destroyed; backups age out 30 days after the withdrawal day.

Each admin should hold a passkey on two devices: after accepting their invitation, they add the second on the Passkeys page and name it, such as "work laptop".

### Walk the dashboard locally

```sh
export RLP_DATA=$(mktemp -d) RLP_PUBLIC_URL=http://localhost:8080
go run ./cmd/rlp-backend serve &
go run ./cmd/rlp-backend admin invite --name "Operator" --role operator,data-steward,privacy-officer,guardian
```

Open the printed URL in a browser on the same machine and create a passkey. The session cookie is `Secure`; Chrome and Firefox keep such a cookie on `http://localhost`, and whether Safari does has not been tested here. If sign-in does not stick, serve the dashboard over TLS: run `caddy reverse-proxy --from localhost:8443 --to localhost:8081`, restart `serve` with `RLP_ADMIN_URL=https://localhost:8443`, and invite again.

## Backups

`serve` copies the database with `VACUUM INTO` when it starts and every 24 hours, to `backups/YYYY-MM-DD.sqlite` in the blob store, and deletes copies 30 days old; a Scaleway bucket made by `deploy/tofu` also expires them after 30 days. `restore DAY` replays every `withdrawals/<speaker>` marker that has no tombstone on that day's copy, so a speaker who withdrew after the backup stays withdrawn, and only then puts the copy in place of the database. It gives the database a new restore number, so phones send again what it lost. `serve` replays the markers too before it answers a request. [`docs/deploy.md`](docs/deploy.md) covers restoring and what a restore loses.

## Device API

[`docs/api.md`](docs/api.md) is the contract between the server and the app. Upload bodies are the export's own rows; audio is a plain `PUT`, retried whole. The language pack is the one download, served to anyone at `/v1/pack/`.

## Data safety

Recordings come from refugees whose families may still be in a conflict zone.

- The server holds what an export holds for every speaker who has not withdrawn and agreed to `training` or `share`: the speaker, their recordings, checks, recording audio and spoken consent. A speaker who agreed to the phrasebook alone stays on the phone. Whoever runs it takes the data keeper's place.
- Each speaker and recording belongs to the device that first uploaded it, by a server-issued enrolment id, never a hardware id. Only that device can change or withdraw them. The enrolment id never appears in a snapshot.
- A withdrawal, from the phone or the privacy officer, deletes the speaker's audio, spoken consent, recordings and every check touching them, in one transaction. A tombstone keeps the speaker id, variety, consent day and withdrawal day, so the speaker is never re-created, and an empty `withdrawals/<speaker>` object is written to the blob store so a restore from backup can replay the withdrawal.
- The database overwrites what it deletes, and empties its write-ahead log after each withdrawal, so neither `rlp.sqlite` nor `rlp.sqlite-wal` holds a withdrawn speaker's rows once the withdrawal succeeds, unless a read then outlasts the 5-second wait, such as a long backup. That leaves them in the log until the server next empties it, which it tries every hour and when it starts. Each time it starts, the server also rewrites the database without its free space, which clears what deletions made by earlier versions left in the file. Space the filesystem itself has freed, such as the end of a truncated log or a database a restore replaced, can still hold old bytes until the disk reuses it, and is beyond the server's reach.
- Audio that no row accounts for is deleted.
- The server never stores IP addresses or user agents, and never logs a request path. Records, the audit log included, carry days only, except that a join code keeps the time it expires, to the second, until it is used or deleted. The server deletes expired codes when it starts and every hour, so an expired code is deleted at most about an hour after it expires while the server runs, or when it next starts, and no backup holds a join code.
- Tests use generated sine waves and made-up text, never real speech.

## Licences

- **Code:** [AGPL-3.0](LICENSE).
- **Dependencies:** MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, ISC or MPL-2.0 only; `make test` checks.

## Development

Requires Go 1.27 or later; `go.mod` pins the toolchain to Go 1.27.5, which Go downloads on first use, as does `make test` with `govulncheck` and `go-licenses`.

```sh
make test                                # go vet, go test -race, govulncheck, licence check
make test-asr RLP_ASR=../rlp-asr          # a snapshot from a running server passes rlp-asr import-export (needs uv)
make test-s3                             # the S3 blob store against MinIO from compose.yaml's dev profile (needs Docker)
make test-app RLP_APP=../rlp-app [RLP_DOCS=../rlp-docs]   # the app installs Karenni, and the starter pack, as published here (needs Flutter)
```
