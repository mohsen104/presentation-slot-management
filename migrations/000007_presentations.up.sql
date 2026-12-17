SELECT pg_advisory_xact_lock(71520908942);
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

CREATE TABLE presentation_organizers (
    user_id UUID PRIMARY KEY REFERENCES users(id),
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE presentation_rounds (
    id UUID PRIMARY KEY,
    organizer_id UUID NOT NULL REFERENCES users(id),
    title TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
    timezone TEXT NOT NULL,
    booking_opens_at TIMESTAMPTZ NOT NULL,
    booking_closes_at TIMESTAMPTZ NOT NULL,
    cancellation_deadline TIMESTAMPTZ NOT NULL,
    reschedule_deadline TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (booking_opens_at < booking_closes_at),
    CHECK (booking_opens_at <= cancellation_deadline),
    CHECK (booking_opens_at <= reschedule_deadline)
);
CREATE INDEX presentation_rounds_organizer_idx ON presentation_rounds(organizer_id);

CREATE TABLE presentation_rooms (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
    location TEXT NOT NULL DEFAULT '' CHECK (char_length(location) <= 200)
);
CREATE UNIQUE INDEX presentation_rooms_name_idx ON presentation_rooms(lower(name));

CREATE TABLE presentation_slots (
    id UUID PRIMARY KEY,
    round_id UUID NOT NULL REFERENCES presentation_rounds(id),
    room_id UUID NOT NULL REFERENCES presentation_rooms(id),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    cancelled_at TIMESTAMPTZ,
    cancellation_reason TEXT,
    CHECK (starts_at < ends_at),
    UNIQUE (id, round_id),
    EXCLUDE USING gist (room_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&)
        WHERE (cancelled_at IS NULL)
);
CREATE INDEX presentation_slots_round_idx ON presentation_slots(round_id, starts_at, id);

CREATE TABLE presentation_bookings (
    id UUID PRIMARY KEY,
    round_id UUID NOT NULL,
    slot_id UUID NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    cancelled_at TIMESTAMPTZ,
    cancellation_reason TEXT,
    FOREIGN KEY (slot_id, round_id) REFERENCES presentation_slots(id, round_id),
    UNIQUE (id, round_id, user_id)
);
CREATE UNIQUE INDEX presentation_booking_active_slot ON presentation_bookings(slot_id) WHERE cancelled_at IS NULL;
CREATE UNIQUE INDEX presentation_booking_active_user ON presentation_bookings(round_id, user_id) WHERE cancelled_at IS NULL;
CREATE INDEX presentation_booking_user_idx ON presentation_bookings(user_id, created_at DESC, id);

CREATE TABLE presentation_waitlist_entries (
    id UUID PRIMARY KEY,
    queue_order BIGINT GENERATED ALWAYS AS IDENTITY,
    round_id UUID NOT NULL,
    slot_id UUID NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id),
    source_booking_id UUID,
    source_slot_id UUID REFERENCES presentation_slots(id),
    status TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting','promoted','withdrawn','cancelled','ineligible')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at TIMESTAMPTZ,
    CHECK ((source_booking_id IS NULL) = (source_slot_id IS NULL)),
    FOREIGN KEY (slot_id, round_id) REFERENCES presentation_slots(id, round_id),
    FOREIGN KEY (source_booking_id, round_id, user_id) REFERENCES presentation_bookings(id, round_id, user_id)
);
CREATE INDEX presentation_waitlist_fifo ON presentation_waitlist_entries(slot_id, queue_order) WHERE status = 'waiting';
CREATE UNIQUE INDEX presentation_waitlist_active_user ON presentation_waitlist_entries(round_id, user_id) WHERE status = 'waiting';
CREATE INDEX presentation_waitlist_user_idx ON presentation_waitlist_entries(user_id, created_at DESC, id);

CREATE TABLE presentation_booking_events (
    id UUID PRIMARY KEY,
    round_id UUID NOT NULL REFERENCES presentation_rounds(id),
    booking_id UUID REFERENCES presentation_bookings(id),
    actor_id UUID REFERENCES users(id),
    user_id UUID REFERENCES users(id),
    slot_id UUID NOT NULL REFERENCES presentation_slots(id),
    previous_slot_id UUID REFERENCES presentation_slots(id),
    event_type TEXT NOT NULL,
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX presentation_events_round_idx ON presentation_booking_events(round_id, created_at DESC, id);

CREATE TABLE presentation_idempotency (
    user_id UUID NOT NULL REFERENCES users(id),
    key TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    response JSONB NOT NULL,
    PRIMARY KEY (user_id, key)
);

CREATE FUNCTION prevent_presentation_account_deletion() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL AND (
        EXISTS (SELECT 1 FROM presentation_bookings b JOIN presentation_slots s ON s.id=b.slot_id
            WHERE b.user_id=OLD.id AND b.cancelled_at IS NULL AND s.ends_at>now())
        OR EXISTS (SELECT 1 FROM presentation_waitlist_entries w JOIN presentation_slots s ON s.id=w.slot_id
            WHERE w.user_id=OLD.id AND w.status='waiting' AND s.starts_at>now())
        OR EXISTS (SELECT 1 FROM presentation_rounds r JOIN presentation_slots s ON s.round_id=r.id
            WHERE r.organizer_id=OLD.id AND s.cancelled_at IS NULL AND s.ends_at>now())
    ) THEN
        RAISE EXCEPTION USING ERRCODE='23514', CONSTRAINT='presentation_account_has_commitments',
            MESSAGE='account has upcoming presentation commitments';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER presentation_account_deletion BEFORE UPDATE OF deleted_at ON users
FOR EACH ROW EXECUTE FUNCTION prevent_presentation_account_deletion();
