# go-mysql

A **deploy double**: a reference app in Go, without a framework, that exists to be deployed and checked. It uses MySQL, embedded migrations and a separate scheduler, and serves a [deploy report](https://github.com/deploydoubles/doubles/blob/main/spec/report.md) at `/.well-known/deploy-report`.

> **Read-only mirror.** This app is developed in the [`deploydoubles/doubles`](https://github.com/deploydoubles/doubles) monorepo under `doubles/go-mysql/`. Open issues and pull requests there.

## What it needs

Everything is declared in [`double.json`](double.json):

| | |
|---|---|
| Runtime | Go 1.26+; standard library and go-sql-driver/mysql, no cgo |
| Services | MySQL 8 or MariaDB 10.11+/11 |
| Processes | web: `bin/api` (listens on `$PORT`, default 8080); scheduler: `bin/worker` |
| Environment | Driver DSN (`DATABASE_URL`) or discrete variables (`DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`; also `MYSQL_HOST`, `MYSQL_PORT`, `MYSQL_DATABASE`, `MYSQL_USER`, `MYSQL_PASSWORD`) |
| Build | `go build -o bin/api ./cmd/api`, `go build -o bin/worker ./cmd/worker`, `go build -o bin/migrate ./cmd/migrate` |
| Release | `bin/migrate` (idempotent, versioned migrations embedded in the binary) |

Run all commands from the app root. `storage/` must be writable, persistent, shared between all processes and kept across releases. It holds the report results and the storage marker's release history. Configure it using the platform's persistent storage settings.

`DATABASE_URL` must be a [go-sql-driver/mysql DSN](https://github.com/go-sql-driver/mysql#dsn-data-source-name), such as `double:double@tcp(mysql:3306)/double?parseTime=true`. It is passed to the driver unchanged, and must include `parseTime=true`. A `mysql://` URL is not supported; the platform must supply the driver's DSN. With no DSN, `DB_*` settings override the corresponding `MYSQL_*` settings, and the app builds a DSN with time parsing enabled. Defaults are `localhost:3306`, user `root`, an empty password and no database name; provision a database and provide its name and credentials.

`bin/worker` runs checks immediately and every minute. A platform cron entry can instead invoke `bin/worker once` each minute with the same environment. Choose one scheduler arrangement and stop the previous release's scheduler when deploying. The API and migrate programs never run checks or write heartbeats. A shared file lock serializes scheduled runs, and invocations of the same commit in one minute reuse that minute's result. Different commits keep their heartbeats so the report detects overlapping schedulers; it exempts legitimate takeover minutes as the specification requires. A cron invocation does not mark every minute as a new takeover.

The database check connects, checks all embedded migration versions, then writes and reads a temporary table, including a `DATETIME` value into Go's `time.Time`. It reports `database_migrations_pending` until the release command has run, and fails the write check when DSN time parsing is missing. MySQL and MariaDB both satisfy its `mysql` expectation; the observed engine identifies the actual server. Migrations use InnoDB and utf8mb4, serialize concurrent release commands with a session lock, and can be retried after interrupted DDL. The report endpoint only reads stored results, apart from creating the first boot marker. `/up` is the liveness endpoint.

## Verify a deploy

```sh
npx deploydoubles verify https://your-deploy.example --commit <deployed sha> --json
```

Like the other reference doubles, this throwaway app commits `tier: full` in `deploy-report.config.json`, using the specification's explicit opt-in exception. No token is needed in this configuration. Change that committed setting to `public` to require `Authorization: Bearer <token>` with `DEPLOY_REPORT_TOKEN` of at least 32 characters. Missing, invalid and short tokens receive the public tier; query-string tokens are ignored. No environment variable can change the tier. Optional `DEPLOY_RUN_ID` is compared with the `Deploy-Run-Id` header and never returned.

The release commit is resolved in order from `RAILWAY_GIT_COMMIT_SHA`, `RENDER_GIT_COMMIT`, `VERCEL_GIT_COMMIT_SHA`, `SOURCE_VERSION`, `DEPLOY_COMMIT`, the app-root `REVISION` file, then `.git` files (including linked worktrees and packed refs). Only 40- or 64-digit hexadecimal values are accepted, normalized to lowercase. No git executable is needed at run time. The reference Docker build writes its `REVISION` build argument into the file.

## Failure modes

Set `DOUBLE_FAIL=<mode>@<full commit>` at run time. It fires only for this exact resolved release. `boot` makes every request return 503; `500` makes only `/` return 500; `slow-boot` holds requests for about 20 seconds after web process start, then serves normally. Migrations and scheduler runs are unaffected. Missing, malformed, unknown or other-commit values leave the app healthy.

## Run it locally

From the monorepo root:

```sh
(cd verifier && npm ci && npm run build)
scripts/conformance.sh go-mysql
```

For local Go checks, run `go vet ./...`, `go test ./...` and `CGO_ENABLED=0 go build ./cmd/...` from this directory. `docker-compose.yml` builds from the monorepo root. The multi-stage Dockerfile also builds from the split app directory: `docker build -f docker/Dockerfile .`. Its default build toolchain is Go 1.26; `--build-arg GO_VERSION=1.27` selects Go 1.27.

## Maintainer

Jan Peter Wiersma.
