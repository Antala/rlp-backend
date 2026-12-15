-- A digest is the SHA-256, as lowercase hex, of the audio stored for the row; null until it is stored.
ALTER TABLE recordings ADD COLUMN audio_sha256 TEXT;
ALTER TABLE speakers ADD COLUMN consent_audio_sha256 TEXT;
