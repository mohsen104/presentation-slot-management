CREATE TABLE file_storage_usage (
 owner_id UUID PRIMARY KEY REFERENCES users(id),
 used_bytes BIGINT NOT NULL DEFAULT 0 CHECK(used_bytes>=0)
);
CREATE TABLE stored_files (
 id UUID PRIMARY KEY,
 owner_id UUID NOT NULL REFERENCES users(id),
 object_key TEXT NOT NULL UNIQUE,
 original_name TEXT NOT NULL,
 name TEXT NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 255),
 description TEXT NOT NULL DEFAULT '' CHECK(char_length(description)<=2000),
 size_bytes BIGINT NOT NULL CHECK(size_bytes>0),
 detected_mime TEXT NOT NULL,
 sha256 TEXT NOT NULL CHECK(char_length(sha256)=64),
 status TEXT NOT NULL CHECK(status IN ('pending','ready','deleting','deleted')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 deleted_at TIMESTAMPTZ
);
CREATE INDEX stored_files_owner_idx ON stored_files(owner_id,created_at DESC,id DESC) WHERE deleted_at IS NULL;
CREATE INDEX stored_files_cleanup_idx ON stored_files(status,created_at) WHERE status IN ('pending','deleting');
