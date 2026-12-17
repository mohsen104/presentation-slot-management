CREATE TABLE users (
 id UUID PRIMARY KEY,
 name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 100),
 email TEXT NOT NULL CHECK (email = lower(btrim(email)) AND char_length(email) <= 254),
 password_hash TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 deleted_at TIMESTAMPTZ
);
-- Reserve email identities even after soft deletion, preventing silent identity reuse.
CREATE UNIQUE INDEX users_email_key ON users (email);
CREATE INDEX users_created_at_idx ON users (created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE TABLE roles (id UUID PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE user_roles (
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
 PRIMARY KEY (user_id, role_id)
);
CREATE TABLE role_permissions (
 role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
 permission_key TEXT NOT NULL,
 PRIMARY KEY (role_id, permission_key)
);
INSERT INTO roles(id,name) VALUES
 ('018f1000-0000-7000-8000-000000000001','user'),
 ('018f1000-0000-7000-8000-000000000002','admin');
INSERT INTO role_permissions(role_id,permission_key)
 SELECT id,'users.manage' FROM roles WHERE name='admin';
CREATE TABLE refresh_tokens (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 family_id UUID NOT NULL,
 token_hash TEXT NOT NULL UNIQUE,
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','consumed','revoked')),
 expires_at TIMESTAMPTZ NOT NULL,
 consumed_at TIMESTAMPTZ,
 replaced_by UUID,
 revoked_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX refresh_tokens_family_idx ON refresh_tokens(family_id);
CREATE INDEX refresh_tokens_user_idx ON refresh_tokens(user_id);
