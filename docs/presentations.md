# Presentation scheduling

All paths below are under `/api/v1` and require an active JWT-authenticated account. Swagger describes request and response schemas. A read of another user's private reservation or waitlist entry returns 404. Only explicitly granted organizers may create rooms and rounds. Round management and participant lists are restricted to the owner.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/presentation-rooms` | Discover rooms |
| POST | `/presentation-rooms` | Create a room |
| GET / POST | `/presentation-rounds` | List visible rounds or create a draft |
| GET / PATCH | `/presentation-rounds/{id}` | Read a visible round or update an owned round |
| POST | `/presentation-rounds/{id}/publish` | Publish an owned round |
| GET / POST | `/presentation-rounds/{id}/slots` | List slots or create one |
| POST | `/presentation-rounds/{id}/slots/generate` | Generate an exact number of contiguous slots |
| PATCH | `/presentation-slots/{id}` | Edit a future, unoccupied slot |
| POST | `/presentation-slots/{id}/cancel` | Cancel a future slot, its booking and pending entries |
| POST | `/presentation-slots/{id}/bookings` | Book an available slot |
| POST | `/presentation-bookings/{id}/cancel` | Cancel your reservation |
| POST | `/presentation-bookings/{id}/reschedule` | Move your reservation with `{"slot_id":"…"}` |
| POST | `/presentation-slots/{id}/waitlist` | Enter the FIFO queue with explicit consent |
| DELETE | `/presentation-waitlist/{id}` | Withdraw your pending queue entry |
| GET | `/me/presentation-bookings` | Read your reservations and cancellation status |
| GET | `/me/presentation-waitlist` | Read your queue history and position |
| GET | `/presentation-rounds/{id}/bookings` | Organizer's reservation list |
| GET | `/presentation-slots/{id}/waitlist` | Organizer's slot queue |
| GET | `/presentation-rounds/{id}/events` | Organizer's reservation audit history |

List requests accept `limit` (default 25, max 100) and `offset`. Times use RFC 3339 offsets. The round timezone records the organizer's intended display timezone. Slot generation steps through the supplied instants in elapsed minutes, including across daylight-saving transitions.

## Reservation and queue rules

- A round has up to 250 non-cancelled slots. Each user has at most one active booking and one waiting entry per round. Each slot has a capacity of one booking and up to 50 pending entries.
- Direct booking and queue entry are open from the booking start, inclusive, until the booking close, exclusive. An internal move can be requested until the configured rescheduling deadline. An existing waiter can still be promoted after booking closes, before the destination starts. A move from the queue is eligible only until the rescheduling deadline and while the source reservation remains active at its original slot.
- When a reservation frees a slot, the first eligible queued presenter is promoted in the same transaction. An automatic move can free another slot and promote its next waiter. A direct booking, cancellation or move withdraws any other pending request in the same round.
- A queue position is relative to pending entries. A queue whose slot has started can no longer promote anyone. Organizers can cancel future slots with a reason. Presenters cannot cancel past their deadline.
- PostgreSQL serializes writes within a round. Partial uniqueness protects active bookings and the GiST exclusion constraint protects room time ranges, including across rounds. Adjacent slots are allowed.
- Booking and manual rescheduling accept an optional `Idempotency-Key` header. Use a new printable key per intended operation and reuse it only to retry that same operation. A replay returns the original successful result. Fetch your current bookings to get the latest state.
- The booking transaction writes history and in-app notifications together. Notification SSE carries inbox invalidations after commit, and periodic sync covers missed Redis Pub/Sub messages. Timetable screens should refresh their own booking data after actions or on reconnect.
- An organizer grant can be revoked while the account remains the recorded owner. To resume management of that owner's schedules, restore the grant. Account self-deletion is blocked while the account has upcoming bookings, pending future queue entries or future slots in an owned round.

## Metrics

Run `docker compose --profile monitoring up --build -d` and open Grafana's **Presentation Slot Management** dashboard. It shows confirmed reservations, cancellations and moves, waitlist promotions, HTTP 409 conflicts, and p50/p95 wait duration for successful promotions. The panels use Prometheus and contain no user or booking IDs. Generate activity before checking the graphs. A latency percentile can show no data before a promotion.

## Verification

Run the standard integration suite against disposable PostgreSQL, Redis and RustFS instances using the environment variables listed in the [root README](../README.md). PostgreSQL must provide the `btree_gist` extension. Migration 7 installs it in `public` when needed and preserves it on rollback because other schemas may use it.

## Optional demo data

With a running development API and an organizer account, run `python3 scripts/seed_presentation_demo.py` and paste the organizer access token when prompted. The script creates and publishes a new sample round with a room and three future slots, and prints their IDs. Each invocation creates a distinct demo round.
