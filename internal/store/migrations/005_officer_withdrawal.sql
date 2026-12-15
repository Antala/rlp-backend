-- A tombstone with no device is a privacy officer's withdrawal of a speaker the server never held, whose variety and consent day are unknown.
CREATE TABLE tombstones_new (
	speaker TEXT PRIMARY KEY,
	device_id INTEGER REFERENCES devices (id),
	variety TEXT,
	consented_on TEXT,
	withdrawn_on TEXT NOT NULL,
	CHECK ((variety IS NULL) = (consented_on IS NULL))
) STRICT;

INSERT INTO tombstones_new (speaker, device_id, variety, consented_on, withdrawn_on)
	SELECT speaker, device_id, variety, consented_on, withdrawn_on FROM tombstones ORDER BY rowid;
DROP TABLE tombstones;
ALTER TABLE tombstones_new RENAME TO tombstones;
