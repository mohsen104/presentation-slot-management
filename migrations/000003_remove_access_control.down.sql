-- Restore the old schema only. Deleted assignments and seeds are not recoverable.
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
