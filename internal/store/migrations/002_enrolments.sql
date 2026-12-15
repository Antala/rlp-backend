-- expires_at is in Unix seconds. An enrolment is deleted when it is redeemed or found expired.
CREATE TABLE enrolments (
	code_hash BLOB PRIMARY KEY,
	label TEXT NOT NULL,
	expires_at INTEGER NOT NULL
) STRICT;
