CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
CREATE TABLE IF NOT EXISTS appliances (
    id text PRIMARY KEY,
    name text NOT NULL,
    model text NOT NULL DEFAULT '',
    category text NOT NULL DEFAULT 'other',
    filename text NOT NULL,
    filepath text NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','processing','ready','failed')),
    stage text NOT NULL DEFAULT 'Waiting to read your manual',
    error text NOT NULL DEFAULT '',
    pages integer NOT NULL DEFAULT 0,
    chunks integer NOT NULL DEFAULT 0,
    progress integer NOT NULL DEFAULT 0,
    embedding_model text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS chunks (
    id bigserial PRIMARY KEY,
    appliance_id text NOT NULL REFERENCES appliances(id) ON DELETE CASCADE,
    page integer NOT NULL,
    body text NOT NULL,
    embedding vector(384) NOT NULL,
    search tsvector GENERATED ALWAYS AS (to_tsvector('english', body)) STORED
);
CREATE INDEX IF NOT EXISTS chunks_appliance_idx ON chunks(appliance_id);
CREATE INDEX IF NOT EXISTS chunks_search_idx ON chunks USING gin(search);
CREATE TABLE IF NOT EXISTS chats (
    id text PRIMARY KEY,
    appliance_id text NOT NULL REFERENCES appliances(id) ON DELETE CASCADE,
    title text NOT NULL DEFAULT 'New chat',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS chats_appliance_idx ON chats(appliance_id);
CREATE TABLE IF NOT EXISTS messages (
    id bigserial PRIMARY KEY,
    chat_id text NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('user','assistant')),
    content text NOT NULL,
    sources jsonb NOT NULL DEFAULT '[]',
    model text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS messages_chat_idx ON messages(chat_id, id);
