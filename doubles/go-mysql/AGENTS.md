# AGENTS.md — go-mysql

This repository is a deploy double: a test app whose only job is to be deployed and to report whether the deploy works. Do not add features to it. Use conventional commits.

## The loop

1. **Read `double.json`.** Provision MySQL and persistent `storage/`. Build the three programs, run `bin/migrate` once per release, then start `bin/api` and `bin/worker`, all from the app root. The API listens on `$PORT` (default 8080). Alternatively, run `bin/worker once` each minute through platform cron; do not also configure the daemon.
2. **Provision and deploy** from this repository's URL. Do not hand the platform the manifest: it must detect what the app needs on its own.
3. **Optionally set `DEPLOY_RUN_ID`** to a fresh value for this deploy.
4. **Verify** after the deploy succeeds:

   ```sh
   npx deploydoubles verify <public url> --commit <deployed commit sha> [--run-id <the same value>] --timeout 300 --json
   ```

5. **Act on the exit code.** `0` passes; `1` means a check failed; `2` means pending at timeout; `3` means unreachable, wrong release or run ID mismatch.
6. **Tear down** what you provisioned.

## Facts an agent needs

- `storage/` must be writable, survive deploys and be shared by the API, scheduler and every release. Results live in `storage/deploy-report/`; the persistence marker lives in `storage/app/deploy-report/`.
- Serve `/.well-known/deploy-report` through the API. `/up` is liveness; the report must not be used as a readiness or liveness probe.
- Only the worker runs checks. Without it, the report fails `scheduler` after about two minutes. Stop old release schedulers when switching releases; `scheduler.release` detects overlaps.
- Both scheduler arrangements resolve the commit the same way as the API. Keep the environment and app-root `REVISION` consistent. `worker once` is not treated as a fresh process takeover each minute.
- The database accepts `DATABASE_URL` as a go-sql-driver/mysql DSN with `parseTime=true`, or the `DB_*` / `MYSQL_*` variables listed in the README. `mysql://` URLs are not supported. MySQL 8 and MariaDB 10.11+/11 satisfy the `mysql` expectation. A missing migration fails the database check; the worker does not apply migrations.
- The committed report config deliberately enables the full tier for this reference app. A committed `public` setting requires a valid bearer token for full details.
- `DOUBLE_FAIL` supports `boot`, `500` and `slow-boot`, scoped to the exact resolved commit. Build, migration and scheduler commands are unaffected.
