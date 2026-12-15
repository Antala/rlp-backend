-- The register of snapshots, and the speakers each holds data from, so a withdrawal can list the snapshots still to destroy.
CREATE TABLE snapshots (
	id INTEGER PRIMARY KEY,
	taken_on TEXT NOT NULL,
	destroyed_on TEXT
) STRICT;

CREATE TABLE snapshot_speakers (
	snapshot_id INTEGER NOT NULL REFERENCES snapshots (id),
	speaker TEXT NOT NULL,
	PRIMARY KEY (snapshot_id, speaker)
) STRICT;

CREATE INDEX snapshot_speakers_by_speaker ON snapshot_speakers (speaker);
