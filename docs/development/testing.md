---
title: Testing
parent: Development
nav_order: 4
---

# Testing

## Backend Tests

### Running Tests

```sh
cd backend
go test ./...
```

### Test Database

Tests use an in-memory SQLite database that is auto-migrated before each test. No external dependencies required.

### Writing Tests

Use the test helpers in the `_test` files alongside each package. Set up a test DB with `database.NewTestDB()` (or equivalent), create a Gin test context, and call controller functions directly. Assert on the `httptest.ResponseRecorder`.

## Frontend Tests

Frontend tests come in two kinds: Vitest unit/component tests for isolated components and hooks, and Playwright for integrated E2E tests.

### Unit Tests

```sh
cd frontend
yarn test         # run once
yarn test:watch   # watch mode
```

Test files sit next to the code they cover as `*.test.ts(x)` in `frontend/src/` (for example `EmploymentHistoryList.test.tsx`), using Testing Library with jsdom.

### E2E Tests

#### Running E2E Tests

```sh
cd frontend && yarn playwright install chromium   # first time only
make test-e2e                                     # build, start a fresh stack on free ports, test, clean up
make test-e2e ARGS="search.spec.ts"               # one file; ARGS go to Playwright
```

To keep a stack running while you write tests, see [README-developer.md](https://github.com/meerkatcrm/meerkat-crm/blob/main/README-developer.md). The suite creates and deletes data: never point it at a database you need.

#### Writing E2E Tests

Tests live in `frontend/e2e/`. Use the shared fixtures from `fixtures.ts` for login/logout helpers and the `TEST_USER` credentials from `global-setup.ts`. Group tests with `test.describe` and keep each test independent.
