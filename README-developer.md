**Project Overview**
- Meerkat CRM is a split Go backend and React frontend; the API sits under /api/v1 and serves a single-page app that manages contacts, activities, notes, reminders, and photos.
- The backend boots in [backend/main.go](backend/main.go) where config, database migrations, cron-style reminders, and the Gin router are wired together.
- The frontend lives in [frontend/src](frontend/src) with React 19, TypeScript, and MUI components backed by a typed API layer and custom hooks.

**Backend**
- Route definitions in [backend/routes/routes.go](backend/routes/routes.go) apply layered middleware: request IDs, structured logging, rate limiting, JWT auth, and JSON validation.
- Controllers (see [backend/controllers/contact_controller.go](backend/controllers/contact_controller.go)) expect `validated` payloads injected by [backend/middleware/validation.go](backend/middleware/validation.go); pull inputs from the context instead of decoding again.
- Custom errors from [backend/errors/errors.go](backend/errors/errors.go) plus [backend/errors/middleware.go](backend/errors/middleware.go) map failures to consistent JSON envelopes; prefer returning `*apperrors.AppError`.
- Database access is via GORM models in [backend/models](backend/models) with JSON arrays (contacts.circles) and manual cascade cleanup in delete flows; wrap multi-entity writes in transactions.
- Scheduled reminders run from [backend/services/reminder_service.go](backend/services/reminder_service.go) using gocron; honor `REMINDER_TIME` and Resend email toggles from [backend/config/config.go](backend/config/config.go).

**Frontend**
- All network calls go through [frontend/src/api/client.ts](frontend/src/api/client.ts) which enforces auth headers, request timeouts, and auto-logout on 401; reuse it for new endpoints.
- Resource-specific modules in [frontend/src/api](frontend/src/api) pair with hooks in [frontend/src/hooks](frontend/src/hooks); pages like [frontend/src/ContactsPage.tsx](frontend/src/ContactsPage.tsx) consume `{ data, loading, error, refetch }` contracts.
- Auth helpers in [frontend/src/auth.ts](frontend/src/auth.ts) persist JWTs in localStorage; frontend assumes `REACT_APP_API_URL` when constructing base URLs.
- Styling blends global CSS (App.css/index.css) with MUI theming; photo uploads land in backend static storage under `static/photos`.
- All user-facing copy goes through `useTranslation()` and must be added to **every** locale in [frontend/src/i18n/locales](frontend/src/i18n/locales) — `en.json`, `de.json`, `fr.json`, `es.json`, `it.json`, `zh.json`. An English-only string is an incomplete change; CI-adjacent tooling flags locales whose keys drift from `en.json`.
- Any date shown to a user is formatted through [frontend/src/DateFormatProvider.tsx](frontend/src/DateFormatProvider.tsx), which honors the user's date-format preference. Never call `toLocaleDateString` or hand-roll a format — a date rendered directly ignores that preference.

**Workflows**
- Root `Makefile` runs both apps: `make install`, `make precommit` (gofmt on changed Go files, go vet, ESLint, tsc, unit tests). `make help` lists all targets.
- CI works in a fork without any setup: lint, unit and E2E tests run on pushes to `main` and on pull requests. The docs site, releases and Docker images, CodeQL, AI review and `@claude` jobs run only in `meerkatcrm/meerkat-crm`. To use one of them in a fork, change the repository name in the job's `if`; give a new job that needs upstream's secrets or settings the same `if`.
- Source backend/my_environment.env to `.env` before running the server
- Start the backend with `go run main.go` (or `make dev`) from backend/ after `go mod tidy`; migrations are embedded in the binary and auto-run on boot. Use `make migrate-up` or cmd/migrate for manual control during development.
- Frontend uses Yarn: `yarn install` then `yarn start` from frontend/; the dev server does not proxy, so `.env` must set `REACT_APP_API_URL` to the backend URL.
- Logs use zerolog via [backend/logger/logger.go](backend/logger/logger.go); set LOG_LEVEL and LOG_PRETTY for debugging, and rely on request IDs threaded through middleware.
- Rate limiting is IP-based via [backend/middleware/rate_limiter.go](backend/middleware/rate_limiter.go); respect separate auth/general buckets when adding endpoints.

**Changelog**
- User-facing changes need a bullet under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md), written for users and self-hosters rather than developers. The rules are in [.github/CLAUDE_INSTRUCTIONS.md](.github/CLAUDE_INSTRUCTIONS.md#changelog).

**Docker (All-in-one Image)**
- The whole app ships as a single container built from the root [Dockerfile](Dockerfile): one Go binary serves the React bundle, `/api`, `/carddav` and `/health`.
- Copy `.env.example` to `.env` and configure `JWT_SECRET_KEY`, `FRONTEND_URL`, and optionally `DATA_PATH`/`PHOTOS_PATH` for volume locations.
- Deploy using the pre-built image from GHCR: `docker compose up -d`. Set `IMAGE_TAG` in `.env` to pin a specific version (default: `latest`).
- Build and run locally instead: uncomment the `build: .` line in [docker-compose.yml](docker-compose.yml), then `docker compose up -d --build` (or plain `docker build -t meerkat-crm .`).
- Container defaults (`PORT`, `SQLITE_DB_PATH`, `PROFILE_PHOTO_DIR`, `FRONTEND_DIR`) are set in the root [Dockerfile](Dockerfile); override via `.env` if needed. `PORT` is where the one process listens (8080) and the only port the container publishes.
- The bundle lives at `FRONTEND_DIR` (`/app/frontend`) and is served by `routes.RegisterStaticRoutes`, which falls back to `index.html` for the SPA's own routes. Leave `FRONTEND_DIR` empty to run the API alone, as in local development.
- The frontend bundle is built with an empty `REACT_APP_API_URL` so it calls the API on relative paths, same-origin.
- The container starts as root, [docker/entrypoint.sh](docker/entrypoint.sh) chowns the mounted `data` and `photos` directories to `PUID:PGID` and then runs Meerkat as that user. Started as another user, it skips that step.

**Dev stage**
- `make stage-up && make stage-seed` runs this checkout's image next to Baikal and Mailpit with test data. See [docs/development/dev-stage.md](docs/development/dev-stage.md).

**Testing**
- Backend Go tests (`go test ./...` or `make test`) spin up in-memory SQLite in helpers like [backend/controllers/activity_controller_test.go](backend/controllers/activity_controller_test.go); mirror that pattern for new suites.
- Validation and middleware behavior has dedicated coverage in [backend/middleware/validation_test.go](backend/middleware/validation_test.go) and related files—extend these before touching shared validators.
- Reminder scheduling is covered in [backend/services/reminder_service_test.go](backend/services/reminder_service_test.go) with clock control helpers; keep cron changes tested there.
- Route security invariants, enforced from the live route table: [backend/routes/routes_test.go](backend/routes/routes_test.go) makes every route outside `publicRoutes` answer `401` to an anonymous request, and [backend/routes/invariants_test.go](backend/routes/invariants_test.go) sends every mutating route as user A, aimed at user B's rows, and fails if B's data changes. A new route needs nothing unless it takes an id the walk doesn't know (then seed B a row and add it to `isolationEnv.ids`). A route with an id in its path that also takes another row's id in the body or query needs a probe in `TestInvariants_OwnPathWithAnotherUsersIDIsRefused`: the walk stops at the path. A new table with a `user_id` needs a row for B in `isolationEnv.seed`. A new route keyed by an in-memory session id instead of a row needs an entry in `sessionKeyed` naming the controller test that proves its isolation.
- Frontend unit tests run with `yarn test` and rely on React Testing Library setup in [frontend/src/setupTests.ts](frontend/src/setupTests.ts), which already registers jest-dom.

**E2E Testing (Playwright)**
- End-to-end tests use Playwright against a real backend running in Docker; test files live in [frontend/e2e](frontend/e2e).
- `make test-e2e` builds this checkout's image, starts a fresh stack on free ports, runs the suite and removes the stack. `ARGS` go to Playwright: `make test-e2e ARGS="search.spec.ts --repeat-each=20"`.
- To keep a stack while you write tests: `docker compose -f docker-compose.test.yml up -d --build --wait`, then `cd frontend && yarn test:e2e` (or `test:e2e:ui` for interactive mode), then `docker compose -f docker-compose.test.yml down -v`. `E2E_PORT` and `E2E_MAILPIT_PORT` change its ports; give Playwright the same ones in `PLAYWRIGHT_BASE_URL` and `MAILPIT_URL`.
- The suite seeds and deletes data on whatever it points at, so never run it against a dev database. It targets `http://localhost:7300` unless `PLAYWRIGHT_BASE_URL` says otherwise, and the dev server uses that port too: check that the test stack is what's listening there.
- The suite expects a fresh stack. Users created by the registration and isolation specs are not removed, and the first account registered on a stack becomes its admin, so run `down -v` before a new run.
- The stack also runs Mailpit, which captures outgoing mail, and a static `fixtures` server standing in for a remote calendar feed, a Monica API and an Immich server. Its files are in [frontend/e2e/fixture-server](frontend/e2e/fixture-server).
- Tests run automatically in CI on push/PR to main via [.github/workflows/e2e-tests.yml](.github/workflows/e2e-tests.yml).

**Vulnerability checks**
- [govulncheck.yml](.github/workflows/govulncheck.yml) checks the Go code (`make vulncheck` locally) on pull requests and every day. [image-scan.yml](.github/workflows/image-scan.yml) scans the Docker image with Trivy: a fresh build on pull requests that change it, the published `latest` every week.
- A scheduled run can fail without any change here, because a new vulnerability became known. If the fix is a newer Go patch release or Alpine package, a new release is enough: its build picks them up.

**CardDAV client sync tests**
- The contact sync scenarios in [backend/services/contact_sync_service_test.go](backend/services/contact_sync_service_test.go) run against every backend listed in `contactSyncBackends()`; the harness lives in [backend/services/contact_sync_remote_test.go](backend/services/contact_sync_remote_test.go).
- By default they run against Meerkat's own CardDAV server in-process. It has no sync-collection REPORT, so that pass only covers the full-listing fallback.
- Add a real Radicale server to also cover token-based incremental sync, deletion tombstones and the address-data multi-get path:
	1. `docker compose -f docker-compose.carddav-test.yml up -d --wait`
	2. `cd backend && MEERKAT_CARDDAV_IT=1 go test ./services/ -run TestContactSync -v`
	3. `docker compose -f docker-compose.carddav-test.yml down -v`
- `TestContactSyncTokenModeIsUsed` asserts which strategy each server gets, so a regression that silently drops every server onto the fallback fails loudly instead of passing.
- Fixtures and assertions speak CardDAV over HTTP rather than touching a backing store, so covering another server means adding a `davRemote` constructor, not new scenarios.

**API contract (OpenAPI)**
- Converted endpoints (notes so far) are [huma](https://huma.rocks) operations mounted on the existing Gin groups, so auth, rate limits and the AppError format stay. Their Go input and output types are the contract.
- `make openapi` writes [docs/openapi.json](docs/openapi.json) (via `backend/cmd/openapi`, no database needed) and generates `frontend/src/types/generated/api.ts` from it with openapi-typescript. Both files are committed; `routes.TestOpenAPISpecIsCurrent` and `src/types/generated/api.test.ts` fail when either is stale.
- The spec is published as a browsable reference by [docs/api-explorer.html](docs/api-explorer.html) (Redoc, loaded from a CDN at a pinned version). It declares the two ways to authenticate in `api.NewSpec`; they apply to every operation except those of a group mounted with `api.MountPublic` (none) or `api.MountAdmin` (session only, as API tokens are refused there).
- Conventions for writing an operation are in the package comment of [backend/api/api.go](backend/api/api.go).

**Data & Integrations**
- SQLite lives at `SQLITE_DB_PATH` (default meerkat.db); migrations in [backend/database/migrations](backend/database/migrations) are embedded into the binary and auto-run on startup. The database runs in WAL mode with foreign keys enforced ([backend/database/migrate.go](backend/database/migrate.go)): the `-wal` and `-shm` files next to it are part of the database, so mount and back up the whole directory, or copy a running database with `sqlite3 meerkat.db ".backup copy.db"`. WAL needs shared memory between processes on one host, so keep `SQLITE_DB_PATH` on a local disk or Docker volume, not on an NFS or SMB mount. Before pending migrations run, `InitDB` saves the database as one file in `pre-upgrade/` next to it ([backend/database/pre_migration_copy.go](backend/database/pre_migration_copy.go)), since a migrated database cannot be opened by the release before; it keeps one copy per schema version for the three newest, and deletes copies older than 30 days once the migrations have run. `meerkat reset-password <user>` ([backend/commands.go](backend/commands.go)) runs instead of the server and gives an account a new random password.
- JWT expiry, HTTP timeouts, trusted proxies, and Resend email settings are declared in [backend/config/config.go](backend/config/config.go) and loaded based on environment variables; use Config.Validate to catch misconfigurations.
- File uploads stream through [backend/controllers/photo_controller.go](backend/controllers/photo_controller.go) and land in `static/photos`; served through protected routes to enforce auth.
- API consumers expect consistent field casing (e.g., `Firstname` in responses vs. lower-case in queries); follow existing JSON tags in [backend/models/contact.go](backend/models/contact.go).
- Deletions often clean up dependent entities manually (contacts remove reminders, notes, relationships, and activity links); mirror transaction patterns from [backend/controllers/contact_controller.go](backend/controllers/contact_controller.go).

**Dependencies & Updates**

- **Backend (Go modules)**
	1. `cd backend && go mod tidy && go mod verify` to pull new indirect deps, drop unused modules, and confirm checksums.
	2. Use `go get -u ./...` (or target a module) when you intentionally bump versions; commit both go.mod and go.sum together.
	3. Re-run `go test ./...` (or `make test`) plus `make migrate-status` if schema changes shipped with the upgrade.

- **Frontend (Yarn)**
	1. `cd frontend && yarn install --check-files` to sync lockfiles and ensure native binaries rebuild.
	2. For minor bumps run `yarn upgrade` (or `yarn up <pkg>@latest` for a specific lib); keep `yarn.lock` in the PR.
	3. After upgrades, run `yarn build` for production bundles

**Releases (only relevant for maintainers)**
- In a pull request, rename `## [Unreleased]` in [CHANGELOG.md](CHANGELOG.md) to `## [1.5.3] - YYYY-MM-DD`, add an empty `## [Unreleased]` above it and update the compare links at the end of the file. `python3 .github/release-notes/release_notes.py 1.5.3` shows the notes the release will start with
- After the merge, tag that commit on `main` using semantic versioning and push the tag: `git tag v1.5.3`, then `git push origin v1.5.3`
- The tag triggers [docker-publish.yml](.github/workflows/docker-publish.yml), which publishes the Docker image to GHCR and then creates a draft GitHub release, with the changelog section as its notes
- Review the draft on the [releases page](https://github.com/meerkatcrm/meerkat-crm/releases), edit the notes if needed, and publish it
- If the changelog has no entries for the version, the workflow fails before it publishes anything. Add them in a new commit on `main`, then move the tag: `git tag -f v1.5.3` and `git push -f origin v1.5.3`
- A pre-release is a tag with a suffix, such as `v1.6.0-rc.1`. It needs no changelog change: its notes are the entries below `## [Unreleased]`, unless the changelog has a section for it. Its draft is marked as a pre-release, and its image is not tagged `latest`
- Users can then deploy the new version by setting `IMAGE_TAG=1.5.3`, without the leading `v` (or by just using `:latest`) in their `.env` and running `docker compose up -d`