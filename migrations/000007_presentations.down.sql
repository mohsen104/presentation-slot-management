DROP TRIGGER presentation_account_deletion ON users;
DROP FUNCTION prevent_presentation_account_deletion();
DROP TABLE presentation_idempotency, presentation_booking_events, presentation_waitlist_entries,
    presentation_bookings, presentation_slots, presentation_rooms, presentation_rounds, presentation_organizers;
-- btree_gist may be shared by other applications in the database.
