-- Programme history and moving logins between squadrons no longer exist.
DROP TABLE IF EXISTS programme_versions;
DROP TABLE IF EXISTS account_transfers;

-- One role: everyone in a squadron has the same access.
UPDATE users SET role = 'owner' WHERE is_master_admin = 0;
UPDATE invites SET role = 'owner';

-- No email: invites, verification, reset and email-change tables go. Members
-- join through a secret link (a QR code on screen carries the same link).
DROP TABLE IF EXISTS invites;
DROP TABLE IF EXISTS email_verifications;
DROP TABLE IF EXISTS password_resets;
DROP TABLE IF EXISTS email_changes;
DROP TABLE IF EXISTS reminders_sent;
DROP TABLE IF EXISTS site_settings;

CREATE TABLE join_links (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    squadron_id INTEGER NOT NULL REFERENCES squadrons(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    created_by  INTEGER,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at  DATETIME NOT NULL,
    used_at     DATETIME
);
