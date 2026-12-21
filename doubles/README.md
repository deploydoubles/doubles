# Doubles

Reference apps that implement the [deploy report](../spec/report.md). Each lives in `doubles/<id>/` with a `double.json` manifest, a `docker-compose.yml` and an `AGENTS.md`, or a `doubles.json` repository manifest with a complete app in each listed directory.

| Double | Stack |
|---|---|
| [`laravel-mysql-redis-worker`](laravel-mysql-redis-worker/) | Laravel, MySQL, Redis cache and queue, a queue worker and the scheduler |
| [`symfony-postgres-worker`](symfony-postgres-worker/) | Symfony, Postgres, a Messenger worker on the Doctrine transport, a cron job |
| [`php-mysql`](php-mysql/) | Plain PHP (no framework), MySQL, a cron job |
| [`nextjs-postgres`](nextjs-postgres/) | Next.js (App Router), Postgres, checks on an in-process timer |
| [`go-postgres`](go-postgres/) | Go (no framework), Postgres, embedded migrations and a separate scheduler program |
| [`go-mysql`](go-mysql/) | Go (no framework), MySQL, embedded migrations and a separate scheduler program |
| [`rust-postgres`](rust-postgres/) | Rust (Axum), Postgres, embedded migrations and a separate scheduler program |
| [`monorepo-php-node`](monorepo-php-node/) | Two independent apps: `api/` (plain PHP, MySQL, cron) and `web/` (Next.js, Postgres, in-process timer) |

After adding or changing a double, run `scripts/build-catalog` and commit `catalog.json`.
