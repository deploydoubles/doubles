# rust-postgres

A **deploy double**: a small Rust app using Axum, Postgres, embedded migrations and a separate scheduler. It serves a [deploy report](https://github.com/deploydoubles/doubles/blob/main/spec/report.md) at `/.well-known/deploy-report`.

> **Read-only mirror.** Developed in the [`deploydoubles/doubles`](https://github.com/deploydoubles/doubles) monorepo under `doubles/rust-postgres/`. Open issues and pull requests there.

## Deploy

Everything is declared in [`double.json`](double.json). Run commands from the app root:

| Setting | Value |
|---|---|
| Runtime | Rust 1.94+; system OpenSSL and CA certificates at runtime |
| Service | Postgres |
| Build | `cargo build --release --locked` |
| Release | `target/release/migrate` |
| Web | `target/release/rust-postgres`, listening on `0.0.0.0:$PORT` (default 8080) |
| Scheduler | `target/release/worker` |
| Environment | No required variables; configure the database as below |
| Persistent directory | `storage/`, writable and shared by every process and every release |

Set `DATABASE_URL` to a Postgres URL (`postgres://` or `postgresql://`), or use `PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`. The corresponding `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD` take precedence when no URL is set. SQLx also honours its standard Postgres TLS settings. No database is needed to compile; queries are checked at runtime. Migrations are embedded in the binary, transactional, serialized and idempotent. Only the release command applies them; the database check reports `database_migrations_pending` until then.

The scheduler runs checks immediately and at minute boundaries. A platform cron job can instead run `target/release/worker once` each minute with the same environment. Choose one arrangement. Shared OS file locking deduplicates runs of the same commit in a minute. Distinct commits keep their heartbeats so overlapping schedulers are detected; legitimate takeover minutes are exempt. Cron invocations do not count as process takeovers. Stop the previous scheduler when deploying.

Results live in `storage/deploy-report/` and persistence history in `storage/app/deploy-report/`. Both must survive deployments and be shared across releases. A returning release resets its earlier boot and heartbeat evidence. The report only reads stored results, apart from creating its first boot marker. `/up` is liveness; route `/.well-known/` through the app and do not use the report as a readiness or liveness probe. A missing scheduler fails after about two minutes.

## Verify

```sh
npx deploydoubles verify https://your-deploy.example --commit <deployed sha> --json
```

The committed report configuration deliberately opts into `tier: full`. Change it to `public` to require `Authorization: Bearer <token>` with `DEPLOY_REPORT_TOKEN` of at least 32 characters. Short tokens are ignored with a startup warning. Query tokens are ignored; an environment variable cannot enable the full tier. Optional `DEPLOY_RUN_ID` is compared in constant time with `Deploy-Run-Id`, and never returned. Errors use fixed codes and hints without service details.

The commit resolves from `RAILWAY_GIT_COMMIT_SHA`, `RENDER_GIT_COMMIT`, `VERCEL_GIT_COMMIT_SHA`, `SOURCE_VERSION`, `DEPLOY_COMMIT`, then app-root `REVISION`, then `.git` files (including packed refs and linked worktrees). Values must be 40 or 64 hexadecimal digits and are normalized to lowercase. No git executable is used. Docker writes the `REVISION` build argument. The report uses runtime `rust`: Rust does not expose its compiler version at runtime without extra build machinery, and the report schema permits an engine without a version. The framework is `axum 0.8`.

## Failure modes

Set `DOUBLE_FAIL=<mode>@<full commit>` at runtime. Only an exact match to the resolved commit fires. `boot` returns 503 for every request; `500` returns 500 only at `/`; `slow-boot` holds requests until about 20 seconds after web process start, then serves normally. Build, migration and scheduler commands are unaffected. Missing, malformed, unknown and other-commit values leave the app healthy.

## Local checks

```sh
cargo fmt --check
cargo clippy --locked --all-targets -- -D warnings
cargo test --locked
cargo build --release --locked --bins
```

The optional migration integration test requires `DEPLOY_DOUBLE_DATABASE_TEST=1` and a disposable, empty database named `double_test`. It refuses other database names.

From the monorepo root, build the verifier (`cd verifier && npm ci && npm run build`), then run `scripts/conformance.sh rust-postgres`. The Compose file builds from the monorepo root. The Dockerfile also supports the split app directory: `docker build -f docker/Dockerfile .`. Its default toolchain is Rust 1.94; select another using `--build-arg RUST_VERSION=stable`. OpenSSL is linked dynamically on Linux; the runtime image installs `libssl3` and CA certificates.

## Maintainer

Jan Peter Wiersma.
