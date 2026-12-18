# Device API (v1)

The API phones use to upload what an export would hold. This file is the source of truth. A change to it lands in `rlp-backend` and `rlp-app` on the same branch.

The bodies are the export's own rows, as the `rlp-app` README's "Export format" defines them, and a snapshot writes them back in the same shape. So the export format binds `rlp-app`, `rlp-asr` and this repo.

## General

- Base path `/v1`. HTTPS only, except `http://localhost` and `127.0.0.1` in debug builds. JSON is UTF-8 with `Content-Type: application/json`.
- A breaking change gets `/v2`, served alongside `/v1` until no phone uses it. Unknown fields are refused (`422 unknown_field`), so a new field is a contract change in every repo, never a silent addition.
- Device auth: `Authorization: Bearer rlpd_<43 base64url chars>`, which is 256 random bits. The server stores its SHA-256. A token can call only the endpoints below. Nothing lists or downloads, except the language pack, which needs no token.
- Every answer to a request whose device token is valid, success or error, carries `RLP-Restore-Number`: 32 lowercase hex digits, 128 random bits the server draws when its database is created and again at each restore. It holds no time or count; compare it only for equality. Answers to `redeem`, to a missing, unknown or revoked token, and to an unknown endpoint do not carry it.
- Each speaker and recording belongs to the device that first uploaded it. Another device gets `409 owned_elsewhere`.
- A withdrawn speaker's tombstone belongs to the same device. Another device sending that speaker id gets `409 owned_elsewhere`, never `410`, so two phones that drew the same id cannot withdraw each other's speaker.
- A privacy officer can also withdraw a speaker by number, on the dashboard or with `rlp-backend withdraw`. If the server holds the speaker, the tombstone keeps the speaker's device, as above. If it never has, the tombstone has no device, and **every** device that later sends that speaker id, as a speaker or a validator, gets `410 speaker_withdrawn`, so whichever phone holds the speaker withdraws them too. A phone whose own, different speaker happens to have drawn the same id withdraws that speaker as well; officers should withdraw a number only on the speaker's word.
- Limits:
  - JSON bodies: 16 KiB (`413 too_large`);
  - audio: 1 to 1,048,576 bytes;
  - 120 requests a minute per token, burst 30;
  - 10 redemptions a minute in total;
  - 10 failed authentications a minute in total, counting every request whose token is missing, malformed or unknown; past it, such a request gets `429` rather than `401`. A valid token is unaffected, and a revoked device's token always gets `401` and is not counted;
  - over a limit: `429 rate_limited` with `Retry-After` in seconds.
- Every error has the shape `{"error": "<code>", "message": "<English sentence>", "field": "<name, only on 422>"}`. A message never echoes a submitted value.
- Lengths are counted in Unicode code points.

| Status | `error` | Client does |
|---|---|---|
| 400 | `bad_json` | mark item failed |
| 401 | `unauthorised` (missing, unknown or revoked token; bad or used enrolment code) | stop; show "not joined" |
| 404 | `not_found` (no such endpoint) | mark item failed |
| 409 | `speaker_unknown`, `recording_unknown` | upload the parent first, then retry |
| 409 | `owned_elsewhere` | mark item failed |
| 409 | `audio_exists` | treat as uploaded |
| 410 | `speaker_withdrawn` | withdraw the speaker on the phone |
| 413 / 415 / 422 | `too_large`, `unsupported_media_type`, `invalid`, `unknown_field`, `immutable`, `invalid_audio` | mark item failed |
| 422 | `consent_refused` (a speaker without `training` or `share`, or a check the speakers' consent does not allow) | mark item failed |
| 429, 5xx, network | | retry with backoff (5 s doubling to 15 min, ±20 % jitter) |

## Join

The QR code holds `{"rlp":1,"url":"https://rlp.example","code":"<26 base32 chars>"}`, and the dashboard shows the same text under it. The code is 128 random bits as 26 characters of uppercase RFC 4648 base32, unpadded (`^[A-Z2-7]{26}$`); any other case or shape is refused. It is single use and expires after 1 hour. The server stores it hashed.

| Request | Body | Success | Failure |
|---|---|---|---|
| `POST /v1/enrolments/redeem`, no auth | `{"code":"…"}` | `201 {"device_token":"rlpd_…"}` | `401 unauthorised` (unknown, used, expired or malformed code) |
| `GET /v1/device` | | `204` (token valid; updates last-seen day). Phones call it at the start of each upload pass, for the restore number. | `401` |
| `DELETE /v1/device` | | `204` (the phone leaves; token revoked) | `401` |

A join code is for a new device or, when the operator makes a rejoin code for an enrolled device (dashboard Devices page, or `rlp-backend enrol --device <id>`), for that device. Redeeming a rejoin code answers the same `201` with a new token, which replaces the device's old one, revoked or not; the device keeps the speakers, recordings and tombstones it owns. This is how a phone that left, lost its Keychain or was revoked uploads its own speakers again instead of meeting `409 owned_elsewhere`.

## Language pack

The server publishes one language pack, which phones install before they join. It needs no token: anyone can download it.

| Request | Success | Failure |
|---|---|---|
| `GET /v1/pack/pack.json`, no auth | `200`, the manifest, `Content-Type: application/json`, `Cache-Control: no-cache` | `404 not_found` when no pack is published |
| `GET /v1/pack/<path>`, no auth | `200`, the file | `404 not_found` unless `pack.json` lists `<path>` in `files` |

- `GET /v1/pack` and `GET /v1/pack/` are `404 not_found`. Paths in `pack.json` are relative to it, so each resolves under `/v1/pack/`.
- The pack's address is derived from a join code's `url`, as `<url>/v1/pack/pack.json`; the join code itself does not change. A phone given a join code on Add a language installs that pack first, then redeems the code; one joining from its server settings fetches `pack.json` and refuses to redeem the code when the pack's id is another language's.
- The answer carries no `RLP-Restore-Number`, and the server logs only a failed request's route pattern, never the path.
- A new pack replaces the old one whole. A phone that fetches across the change gets a file that fails its `sha256` or is gone, and keeps nothing of what it fetched. An install does not fetch again, but says the pack was refused or the server unreachable, and the person tries again. An update says nothing, leaves the installed pack as it was, and is tried again at a later start.
- A phone checks the address each installed pack came from for a new `pack.json` after each start, on a network that is not metered, or on any network if the volunteer allows mobile data. It downloads a pack with the same `id` and a different `version`, and puts it in place at the next start.
- The pack's format is described by `rlp-docs` (`templates/language-pack.md`), read by the app's parser and checked by `rlp-backend pack check`.

## Records

`PUT` bodies are the exact export row: every key present, no other key. The path id must equal the body id (`422 invalid`, `field`). Success is `200 {"result":"stored"|"unchanged"|"withdrawn"}`. The same body again is `unchanged`; a changed body from the owning device replaces the stored row.

### `PUT /v1/speakers/{speaker}`

A `speakers.jsonl` row.

- **Format:**
  - `speaker` matches `^spk-[0-9a-f]{6}$`;
  - `variety` matches `^[a-z]{3}$`, or is `other` or `unknown`;
  - `scopes` holds no duplicates from `phrasebook`, `training` and `share`;
  - `consent_audio` is null or `consent/<speaker>.wav`;
  - `consented_on` is `YYYY-MM-DD` and no later than the server's tomorrow;
  - `consent_version` is the version of the language pack's consent explanation the speaker heard: a string of 1 to 64 characters, or null for a speaker registered before the app recorded it;
  - `withdrawn` is a boolean.
- **Not withdrawn:** `scopes` must include `training` or `share`, as the server holds only speakers who agreed to one of them; a speaker with no scope or `phrasebook` alone gets `422 consent_refused`. A phone does not upload such a speaker or their recordings.
  - A tombstoned id gets `410 speaker_withdrawn`.
  - An id owned by another device gets `409 owned_elsewhere`.
  - Changing `variety`, `consented_on` or `consent_version` gets `422 immutable`.
  - Scopes may change.
- **`"withdrawn": true`:** must have `"scopes": []` and `"consent_audio": null`. One transaction deletes the speaker's recordings and spoken consent, and every validation of those recordings or by this speaker. It queues the audio deletions and writes the tombstone, which keeps the variety, `consented_on` and `consent_version` for the snapshot's withdrawal row, then answers `withdrawn`.
  - Sending it again, or for an unknown id, also answers `withdrawn`; an unknown id gets a tombstone owned by this device. An id a privacy officer withdrew without the server holding it also answers `withdrawn`, and its tombstone stays without a device.
  - An id owned by another device gets `409 owned_elsewhere`.

### `PUT /v1/recordings/{id}`

A `manifest.jsonl` row.

- **Format:**
  - `id` is a lowercase UUID v4;
  - `audio` is `audio/<id>.wav`;
  - `language` matches `^[a-z]{3}$` or is `und`;
  - `script` matches `^[A-Z][a-z]{3}$`;
  - `text` is at most 2,000 characters, and `english` is null or at most 500;
  - `text_status` is `none`, `prompt` or `transcribed`, as the speaker saved it; `validated` gets `422 invalid`, as a check is only ever a validation row;
  - `mode` is `phrase`, `read`, `translate` or `free`;
  - `prompt_id` is null or matches `^[a-z0-9-]{1,64}$`;
  - `duration_s` is between 0 (exclusive) and 30.5;
  - `sample_rate` is 16000;
  - `recorded_on` falls between the speaker's `consented_on` and the server's tomorrow;
  - `app_version` is at most 32 characters.
- **Speaker:**
  - not on the server: `409 speaker_unknown`;
  - withdrawn: `410 speaker_withdrawn`;
  - with neither `training` nor `share`: `422 consent_refused`;
  - owned by another device: `409 owned_elsewhere`.
- **Changes:** `speaker`, `recorded_on`, `text` and `text_status` are immutable (`422 immutable`). Every other field may change. `text` and `text_status` stay as the speaker saved them: a check, a correction included, is only ever a validation row, so it goes when its checker withdraws.

### `PUT /v1/validations/{recording}/{validator}`

A `validations.jsonl` row.

- **Format:** `recording` is a lowercase UUID v4, `validator` matches `^spk-[0-9a-f]{6}$`, `verdict` is `ok` or `bad`, and `corrected_text` is null or at most 2,000 characters.
- **Recording:** must be known (`409 recording_unknown`) and owned by this device.
- **Validator:** must be known (`409 speaker_unknown`), not withdrawn (`410 speaker_withdrawn`) and owned by this device.
- A `410 speaker_withdrawn` here always means the validator has withdrawn. When the recording's speaker has withdrawn, the recording is deleted, so the answer is `409 recording_unknown`.
- **Consent:** the validator may not be the recording's speaker, and the recording's speaker must allow `training`. Either failure gets `422 consent_refused`, which mirrors the app's `mayValidate`.
- **Order:** the first upload sets the row's position in a snapshot. A reader ignores the checks of a validator who has withdrawn.

## Audio

| Request | Stored as |
|---|---|
| `PUT /v1/recordings/{id}/audio` | `audio/<id>.wav` |
| `PUT /v1/speakers/{speaker}/consent-audio` | `consent/<speaker>.wav` |

- **Headers:**
  - `Content-Type: audio/wav` (`415 unsupported_media_type`);
  - `Content-Length` of 1 to 1,048,576 (`413 too_large` above it; `422 invalid_audio` when missing or 0, so a chunked body is refused);
  - `Content-SHA256`: the body's SHA-256 as 64 lowercase hex digits (`422 invalid_audio` when missing or malformed).
- **Before the body is read,** the server checks:
  - the token, then the headers above;
  - that the parent row exists (`409 recording_unknown` or `speaker_unknown`), is owned by this device (`409 owned_elsewhere`) and is not withdrawn (`410 speaker_withdrawn`);
  - for spoken consent, that the speaker row has `consent_audio` set (`422 invalid`, `field` `consent_audio`);
  - whether audio is already stored, and if so answers at once (below) without reading the body.
- **The body** must match `Content-SHA256` and be RIFF/WAVE, PCM format 1, 16000 Hz, 1 channel and 16 bits, with a `data` chunk. Otherwise `422 invalid_audio`.
  - A `data` chunk whose declared size runs past the end of the file is accepted, and only the bytes the file holds count, as the app's `WavInfo.parse` counts them. Any other chunk that runs past the end is refused.
  - A recording's `data` bytes ÷ 32000 must be within 0.1 s of its `duration_s`.
  - Spoken consent must be at most 30.5 s.
- **Responses:**
  - `201 {"result":"stored"}`;
  - the same digest already stored: `200 {"result":"unchanged"}`;
  - a different digest already stored: `409 audio_exists`, which the client treats as uploaded.
- The server writes the file to the blob store, re-checks for a tombstone, and deletes the file if one has appeared, before it marks the row stored.
- A failed or interrupted upload is retried whole. Nothing is kept from it.
- A speaker row that drops `consent_audio` has its stored spoken consent deleted; naming it again needs a new upload.

## Upload order on the phone

1. withdrawn speakers;
2. speakers;
3. recordings;
4. recording audio;
5. spoken consent;
6. validations.

A row is pending while its JSON digest differs from the last digest the server acknowledged.

A phone keeps the last restore number it saw. At the start of each upload pass it calls `GET /v1/device`. If the answer carries a number different from the one kept, the server may have lost what it acknowledged, so the phone forgets every acknowledgement and refusal and sends everything pending again, withdrawals of speakers it has sent included. A phone with no number kept only keeps it. An answer without the header, or with a malformed one, changes nothing.
