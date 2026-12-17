CREATE TABLE notifications (
 id UUID PRIMARY KEY,
 title VARCHAR(255) NOT NULL CHECK(char_length(btrim(title)) BETWEEN 1 AND 255),
 body TEXT NOT NULL CHECK(char_length(body) BETWEEN 1 AND 8000),
 type VARCHAR(50) NOT NULL CHECK(type IN ('info','success','warning','error','system')),
 priority VARCHAR(20) NOT NULL CHECK(priority IN ('low','normal','high','urgent')),
 data JSONB NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(data)='object' AND octet_length(data::text)<=32768),
 source VARCHAR(100) NOT NULL CHECK(char_length(btrim(source)) BETWEEN 1 AND 100),
 created_by UUID REFERENCES users(id) ON DELETE SET NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 expires_at TIMESTAMPTZ CHECK(expires_at IS NULL OR expires_at>created_at),
 idempotency_key VARCHAR(200) UNIQUE,
 request_hash TEXT NOT NULL CHECK(char_length(request_hash)=64)
);
CREATE TABLE notification_recipients (
 id UUID PRIMARY KEY,
 notification_id UUID NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 read_at TIMESTAMPTZ,
 deleted_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 UNIQUE(notification_id,user_id)
);
CREATE INDEX notification_recipient_user_idx ON notification_recipients(user_id,created_at DESC,id DESC) WHERE deleted_at IS NULL;
CREATE INDEX notification_recipient_unread_idx ON notification_recipients(user_id) WHERE read_at IS NULL AND deleted_at IS NULL;
CREATE INDEX notifications_created_idx ON notifications(created_at DESC,id DESC);
CREATE INDEX notifications_expiry_idx ON notifications(expires_at) WHERE expires_at IS NOT NULL;
CREATE INDEX notifications_creator_idx ON notifications(created_by) WHERE created_by IS NOT NULL;
CREATE INDEX notification_recipient_owner_idx ON notification_recipients(user_id);
