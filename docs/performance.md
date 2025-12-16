# Performance validation

## Dataset and workload

Use a dedicated benchmark database. The seed command fails on a duplicate benchmark user, never deletes existing data, and requires explicit opt-in. It inserts 1.2 million transactions for one hot user (a conservative report workload), distributed across 2024–2025 with 25% income and 75% expenses, then vacuums/analyzes the table. It is not representative of every production distribution.

```sh
export BENCH_PASSWORD='a-long-local-benchmark-password'
ALLOW_SYNTHETIC_SEED=true go run ./cmd/seed -rows 1200000
# Or, with Compose running against a dedicated benchmark volume:
docker compose run --rm --entrypoint seed -e ALLOW_SYNTHETIC_SEED=true -e BENCH_PASSWORD="$BENCH_PASSWORD" api -rows 1200000
python3 scripts/load.py --mode transactions --requests 1000 --concurrency 8 --output results/transactions.json
python3 scripts/load.py --mode monthly --requests 1000 --concurrency 8 --output results/monthly.json
python3 scripts/load.py --mode yearly --requests 1000 --concurrency 8 --output results/yearly.json
```

Samples include authentication middleware, SQL and JSON serialization. Login and 20 warmups are excluded. p95 uses the nearest-rank successful HTTP sample; failed requests are reported separately and cause a nonzero exit. Record hardware, Go/Postgres versions, DB row counts, deployment settings, pool size, concurrency, warm/cold cache, git revision, and raw JSON. Vary hot user, category and date distributions before generalizing. Compare equal response shapes and page sizes.

To support a **32% reduction**, collect baseline and optimized samples under identical conditions; compute `(baseline_p95 - optimized_p95) / baseline_p95 * 100`. 210→142 ms is approximately 32.38%. The old Java API returns an unbounded list; comparing that response to a 50-row Go page measures both a contract change and query optimization. It cannot honestly attribute the whole difference to indexes. For a controlled index comparison, use two cloned benchmark databases with the same Go API and data, remove only the four `transactions_*` secondary indexes in the baseline clone, analyze both, and alternate runs. Never drop indexes in a production database.

## Query plans

```sql
SELECT count(*) FROM transactions;
EXPLAIN (ANALYZE, BUFFERS, SETTINGS)
SELECT id,category_id,type,amount,date,description
FROM transactions WHERE user_id=(SELECT id FROM users WHERE username='bench@example.test')
AND date>='2025-01-01' AND date<'2026-01-01'
ORDER BY date DESC,id DESC LIMIT 51;
```

Save `EXPLAIN (ANALYZE, BUFFERS)` for the report CTE in `internal/api/reports.go` as well, substituting the user and date bounds. Window sums run over aggregated months. The income and expense branches explicitly match the partial covering index predicates. PostgreSQL may choose sequential scans for broad ranges; an index's existence does not prove its benefit. `VACUUM ANALYZE` affects visibility maps and index-only scans. Use Datadog child spans to distinguish SQL duration from HTTP duration.

## Prometheus

Compose scrapes every 15 seconds with a separate secret. Metrics labels use route templates and bounded methods, not user IDs, email addresses or raw URLs. Health and scrape requests are excluded from application counters.

```promql
sum(increase(financex_http_requests_total[24h]))
sum by (route,status) (rate(financex_http_requests_total[5m]))
histogram_quantile(0.95, sum by (le,route) (rate(financex_http_request_duration_seconds_bucket[5m])))
```

For a foreground 1,800/day synthetic soak (approximately 24 hours):

```sh
python3 scripts/load.py --mode daily --requests 1800 --output results/daily.json
```

This sends one mixed endpoint request every 48 seconds, plus 20 warmups and login. Prometheus includes warmup/login traffic; isolate the measurement window. Do not equate an 1,800-request burst with a day of production monitoring.

## Datadog

The service uses the official v2 Go tracer and custom Gin/GORM spans. HTTP resources use route templates; SQL span resources use table names without SQL values. `Raw().Scan()` spans measure query dispatch and scanning separately from surrounding HTTP work; this is application instrumentation rather than the official GORM integration. Tracing is disabled by default.

Set `DD_API_KEY`, `DD_SITE`, `DD_TRACE_ENABLED=true`, and a revision in `DD_VERSION` in `.env`, then:

```sh
docker compose --profile datadog up --build -d
```

Filter APM by `service:financex`, environment and version, then by `http.request` resource. Compare identical time windows and workloads; save the APM dashboard/export proving p95, errors and sample counts. No Datadog account credentials were supplied during migration, so a Datadog-validated result cannot be asserted here. See [Datadog Go documentation](https://docs.datadoghq.com/tracing/trace_collection/dd_libraries/go/) and [GORM performance guidance](https://gorm.io/docs/performance.html).
