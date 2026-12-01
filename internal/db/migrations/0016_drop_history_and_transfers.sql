-- Programme history and moving logins between squadrons no longer exist.
DROP TABLE IF EXISTS programme_versions;
DROP TABLE IF EXISTS account_transfers;

-- One role: everyone in a squadron has the same access.
UPDATE users SET role = 'owner' WHERE is_master_admin = 0;
UPDATE invites SET role = 'owner';
