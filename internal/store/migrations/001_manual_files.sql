CREATE TABLE IF NOT EXISTS manual_files (
    appliance_id text PRIMARY KEY REFERENCES appliances(id) ON DELETE CASCADE,
    content bytea NOT NULL
);
