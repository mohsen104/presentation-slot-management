CREATE INDEX users_deleted_at_idx ON users(deleted_at,id) WHERE deleted_at IS NOT NULL;
CREATE INDEX stored_files_retention_idx ON stored_files(owner_id,id) WHERE status='ready';
