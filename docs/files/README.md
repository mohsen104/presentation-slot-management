# Private file management with RustFS

The file module stores objects in RustFS and metadata, ownership, and quotas in PostgreSQL. All operations use the authenticated account. Storage keys and owner IDs are assigned internally.

## Setup

Copy `.env.example` to `.env` and start the stack.

```bash
docker compose up --build -d
```

The API creates the private bucket at startup and requires versioning to be disabled. Compose connects to `http://rustfs:9000`. The host S3 endpoint is `http://localhost:9000` and the console is `http://localhost:9001`. The console uses the credentials in `RUSTFS_ACCESS_KEY` and `RUSTFS_SECRET_KEY`. The default bucket is `app-files`.

To run the API as a local Go process, use the commands below and set the PostgreSQL, Redis, and S3 addresses to their mapped host ports in `.env`.

```bash
docker compose up -d postgres redis rustfs
docker compose run --rm migrate
go run ./cmd/api
```

Set `STORAGE_ENABLED=true` to register file routes in a native run. The full Compose configuration enables RustFS and sets the API credentials from the same RustFS variables.

## API

Each route requires a Bearer access token.

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/api/v1/files` | Upload one file and return metadata |
| GET | `/api/v1/files` | List owned files |
| GET | `/api/v1/files/usage` | View usage, quota, and size limit |
| GET | `/api/v1/files/:id` | Get owned file metadata |
| PATCH | `/api/v1/files/:id` | Change display name and description |
| GET | `/api/v1/files/:id/download` | Stream the owned file as an attachment |
| DELETE | `/api/v1/files/:id` | Delete the object and soft-delete metadata |

Missing or foreign IDs return 404. Upload accepts multipart with one `file` part and one optional `description`. The checksum and MIME are derived from file content. Responses include ID, original name, display name, description, size, detected MIME, SHA-256, status, and timestamps. Display names have a 255-character limit and descriptions a 2,000-character limit.

### PowerShell

Register an account, then use its credentials to log in and upload.

```powershell
$base = 'http://localhost:8000/api/v1'
$login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' -Body '{"email":"user@example.com","password":"Example-Password-123!"}'
$token = $login.data.access_token
$headers = @{ Authorization = "Bearer $token" }
$uploaded = curl.exe --silent --show-error -X POST "$base/files" -H "Authorization: Bearer $token" -F "file=@C:\path\example.pdf" -F "description=My document" | ConvertFrom-Json
$id = $uploaded.data.id
Invoke-RestMethod -Uri "$base/files/$id" -Headers $headers
Invoke-WebRequest -Uri "$base/files/$id/download" -Headers $headers -OutFile downloaded.pdf
Invoke-RestMethod -Uri "$base/files/usage" -Headers $headers
```

### Linux and macOS

```bash
curl -X POST http://localhost:8000/api/v1/files \
  -H "Authorization: Bearer YOUR_ACCESS_TOKEN" \
  -F 'file=@./example.pdf' \
  -F 'description=My document'
```

### Editing, listing, and deleting

```powershell
Invoke-RestMethod -Method Patch -Uri "$base/files/$id" -Headers $headers -ContentType 'application/json' -Body '{"name":"report.pdf","description":""}'
Invoke-RestMethod -Uri "$base/files?search=report&mime=application/pdf&status=ready&sort_by=size_bytes&sort_dir=desc&page=1&limit=20" -Headers $headers
Invoke-RestMethod -Method Delete -Uri "$base/files/$id" -Headers $headers
```

Lists support search, MIME and status filters, pagination, and sorting by `created_at`, `name`, or `size_bytes`. Downloads return binary content as a private attachment. A truncated stream terminates the connection and records a failed outcome.

## Limits and consistency

| Variable | Default |
| --- | --- |
| `FILES_MAX_BYTES` | 10 MiB |
| `FILES_QUOTA_BYTES` | 100 MiB per account |
| `FILES_MAX_CONCURRENT_UPLOADS` | 4 per replica |
| `FILES_ALLOWED_MIMES` | JPEG, PNG, GIF, WebP, PDF, plain text, ZIP |
| `FILES_UPLOAD_TIMEOUT` | 2 minutes |
| `FILES_DOWNLOAD_TIMEOUT` | 5 minutes |
| `S3_REQUEST_TIMEOUT` | 10 seconds |
| `FILES_CLEANUP_INTERVAL` | 1 minute |
| `FILES_STALE_AFTER` | 15 minutes |
| `FILES_DELETED_USER_RETENTION` | `0s` retains deleted accounts' files |

Uploads buffer bounded content in memory. The configured per-file maximum cannot exceed 100 MiB. MIME detection screens allowed types. Downloads always use attachment disposition.

Quota reservation and pending metadata are committed before a PUT. A successful PUT transitions the row to ready. Deletion persists deleting status, removes the object, then releases quota and marks the row deleted in a transaction. The worker retries incomplete deletions and cleans stale pending rows. Deleting a fresh pending file returns 409. Storage failures can yield 503 and can be retried. After an ambiguous upload result, check the file list before retrying because duplicate uploads create separate records.

Use a dedicated bucket and back it up alongside its PostgreSQL metadata. Migrations 4–5 install file tables and indexes. Compose retains object data in `rustfs_data` and logs in `rustfs_logs`. Use `docker compose down` to stop without deleting volumes.

## Integration tests

Set the database and Redis test variables from the root README and supply a disposable RustFS instance.

```powershell
$env:TEST_S3_ENDPOINT='http://localhost:9000'
$env:TEST_S3_ACCESS_KEY='local-rustfs-access'
$env:TEST_S3_SECRET_KEY='local-rustfs-secret-change-this-32chars'
go test -race -count=1 ./...
```

The tests create isolated database schemas and buckets and cover ownership, file bytes, input limits, quota accounting, and cleanup.

References: [RustFS Docker installation](https://docs.rustfs.com/en/installation/container/docker) and [AWS SDK for Go v2](https://pkg.go.dev/github.com/aws/aws-sdk-go-v2/service/s3).
