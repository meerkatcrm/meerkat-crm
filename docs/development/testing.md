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

#### Setup

```sh
cd frontend
yarn playwright install  # install browsers (first time only)
```

The E2E tests expect the full application running on `http://localhost:7300`. `global-setup.ts` seeds a test user before the suite runs.

#### Running E2E Tests

```sh
yarn test:e2e           # headless
yarn test:e2e:headed    # with browser visible
yarn test:e2e:ui        # Playwright UI mode
yarn test:e2e:debug     # debug mode
```

#### Writing E2E Tests

- **Act like a person**: click what is visible, and find it with `getByRole`, `getByLabel` or `getByText`, not with CSS classes. You may use the API to prepare data, but not for the steps under test.
- **Bring your own data**: all tests share one server and run in parallel. Sign in as a new user (`signInAsNewUser(page, uniqueUser('e2e_x'))`), or use `createTestContact` and delete the contact afterwards. Never expect a total or "the first row" of the shared test user.
- **Wait for the result, not for time**: no `waitForTimeout`. An assertion that is already true before the action waits for nothing, so first wait for something that only the action can cause.
- **Check "not there" last**: `toBeHidden()` also passes while the page is still empty. First wait for something that is there.
- **Check that it lasts**: after a save, reload and look again.

`readMail` in `fixtures.ts` reads the mail that the app sent. `http://fixtures/` stands in for remote servers.

#### What belongs in an E2E test

Few tests that we can trust are better than many. An E2E test is for a goal that a person has ("restore a deleted contact"), taken once through the real app. Put these in Go or Vitest tests instead:

- variants, limits and error messages of a form or an endpoint
- rules that hold for every route, such as who may read what
- that a control is on the page: a test that uses the control shows that

#### Use cases

[`frontend/e2e/use-cases.ts`](https://github.com/meerkatcrm/meerkat-crm/blob/main/frontend/e2e/use-cases.ts) lists what people do with Meerkat, one line per goal. Every E2E test names the use cases it covers, at the end of its title:

```ts
test('a deleted contact can be restored with its notes @003-US5', async ({ page }) => {});
```

- A new feature gets a use case, with the next free number. IDs are permanent: set `status: 'deprecated'`, never renumber.
- A P1 use case needs an E2E test.
- Any other use case needs an E2E test, or a `noE2E` line that names the tests that cover it.

`make use-cases` prints which tests cover what, and fails when the list and the tests do not agree. It is part of `make lint` and of CI. Go and Vitest tests have no tags. `yarn test:e2e -g "@003-US1\b"` runs the tests of one use case (`\b` leaves out US10).

A tag says what a test is for, not how well it checks it.
