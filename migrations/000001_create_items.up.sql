CREATE TABLE items (
 id UUID PRIMARY KEY,
 name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 100),
 description TEXT NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
 active BOOLEAN NOT NULL DEFAULT TRUE,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 deleted_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX items_name_active_key ON items (lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX items_created_at_idx ON items (created_at DESC, id DESC) WHERE deleted_at IS NULL;
