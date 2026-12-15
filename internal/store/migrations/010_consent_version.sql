-- The version of the consent explanation a withdrawn speaker heard, kept so a snapshot's withdrawal row matches the phone's. NULL for a speaker registered before versions, or withdrawn by a privacy officer before the server held them.
ALTER TABLE tombstones ADD COLUMN consent_version TEXT;
