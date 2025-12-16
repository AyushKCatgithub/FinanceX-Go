# FinanceX

Personal finance backend migrated from the Java/Spring project at `/Users/machinex/Desktop/JAVA/FinanceX` into Go. Uses Gin, Casbin, PostgreSQL, GORM, JWT, Docker, Prometheus and optional Datadog tracing. The Java source is left intact.

## Run

Requires Go 1.27 and PostgreSQL 18, or Docker Compose v2.

```sh
cp .env.example .env
# Edit .env: generate real random secrets, e.g. openssl rand -hex 32.
docker compose up --build -d
curl http://localhost:8080/readyz
```

Compose reads `.env`. Running Go directly requires exporting environment variables yourself:

```sh
export DATABASE_URL='host=localhost port=5432 user=financex password=YOUR_PASSWORD dbname=financex sslmode=disable TimeZone=UTC'
export JWT_SECRET='YOUR_RANDOM_SECRET_AT_LEAST_32_BYTES'
export METRICS_TOKEN='YOUR_RANDOM_METRICS_TOKEN'
GIN_MODE=release go run ./cmd/server
```

Use TLS for remote database connections and serve the API behind an HTTPS reverse proxy. Local Compose publishes only loopback ports. Startup applies the embedded versioned migration under a PostgreSQL advisory lock; use a new database for this schema. There is no default admin password. Promote a reviewed account using database administration: `UPDATE users SET role='ROLE_ADMIN' WHERE username='your-email';`. Role changes take effect on the next request. JWT lifetime is one hour; rotate the signing secret to invalidate all tokens.

## API

Send `Authorization: Bearer TOKEN` on all routes except auth and health. JSON errors use `{"error":"message"}`. Unknown JSON fields are rejected. Registration always creates a regular user. Passwords require 12–72 bytes and are bcrypt hashed. `username` is an email address normalized to lowercase. Dates use `YYYY-MM-DD` in UTC. Amounts accept plain decimal JSON strings or numbers (no scientific notation) and return strings; maximum 16 integer digits and two fractional digits. This is a single-currency ledger; currencies are not mixed or converted.

| Method | Route | Body / behavior |
| --- | --- | --- |
| POST | `/api/auth/register` (alias `/signup`) | `username,password,fullName,phoneNumber` → 201 |
| POST | `/api/auth/login` | `username,password` → `token,userId,expiresIn` |
| GET | `/api/auth/check` | Public liveness |
| GET / POST | `/api/categories` | POST: `name,type` (`INCOME` or `EXPENSE`) |
| DELETE | `/api/categories/{name}` | Delete own custom category, 409 if referenced |
| GET | `/api/transactions` (alias `/filter`) | Bounded cursor page |
| POST / PUT | `/api/transactions[/{id}]` | `amount,date,category,description` |
| DELETE | `/api/transactions/{id}` | Owner only, 204 |
| GET / POST | `/api/goals` | POST: `goalName,goalAmount,targetDate` |
| PUT / DELETE | `/api/goals/{id}` | Full replacement / deletion, owner only |
| GET | `/api/reports/monthly/{year}/{month}` | Category totals and running monthly net |
| GET | `/api/reports/yearly/{year}` | Category totals and running yearly net |
| GET | `/api/admin/stats` | Casbin admin policy; aggregate counts only |
| GET | `/healthz`, `/readyz` | Process / database health |
| GET | `/metrics` | Separate bearer `METRICS_TOKEN` |

Example:

```sh
curl -X POST localhost:8080/api/auth/register -H 'Content-Type: application/json' \
  -d '{"username":"you@example.com","password":"a-long-random-password","fullName":"Your Name","phoneNumber":"+919876543210"}'
curl -X POST localhost:8080/api/auth/login -H 'Content-Type: application/json' \
  -d '{"username":"you@example.com","password":"a-long-random-password"}'
curl -X POST localhost:8080/api/transactions -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"amount":"125.50","date":"2026-12-01","category":"Food","description":"Groceries"}'
```

Transactions return `{items,nextCursor,limit}`. Parameters: `limit` (1–200, default 50), `cursor`, `startDate`, `endDate`, `category`, `type`. Pass `nextCursor` with the same filters for the next page; dates and IDs provide stable ordering. Goals are bounded by `limit` (default 50, max 200); use `afterId` to retrieve subsequent IDs. Category names are case-insensitively unique per owner; defaults cannot be overridden. Reports preserve the Java `totalIncome`/`totalExpense` category maps and `netSaving`, adding scalar totals and monthly breakdowns. Missing activity months are omitted; running totals start at the requested period, not lifetime savings.

## Fixes during migration

- Removed role selection at signup and the hardcoded `admin/admin` account.
- Fixed category lookup/deletion that could access another user's custom category.
- Scope reads and mutations to authenticated owners, including administrators. Admin role grants only explicitly configured Casbin routes.
- Replaced binary floating-point money with PostgreSQL `numeric(18,2)` and Go decimals.
- Validate dates consistently on create and update; transaction updates now update the date.
- Return explicit DTOs with no password hashes or nested user entities.
- Replace unbounded transaction loading with indexed keyset pagination, and in-memory reporting with SQL aggregation and window functions.
- Goal progress is calculated in SQL within start/target dates, excludes future entries, and clamps percentage to 0–100. Savings contribute independently to each goal; goals do not allocate funds.
- Apply request size/deadline limits, database pool bounds, graceful shutdown, and generic database errors.

## Verification and performance evidence

```sh
go test -race ./...
# Set this to a disposable PostgreSQL database with CREATE SCHEMA permission.
TEST_DATABASE_URL="$DATABASE_URL" make integration
```

Integration tests create and clean up an isolated schema. Tests without `TEST_DATABASE_URL` explicitly skip PostgreSQL coverage. See [performance procedure](docs/performance.md) for 1.2M-row seeding, p95 sampling, Prometheus queries and Datadog setup. See [data migration](docs/migration.md) for existing Java database cutover.

The résumé's 210→142 ms, 380 ms p95, 1,800 requests/day and Datadog validation are evidence requirements, not values guaranteed by this code. See [measured local results](results/BENCHMARK.md) for the completed synthetic run. An authenticated synthetic request volume demonstrates a test workload, not production usage.
