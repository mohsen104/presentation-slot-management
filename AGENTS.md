# Presentation Slot Management
Applies to this entire repository. Commands run from the repository root.
Go 1.27, Gin, PostgreSQL/pgx, SQLC, Redis, slog, Prometheus, Swagger.
Use the item module as the example. Route → handler → service → repository → SQLC.
Keep platform and pkg independent of feature modules. Wire in internal/app/container.go.
Use English identifiers/comments/messages. Keep DTOs separate from domain entities.
Services normalize and validate inputs, map repository sentinels to application errors.
Repositories use database.Executor(ctx, pool) to participate in transactions.
SQL changes require paired migrations and regeneration; never hand-edit generated SQLC or docs.
Auth and user modules are generic infrastructure features. Item remains the independent CRUD example.
Account routes are self-scoped and require an authenticated active account. Organizer privileges are explicit and round management is owner-scoped.
Hash passwords only via security helpers. Never expose hashes/tokens in logs.
Protect private routes with AuthenticateAccount, not token validation alone.
Session writes acquire the user row before token rows. Keep that lock order.
No tenancy is implemented.
Do not assume public sample routes provide access control.
Run go test ./..., go test -race ./..., go vet ./..., and go build ./cmd/api after logic changes.
Use task sqlc and task swagger after changing SQL or Swagger annotations.
Add tests for use cases and error paths. Integration tests require TEST_DATABASE_URL and TEST_REDIS_ADDR.
Keep secrets in .env and out of deliverables. Update .env.example with config changes.

Files are private and owner-scoped. Do not expose object keys or accept owner IDs from request bodies.
Reserve quota and insert pending metadata in one transaction before object upload.
Only release quota after idempotent object deletion and an atomic state transition.
Do not delete fresh pending uploads; reconciliation waits for FILES_STALE_AFTER.
RustFS integration tests additionally require TEST_S3_ENDPOINT, TEST_S3_ACCESS_KEY, TEST_S3_SECRET_KEY.

Cache keys must pass through Cache.Key, including Lua scripts and raw Client commands.
Profile cache fills use snapshot generations; never add an unconditional profile SET.
File request deadlines override ordinary HTTP body/write deadlines. Keep stale cleanup beyond active uploads.
Streaming failures after headers abort with http.ErrAbortHandler; recovery must rethrow that sentinel.
Download completion metrics are separate from committed HTTP status and use bounded result labels.
Deleted-account files are retained by default; only configured positive retention opts into durable purge.

Startup account seeding is optional and insert-only. Never reset existing credentials,
restore soft-deleted identities, or create privileged roles as part of seeding.
Read the seed password from configuration; never include a password default or log it.

Notifications use shared content plus independent owner-scoped recipient rows; no event-log or RBAC tables.
Cross-module callers depend on internal/contracts/notification.Sender, not HTTP handlers or repositories.
Publish invalidations only via AfterCommit; propagate nested transaction errors to the owner.
Pub/Sub channels must use Cache.Key. Redis failure after commit must not fail the committed send.
Keep SSE outside ordinary request deadlines, bound each write and queue, and close streams on shutdown.
Management routes require explicit product authorization; names/seed accounts never imply privileges.
Group/role targets require a product resolver. Keep default retention disabled and fan-out bounded.

Presentation writes serialize by round and publish notifications after commit. Keep the
partial uniqueness constraints, FIFO queue ordering and room exclusion constraint.
