# Java migration and cutover

The Go schema is intentionally separate from Hibernate's tables. No existing database was supplied or modified. Do not point the Go server at the Java database: startup expects the Go versioned schema and will fail on name collisions. Keep the Java project and database as the rollback source.

## Compatibility changes

Routes follow the Java controllers, with `/api/auth/signup` provided as an additional alias. Create now returns 201 and delete returns 204. Transaction lists use a page envelope; goals have bounded ID pagination. Dates use ISO everywhere, replacing the Java goal-create slash format. Decimal amounts return JSON strings. Public signup rejects `role`; passwords require 12 characters. Reports add scalar totals and running monthly savings while retaining category maps. Swagger UI was replaced with the route table and examples in README.

## Existing data

1. Back up and test restoration of the Java database. Pause writes during the final snapshot/cutover.
2. Export users, category, transaction and goal tables to an isolated staging schema. Confirm actual Hibernate table/column names from that database; the Java entities imply `users`, `category`, `transaction`, `goal` and snake_case columns, but the deployed naming strategy may differ.
3. Audit duplicate/case-colliding emails and category names, missing owners, null values, invalid roles/types, custom categories used by other users, default categories with owners, mismatched category/transaction types, nonpositive amounts, excess decimal places and inconsistent goal dates. Resolve each with an explicit business decision. Do not silently round money or assign ownership.
4. Initialize an empty Go database with the migration. Import staged users first, then categories, transactions and goals in a database transaction. Preserve IDs; reconcile the six seeded default categories by ID mapping before import. Map `is_custom=false` to a null category `user_id`; custom categories require an owner. Preserve reviewed `ROLE_USER` / `ROLE_ADMIN` roles, not user-supplied unchecked values.
5. Standard Spring BCrypt hashes (`$2a$` / `$2b$`) can be verified by Go bcrypt. Verify any `{bcrypt}` prefixes or different password encoders against actual exports; require password resets for incompatible hashes. Never copy plaintext passwords or create default admin credentials. Rotate JWT secrets and require re-login; Java tokens are not compatible with the new claims.
6. Cast reviewed amounts to `numeric(18,2)`. Preserve date-only values and normalize usernames consistently. Reset all four sequences using `setval(pg_get_serial_sequence('TABLE','id'), coalesce(max(id),1), max(id) IS NOT NULL)` for each target table, then analyze.
7. Reconcile row counts, per-user/per-type sums, category references, monthly/yearly totals and sampled goal progress. Test two distinct accounts for isolation and validate old bcrypt logins. Keep import logs free of password hashes and personal data.
8. Switch the client endpoint and monitor errors, latency and totals. If validation fails, pause writes and roll back the endpoint; reconcile any Go-only writes before restoring Java service.

An automatic import is intentionally deferred until a real schema/export is available, because the source contains ambiguous ownership and floating-point amounts. The application migration and tests do not require access to personal finance records.
