-- An enrolment with a device replaces that device's token when redeemed, instead of creating a device.
ALTER TABLE enrolments ADD COLUMN device_id INTEGER REFERENCES devices (id);
