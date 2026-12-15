CREATE TABLE devices (
	id INTEGER PRIMARY KEY,
	label TEXT NOT NULL,
	token_hash BLOB NOT NULL UNIQUE,
	created_on TEXT NOT NULL,
	last_seen_on TEXT,
	revoked_on TEXT
) STRICT;

-- row is the export row as JSON, exactly as a snapshot writes it.
CREATE TABLE speakers (
	speaker TEXT PRIMARY KEY,
	device_id INTEGER NOT NULL REFERENCES devices (id),
	row TEXT NOT NULL
) STRICT;

CREATE TABLE recordings (
	id TEXT PRIMARY KEY,
	speaker TEXT NOT NULL REFERENCES speakers (speaker),
	device_id INTEGER NOT NULL REFERENCES devices (id),
	row TEXT NOT NULL
) STRICT;

CREATE INDEX recordings_by_speaker ON recordings (speaker);

-- position orders a snapshot's validations by first upload.
CREATE TABLE validations (
	position INTEGER PRIMARY KEY AUTOINCREMENT,
	recording TEXT NOT NULL REFERENCES recordings (id),
	validator TEXT NOT NULL REFERENCES speakers (speaker),
	row TEXT NOT NULL,
	UNIQUE (recording, validator)
) STRICT;

CREATE INDEX validations_by_validator ON validations (validator);

CREATE TABLE tombstones (
	speaker TEXT PRIMARY KEY,
	device_id INTEGER NOT NULL REFERENCES devices (id),
	variety TEXT NOT NULL,
	consented_on TEXT NOT NULL,
	withdrawn_on TEXT NOT NULL
) STRICT;

CREATE TABLE blob_deletions (
	key TEXT PRIMARY KEY
) STRICT;
