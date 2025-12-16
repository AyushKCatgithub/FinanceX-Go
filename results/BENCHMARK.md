# Local synthetic benchmark — 2026-12-24

Go 1.27.5, PostgreSQL 18.7 (Postgres.app), macOS 26.6.2 arm64. API and database run on the same host over loopback, outside Docker. Gin release mode; Datadog disabled. PostgreSQL shared_buffers=128MB, default work_mem=4MB; GORM pool maximum 20, idle 5. CPU/RAM were not captured. No git repository existed in the destination workspace at measurement time.

Seed: 1,200,000 rows for one synthetic hot user; 2024–2025, 25% income / 75% expense, six default categories (two used), VACUUM ANALYZE completed. The measured 2025 yearly report includes 599,028 rows within that table. Eight concurrent clients, 500 requests per endpoint, 20 warmups excluded per endpoint. Endpoints measured separately. These short warm-cache runs are development evidence, not sustained production measurements. Transaction response is a 50-row page.

| Endpoint | HTTP p50 | HTTP p95 | Samples | Failures |
| --- | --- | --- | --- | --- |
| transactions | 1.65 ms | 6.03 ms | 500 | 0 |
| monthly | 9.10 ms | 15.67 ms | 500 | 0 |
| yearly | 105.26 ms | 138.04 ms | 500 | 0 |

Raw successful/failed timings are saved in `transactions.json`, `monthly.json`, and `yearly.json` beside this document (generated files are gitignored). `query-plans.txt` captures plans; both report branches use covering partial index-only scans with zero heap fetches in that plan. Exact request paths, workload code and percentile calculation are in `scripts/load.py`.

Measured macOS server binary SHA-256: `827fc3c2d2dc19cafc1cd27304fe2ccac784de0ebfc4b1be98cc420e114956cd`.

Verified: PostgreSQL integration tests with race detector, Casbin admin policy, cross-user access rejection, report year boundaries and window totals, exact decimal amounts, invalid JWT rejection, HTTP→SQL tracing relationships with the Datadog mock tracer, go vet, module checksums, Linux arm64 static compilation, Compose configuration. Docker image/runtime and live Prometheus scraping were not tested because the Docker daemon was stopped. The API's authenticated Prometheus exposition was checked locally.

Not established: 210→142 ms / 32% baseline improvement, a full day of 1,800 requests, production volume, or live Datadog APM validation. Instructions to gather those are in `docs/performance.md`. Reproduce and retain evidence before using those exact résumé claims.
