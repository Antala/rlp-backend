-- Phones compare the restore number for equality to learn that the server may have lost what it acknowledged, so it is random and holds no time or count.
CREATE TABLE restore_number (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	number TEXT NOT NULL CHECK (length(number) = 32 AND number NOT GLOB '*[^0-9a-f]*')
) STRICT;
INSERT INTO restore_number (id, number) VALUES (1, lower(hex(randomblob(16))));
