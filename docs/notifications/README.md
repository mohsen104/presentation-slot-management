# In-app notifications

PostgreSQL stores the inbox. Redis Pub/Sub and SSE notify connected clients when to refresh. Management routes are disabled by default.

## Run and try it

```sh
docker compose --profile monitoring up --build -d
```

Migration 6 adds the inbox tables. Log in and substitute your access token below.

```sh
curl -N http://localhost:8000/api/v1/notifications/stream \
  -H "Authorization: Bearer TOKEN"
```

From another terminal, substitute an active recipient's UUID and send a notification.

```sh
docker compose exec -T api ./notify <<'JSON'
{
  "target": {"type": "user", "user_id": "USER_UUID"},
  "title": "Welcome",
  "body": "Notifications are ready.",
  "type": "success",
  "priority": "normal",
  "source": "demo",
  "data": {"action_url": "/notifications"},
  "idempotency_key": "demo:welcome:v1"
}
JSON
```

The CLI reads a bounded JSON document on stdin and uses the deployment's database and Redis configuration. The SSE connection emits `connected` followed by `notification.created`. Load the authoritative inbox and unread count through REST.

## API

Routes use the default `/api/v1` prefix. All require a valid Bearer token.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/notifications` | List with cursor, limit, unread, type, and source filters |
| GET | `/notifications/:id` | Get a notification from your inbox |
| GET | `/notifications/unread-count` | Count visible unread notifications |
| GET | `/notifications/stream` | Subscribe to inbox changes |
| PATCH | `/notifications/:id/read` | Mark one as read |
| PATCH | `/notifications/:id/unread` | Mark one as unread |
| PATCH | `/notifications/read` | Mark selected IDs as read with `{"ids":["UUID"]}` |
| PATCH | `/notifications/read-all` | Mark all visible entries as read |
| DELETE | `/notifications/:id` | Soft-delete one inbox entry |
| DELETE | `/notifications` | Soft-delete all visible inbox entries |
| POST | `/admin/notifications` | Send to an audience |
| GET | `/admin/notifications` | List send history |
| GET | `/admin/notifications/:id` | Fetch shared notification content |
| GET | `/admin/notifications/:id/recipients` | List recipients and their inbox state |

The list response uses `data.items`, `next_cursor`, and `has_more`. Foreign IDs return 404. A repeated read or delete avoids publishing duplicate change events. Bulk reading validates ownership before modifying entries. Management endpoints require `NOTIFICATION_ADMIN_ENABLED=true` and an implementation of `AdminAuthorizer.CanManageNotifications` injected into `application.NotificationAuthorizer`.

## Storage

| Table | Contents |
| --- | --- |
| `notifications` | ID, title, body, type, priority, JSON data, source, creator, timestamps, optional expiry, idempotency key, request hash |
| `notification_recipients` | ID, notification ID, user ID, read time, deleted time, creation time |

The recipient pair is unique per notification and user. Reads and deletes affect only that recipient. Expired notifications leave the user's inbox and unread count. Positive `NOTIFICATION_RETENTION_DAYS` enables hourly deletion of old rows in batches up to 1,000. The default `0` retains history. Purging a row also removes its idempotency key.

## Send from a Go module

Inject `application.Notifications.Service` as a `notification.Sender`.

```go
import (
    "context"
    "github.com/google/uuid"
    notification "github.com/yourorg/my-app/internal/contracts/notification"
)

type Service struct {
    notifications notification.Sender
}

func (s *Service) NotifyOrderReady(ctx context.Context, userID, orderID uuid.UUID) error {
    _, err := s.notifications.Send(ctx, notification.SendInput{
        Target: notification.User(userID),
        Title: "Order ready",
        Body: "Open the order to view its details.",
        Type: "success",
        Priority: "normal",
        Source: "orders",
        Data: map[string]any{"order_id": orderID.String(), "action_url": "/orders/" + orderID.String()},
        IdempotencyKey: "orders:ready:" + orderID.String(),
    })
    return err
}
```

Targets can be `notification.User(id)`, `notification.Users(ids...)`, `notification.All()`, `notification.Group("team:42")`, or `notification.Roles("editor")`. Inject a `RecipientResolver` for group and role audiences. `All()` snapshots active users at send time. The default limit is 1,000 recipients per send. Exceeding the limit rejects the whole operation.

Titles and bodies are plain text. The JSON `data` field has a 16 KiB limit and any `action_url` must be an internal path. Content and recipient inserts are atomic. An enclosing transaction controls commit and dispatch. Return send errors to the outer transaction to roll it back.

Use a unique, namespaced idempotency key per business event. Matching retries return the same notification ID and use the original recipients. Reusing the key with a different payload yields a conflict.

## SSE synchronization

Each replica distributes events to its local hub. Namespaced Redis Pub/Sub fans out committed changes to other replicas. Refetch the list and unread count on `connected`, `notification.created`, `notification.read`, `notification.unread`, `notification.read_all`, `notification.deleted`, `notification.deleted_all`, and `notification.sync_required`.

The stream sends heartbeats every 15 seconds and periodic resync hints every 30 seconds by default. It closes when the access token expires. Refresh and reconnect with the normal auth endpoints. Use the [browser fetch client](client.js) to send Bearer credentials, reconnect, and coalesce refreshes. Use a single connection per tab and stop it on logout or unmount. Disable proxy buffering and configure an idle timeout longer than the heartbeat.

Events are ephemeral. When a client misses an event or Redis reconnects, reload the database-backed inbox. A slow client with a full queue is disconnected to let it reconnect and resync. Default stream limits are 10 per user and 2,000 total per replica.

## Monitoring and tests

Grafana provisions **Go API · Notifications** with connections, Redis errors, event throughput, dropped events, and publish/write latency. Metric labels omit recipient IDs, notification IDs, and content.

```sh
# From the project root, using disposable services:
TEST_DATABASE_URL='postgres://...' TEST_REDIS_ADDR='localhost:6379' task notifications-test
# Check provisioned dashboards and queries:
python3 scripts/check_monitoring.py
```
