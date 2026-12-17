# AGENTS.md — monorepo-php-node

This repository is a deploy double containing two independent apps. Do not add product features or shared packages.

1. Read `doubles.json` for the app directories, then each app's `AGENTS.md`, `README.md` and `double.json`.
2. Deploy `api/` and `web/` as separate applications, with the selected directory as the app root. Paths and commands in each app's manifest are relative to that directory.
3. Configure each application from its code and framework conventions. Platforms MUST NOT read `double.json` or `doubles.json` to configure a deploy: those files describe the test.
4. Verify each deployed URL using the instructions in that app's `AGENTS.md`.
5. Test a push changing one app directory: only that app should need redeployment. A repository-root file change affects both apps.

Keep dependencies, lockfiles, environment settings and persistent storage independent for each app. Use conventional commit subjects and disclose agent assistance as required by the development monorepo's `CONTRIBUTING.md`.
