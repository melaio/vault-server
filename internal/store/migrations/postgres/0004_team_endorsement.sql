-- US-SH1.5.1 AC3 (P114.3.2 AC3): the endorsement an owner signs when making
-- someone an admin or an owner, stored as sent and cleared with the role.
ALTER TABLE team_member ADD COLUMN endorsement text;
