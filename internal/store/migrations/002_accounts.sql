CREATE TABLE IF NOT EXISTS accounts (
    username text PRIMARY KEY,
    password_hash bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
-- Only the configured APP_PASSWORD can authenticate the original workspace.
INSERT INTO accounts(username,password_hash) VALUES ('owner',''::bytea)
    ON CONFLICT (username) DO NOTHING;
ALTER TABLE appliances ADD COLUMN IF NOT EXISTS username text NOT NULL DEFAULT 'owner'
    REFERENCES accounts(username);
CREATE INDEX IF NOT EXISTS appliances_user_idx ON appliances(username,created_at);
CREATE TABLE IF NOT EXISTS sessions (
    token_hash bytea PRIMARY KEY,
    username text NOT NULL REFERENCES accounts(username) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_expiry_idx ON sessions(expires_at);
