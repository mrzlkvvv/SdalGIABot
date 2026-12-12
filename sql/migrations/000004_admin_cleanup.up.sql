CREATE TABLE admin_cleanup (
    admin_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    token UUID NOT NULL DEFAULT gen_random_uuid(),
    registration_year INTEGER NOT NULL,
    selection_hash BYTEA NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() + INTERVAL '1 minute'
);
