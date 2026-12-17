# Go runtime profiling

The optional pprof listener exposes Go runtime diagnostics on its own port. It is disabled by default.

## Local startup

Configure the listener in `.env` and run `go run ./cmd/api` or `task pprof-run`. Browse http://127.0.0.1:6060/debug/pprof/ for the index.

```dotenv
PPROF_ENABLED=true
PPROF_ADDR=127.0.0.1:6060
PPROF_BLOCK_PROFILE_RATE=0
PPROF_MUTEX_PROFILE_FRACTION=0
```

## Docker

```bash
docker compose -f docker-compose.yml -f docker-compose.pprof.yml up --build -d
```

Enable monitoring alongside profiling with the following command.

```bash
docker compose -f docker-compose.yml -f docker-compose.pprof.yml --profile monitoring up --build -d
```

The overlay binds inside the container on port 6060 and publishes only to host loopback. Change the host port with `PPROF_HOST_PORT`. Containers on shared API networks can reach the internal listener. To disable the overlay, set `PPROF_ENABLED=false` and recreate the API with the base Compose file.

```bash
docker compose -f docker-compose.yml up -d --force-recreate api
```

## Profiles

| Path under `/debug/pprof/` | What it shows |
| --- | --- |
| `profile?seconds=10` | CPU samples over ten seconds |
| `heap` or `heap?gc=1` | Live Go heap samples, optionally after forced GC |
| `allocs` | Allocation samples |
| `goroutine` or `goroutine?debug=2` | Goroutine profile or full text stacks |
| `block` | Blocking events when sampling is enabled |
| `mutex` | Lock contention when sampling is enabled |
| `threadcreate` | Thread creation stacks |
| `trace?seconds=5` | Runtime execution trace |
| `cmdline` and `symbol` | Standard Go diagnostics |

### CPU

Generate representative API load while collecting CPU samples. Only one CPU profile can run at a time.

```bash
go tool pprof -top "http://127.0.0.1:6060/debug/pprof/profile?seconds=10"
```

On PowerShell, save and inspect a profile as follows. Graphviz is needed for some graph views.

```powershell
Invoke-WebRequest 'http://127.0.0.1:6060/debug/pprof/profile?seconds=10' -OutFile cpu.pprof
go tool pprof -top cpu.pprof
go tool pprof -http=127.0.0.1:8081 cpu.pprof
```

### Heap and goroutines

```bash
go tool pprof -top "http://127.0.0.1:6060/debug/pprof/heap"
go tool pprof -alloc_space -top "http://127.0.0.1:6060/debug/pprof/allocs"
go tool pprof -top "http://127.0.0.1:6060/debug/pprof/goroutine"
```

```powershell
Invoke-WebRequest 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=2' -OutFile goroutines.txt
```

Heap samples describe Go allocations. Use process RSS metrics to track total resident memory.

### Blocking and mutex contention

Enable sampling temporarily and restart the API before collecting profiles. Higher block values sample approximately once per specified number of blocked nanoseconds. A mutex setting of N samples roughly one in N contention events. Zero disables each sampler.

```dotenv
PPROF_BLOCK_PROFILE_RATE=1
PPROF_MUTEX_PROFILE_FRACTION=1
```

```bash
go tool pprof -top "http://127.0.0.1:6060/debug/pprof/block"
go tool pprof -top "http://127.0.0.1:6060/debug/pprof/mutex"
```

### Runtime trace

```powershell
Invoke-WebRequest 'http://127.0.0.1:6060/debug/pprof/trace?seconds=5' -OutFile trace.out
go tool trace -http=127.0.0.1:8082 trace.out
```

Keep the listener private. Use an SSH tunnel or port-forward for remote access and treat captured profiles as private diagnostic data. A busy pprof port prevents startup when profiling is enabled. The API and diagnostic listener use graceful shutdown with `HTTP_SHUTDOWN_TIMEOUT`.

References: [net/http/pprof](https://pkg.go.dev/net/http/pprof) and [Go sampling controls](https://pkg.go.dev/runtime#SetBlockProfileRate).
