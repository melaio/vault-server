-- P114 (US-P114.4.1; US-SH1.4.2 AC9, AC10; US-SH1.3.1 AC11): what a client
-- needs to check a wrap, stored as sent. The server never checks them.
ALTER TABLE vault_member_key ADD COLUMN mac text;
ALTER TABLE vault_member_key ADD COLUMN signature text;
ALTER TABLE vault_device_key ADD COLUMN mac text;
ALTER TABLE vault_device_key ADD COLUMN signature text;
ALTER TABLE vault_keyring ADD COLUMN signing_key text;
-- vault_device.fingerprint now keeps 26 characters: SQLite doesn't enforce
-- the length of varchar(16), so it needs no change here.
