# monorepo-php-node

A deploy double with two independently deployable apps in one repository:

| Directory | App |
|---|---|
| [`api/`](api/) | Plain PHP, MySQL and a cron job, copied from `php-mysql` |
| [`web/`](web/) | Next.js, Postgres and an in-process timer, copied from `nextjs-postgres` |

Deploy each directory as its own application, using that directory as the app root. Each has its own complete `double.json`, dependencies, lockfile, environment settings and deployment instructions. There are no shared packages or root build commands. Read [`doubles.json`](doubles.json) to see the test's apps; platforms must detect and configure each app themselves.

A push changing only `api/` should only need the API redeployed; a push changing only `web/` should only need the web app redeployed. Files at the repository root belong to both apps, so a change to a root file affects both.

From the development monorepo root, build the verifier, then check each app:

```sh
(cd verifier && npm ci && npm run build)
scripts/conformance.sh monorepo-php-node/api
scripts/conformance.sh monorepo-php-node/web
```

The read-only mirror is [`deploydoubles/monorepo-php-node`](https://github.com/deploydoubles/monorepo-php-node). Development, issues and pull requests belong in [`deploydoubles/doubles`](https://github.com/deploydoubles/doubles) under `doubles/monorepo-php-node/`.

## Maintainer

Jan Peter Wiersma.
