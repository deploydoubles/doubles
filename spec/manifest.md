# The manifest (`double.json`) — v0.1 (draft)

**Status**: draft, v0.x. **Schema**: [`schema/manifest-v0.1.json`](schema/manifest-v0.1.json) (JSON Schema 2020-12).

The key words MUST, MUST NOT, SHOULD and MAY are to be interpreted as described in RFC 2119 and RFC 8174 when, and only when, they appear in all capitals.

A manifest says what an application needs and which checks must pass once it is deployed. Every reference app ("double") ships one at its root as `double.json`. It is modelled on Heroku's `app.json` (add-ons, formation, env, post-deploy scripts) and Score (typed, platform-neutral resources), but it is its own small schema, because neither can say which checks must pass.

**A platform MUST NOT read the manifest to configure an application.** The manifest is what the platform is tested against: a platform that reads it can no longer be tested on what it detects. See [outside checks → detection](outside-checks.md#detection).

## Fields

| Field | Required | Meaning |
|---|---|---|
| `spec_version` | yes | `"0.1"` |
| `id` | yes | The double's id: `<framework>[-<database>][-<cache>][-worker]`, lowercase, hyphenated |
| `description` | yes | One sentence |
| `framework` | yes | `{ "name": "laravel", "version": "^12.0" }` — name and a version constraint |
| `runtime` | yes | `{ "name": "php", "version": ">=8.3" }` — name and a version constraint |
| `services` | yes | Backing services, by kind — see below. `{}` when none |
| `processes` | yes | `web` (required), `worker`, `scheduler` — each `{ "command": "<exact command>" }` |
| `env` | yes | `required`: variable names that must be present; `generated`: those a platform must generate (e.g. `APP_KEY`) |
| `build` | no | Commands that build the app, in order |
| `release` | no | Commands that run once per release before it serves (e.g. migrations) |
| `persistent_paths` | no | Directories, relative to the app root, that must survive every deploy and be shared by all processes and releases — see below |
| `expects` | yes | `inside`: inside check names that must pass; `outside`: outside check names that must pass |
| `failure_modes` | no | Deliberate failures the double can produce: `{ "id", "stage", "expect" }` per mode — see [failure modes](failure-modes.md). `[]` or absent when none |

### `services`

| Key | Values |
|---|---|
| `database` | `mysql`, `mariadb`, `postgres`, `sqlite` |
| `cache` | `redis`, `valkey` |
| `queue` | `redis`, `valkey`, `database` |

A key that is absent means the app does not use that kind of service.

### Connection settings

A double MUST accept both connection styles for every service it uses: a URL (`DATABASE_URL`, `REDIS_URL`) and the framework's discrete variables (`DB_HOST`, `DB_PORT`, …). This keeps doubles deployable on any platform. Variables a platform provides for connections SHOULD NOT be listed in `env.required`, because which of the two styles a platform uses is its own choice.

### `persistent_paths`

Directories, relative to the app root, that must outlive a deploy: the same directory, with the same contents, for every process of a release and for the releases that follow it. A double MUST list the directory that holds its deploy report's result store (see [report → scheduled checks](report.md#scheduled-checks-stored-results)) and the one its `storage` check writes to; a platform that replaces them on each deploy loses the storage marker's record of earlier releases (the `persistence` outside check) and cannot recognise a returning release. Paths use `/`, have no leading `/` and no `.` or `..` segments.

The field describes what the app needs, like `services`: whoever provisions the double for a test sets these paths up as the platform's persistent or shared storage. Platforms still MUST NOT read the manifest to configure an application.

### Process commands

`processes.<name>.command` is the exact command a platform should run, with no shell wrapper — for example `php artisan queue:work` or `php bin/console messenger:consume async`. `web` describes how the app serves HTTP when no platform web server is used.

## Example

[`examples/double-laravel-mysql-redis-worker.json`](examples/double-laravel-mysql-redis-worker.json).

## Repositories with more than one app

A double MAY be a repository holding several apps, each in its own top-level directory with its own complete `double.json`. The repository root then carries a repository manifest, `doubles.json`, instead of `double.json` ([schema](schema/repository-v0.1.json)).

| Field | Required | Meaning |
|---|---|---|
| `$schema` | no | The repository schema URL, as for `double.json` |
| `spec_version` | yes | `"0.1"` |
| `id` | yes | The repository's id, with the same pattern and length limit as a double id |
| `description` | yes | One sentence |
| `apps` | yes | An ordered list of at least two unique directory names, each containing a `double.json`; the same path rules and length limit as `persistent_paths`, but a single segment |

Each app is deployed as its own application with its directory as the app root. Paths and commands inside its manifest, including `persistent_paths`, are relative to that directory. Files at the repository root belong to every app: a change to one affects every app; a change confined to one app directory should only need that app redeployed.

**Platforms MUST NOT read `doubles.json` to configure an application.** Like `double.json`, it describes the test; it does not configure the deploy.

Example: [`examples/repository-monorepo-php-node.json`](examples/repository-monorepo-php-node.json).
