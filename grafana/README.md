# Grafana and Prometheus monitoring

The monitoring profile provisions Grafana dashboards and the Prometheus data source at startup.

```powershell
Copy-Item .env.example .env
docker compose --profile monitoring up --build -d
```

On subsequent runs, keep your existing `.env`. You can also use `task monitoring-up`.

| Component | Default |
| --- | --- |
| Grafana | http://localhost:3001 |
| API overview | http://localhost:3001/d/go-api-overview/go-api-overview |
| Grafana username | `admin` |
| Local Grafana password | `change-me-grafana-local-password` |
| Prometheus | http://localhost:9090 |
| Prometheus targets | http://localhost:9090/targets |
| API metrics | http://localhost:8000/metrics |

Configure credentials with `GRAFANA_ADMIN_USER` and `GRAFANA_ADMIN_PASSWORD`. The host ports come from `GRAFANA_PORT` and `PROMETHEUS_PORT` and bind to loopback. Grafana connects to `http://prometheus:9090` on the Docker network. Prometheus scrapes the `go-api` job every ten seconds.

## Reading the dashboard

The overview includes scrape health, HTTP request rates and percentiles, route and authentication breakdowns, process CPU and memory, Go runtime metrics, and scrape performance. The Job and Instance filters select targets. HTTP route and method filters apply to the corresponding HTTP panels. In-flight requests are aggregated. Health and Swagger traffic is excluded from business request rates and latency.

A successful scrape shows that Prometheus can reach `/metrics`. Check `/ready` for application dependencies. CPU is expressed in cores, RSS refers to the Go process, and percentiles are histogram estimates. Without requests, latency panels can have no data. Dashboard colors are starting points for investigation.

## Verification

Wait for several scrapes, then generate read-only sample traffic. The traffic includes intentional 401 and 404 responses.

```powershell
python scripts/monitoring_traffic.py --duration 60
```

Check provisioning, data source health, and PromQL queries. Supply the actual Grafana credentials in the shell environment.

```powershell
$env:GRAFANA_ADMIN_USER='admin'
$env:GRAFANA_ADMIN_PASSWORD='change-me-grafana-local-password'
python scripts/check_monitoring.py
```

```powershell
python scripts/check_monitoring.py --grafana-url http://localhost:3005 --prometheus-url http://localhost:9095
```

Pass `--job NEW_JOB` if you change the API scrape job.

## Maintenance

| File | Purpose |
| --- | --- |
| `grafana/provisioning/datasources/prometheus.yml` | Prometheus connection with UID `prometheus` |
| `grafana/provisioning/dashboards/default.yml` | Dashboard file provider |
| `grafana/dashboards/go-api-overview.json` | Panels, queries, and variables |
| `prometheus/prometheus.yml` | Scrape targets and interval |

Edit the dashboard JSON for permanent panel changes. The provider polls every 30 seconds. Restart the affected service after changing data source or scrape settings.

```bash
docker compose --profile monitoring restart grafana prometheus
docker compose --profile monitoring logs --tail=100 grafana prometheus
```

The stack keeps Grafana and Prometheus data in separate volumes. Prometheus retains 15 days. Use `docker compose down` to stop the stack while retaining data. The `-v` flag removes the stack's volumes.

Initial Grafana credentials apply when the database is first created. Update a running instance in the UI or with the CLI.

```bash
docker compose exec grafana grafana cli --homepath /usr/share/grafana admin reset-admin-password NEW_PASSWORD
```

See [Grafana provisioning](https://grafana.com/docs/grafana/latest/administration/provisioning/).
