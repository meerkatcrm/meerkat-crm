# Instructions for Claude running in GitHub Actions

The local `CLAUDE.md` at the repository root is gitignored, so it does **not** exist
in a CI checkout. Any rule Claude must follow when it runs from a GitHub workflow has
to live here, in a committed file. This file is the authority for CI; it is not a copy
of anyone's personal `CLAUDE.md` and does not depend on one existing.

Depth is in [README-developer.md](../README-developer.md) (architecture, per-file
detail, Docker, E2E) and [.env.example](../.env.example) (every environment
variable). Read those instead of guessing; do not copy them into this file.

## Stack

- **Backend:** Go 1.26 + Gin + GORM + SQLite (migrations embedded, auto-run on startup)
- **Frontend:** React 19 + TypeScript + MUI + i18next (Vite, dev server on 7300)

## Commands

```bash
# Backend (from backend/)
go vet ./...
go test ./...

# Frontend (from frontend/)
yarn tsc --noEmit
CI=true yarn test
```

The workflow has already run `yarn install --frozen-lockfile` and set up Go and
Node 26, so these run without further setup.

## Definition of done

A change is not finished until all of these hold. Do not report work as complete
with any of them outstanding — say explicitly which one is failing instead.

1. **Backend touched** → `go vet ./...` and `go test ./...` pass.
2. **Frontend touched** → `yarn tsc --noEmit` and `CI=true yarn test` pass.
3. **Any new user-facing string** → present in *all six* locales:
   `en.json`, `de.json`, `fr.json`, `es.json`, `it.json`, `zh.json`. English-only is incomplete.
4. **Any date shown to a user** → formatted through `DateFormatProvider`, which
   honors the user's date-format preference. Never `toLocaleDateString` or a
   hand-rolled format.
5. **New contact field** → every layer of the checklist below, or it silently
   loses data.
6. **Any user-facing change** → an entry in `CHANGELOG.md`, see [Changelog](#changelog).

The local `.claude/hooks/` verification hooks do not run in CI. In a workflow you
must run the suites yourself.

## Traps specific to this codebase

**Two independent column allowlists.** A new `contacts` column must be added to *both*:

- `contactSelectableFields` in `backend/controllers/contact_controller.go`
- `CONTACT_FIELDS` in `frontend/src/ContactDetailPage.tsx`

Miss the frontend one and the partial-column `GET` never reads the field, returns a
zero value, overwrites real data in local state, and the next save persists the wipe.
This is a silent data-loss bug with passing tests — it shipped once already (`348a46f`).

**Contact field checklist.** Adding one touches, in order:
migration → `models/contact.go` → `models/dtos.go` → `middleware/validation.go`
(if it needs a validator) → `contact_controller.go` (allowlist + create + update) →
`services/monica_import_service.go` (if Monica maps it) →
`frontend/src/contactFields.ts` → `ContactDetailPage.tsx` allowlist →
`components/ContactInformation.tsx` → six locale files → tests both sides.

Also check whether other services must respect the field (a deceased contact is
excluded from `services/birthday_service.go`). Where the app can be run, round-trip it:
save a value, reload, edit an unrelated field, save, and confirm the value survived.
Unit tests miss this.

**Migrations** are numbered sequentially (`000026_*.up.sql` / `.down.sql`) and
embedded in the binary. Always write the matching `.down.sql`.

## Conventions

### Backend
- Controllers get the DB from `c.Get("db")`, the validated payload from
  `c.Get("validated")`, the caller from `c.Get("userID")`, and the trace id from
  `c.Get("request_id")`.
- Never decode the request body again in a controller — the validation middleware
  already did.
- Return `*apperrors.AppError`; the error middleware maps it to the JSON envelope.
- Every user-scoped query filters by `UserID`. Multi-entity writes go in a transaction.

### Frontend
- All network calls go through `api/client.ts` (auth headers, timeouts, 401 auto-logout).
- Custom hooks return `{ data, loading, error, refetch }`.
- MUI for all UI; `useTranslation()` for all copy.
- Page components live at `src/*.tsx` — there is no `src/pages/` directory.

## Changelog

Update `CHANGELOG.md` under `[Unreleased]` for any user-facing change, in the same pull request. The
audience is people who use or self-host Meerkat, not developers, so keep it non-technical. Settings
that a self-hoster has to know, such as environment variables, are fine.

**Sections** (Keep a Changelog order; use only what applies):

- `Added`: new features
- `Changed`: changes to existing behavior
- `Deprecated`: features being phased out
- `Removed`: removed features
- `Fixed`: bug fixes
- `Security`: vulnerability fixes
- `Internal`: dev-only changes (tooling, tests, refactors, CI) with no visible effect on users

Order bullets within a section roughly by importance. Breaking changes, including steps needed before
an upgrade, go in a `> **Breaking change**: ...` blockquote at the top of the release.

**Format**:
`- **Bold lead phrase** ([#123](https://github.com/meerkatcrm/meerkat-crm/issues/123)): what changed, and — only where it isn't obvious — what was wrong before.`

**Hard limits** — limits, not targets:

- One bullet per change. **Two lines of prose, ~40 words, maximum.** No sub-bullets, no second
  paragraph. If it doesn't fit, you are explaining too much.
- Reference the GitHub issue where one exists, as a link straight after the lead phrase. Take the
  number from the commit's or pull request's `fixes #123` / `related: #123`, never the number of the
  pull request itself. No issue, no reference.
- Several commits that together deliver one feature get **one** bullet, not one each. A fix for
  something that is itself unreleased gets none.
- `Internal` is **not a second commit history**: git already has that, in more detail and better
  indexed. It lists only internal changes that are particularly valuable, disruptive, or otherwise a
  highlight of the release: roughly **3 entries per release, one line each (~25 words)**. Everything
  else — test and flake fixes, refactors, dependency bumps, perf tweaks, lint config, tidy-ups —
  gets **no entry at all**. If you are unsure whether it qualifies, it doesn't.

**Never in the changelog**: rationale and trade-offs; how it was implemented; file, function,
library or framework names (outside `Internal`); edge cases; the story of how a bug was found;
future plans; anything the lead phrase already said. Those belong in the commit message or the
developer docs.

```
Bad  - **Failed upgrades keep the copy you need**: pruning kept the three newest copies by age,
       so with `restart: unless-stopped` every restart of a half-applied upgrade made another
       copy, and the third one pushed out the copy from before the upgrade. One copy is now kept
       per schema version, for the three newest versions, and retries replace their own copy.
Good - **Failed upgrades keep the copy you need**: a container that restarted again and again
       during a failed upgrade deleted the copy from before the upgrade.
```

## Git boundaries in CI

These apply to Claude running inside a GitHub workflow. They are the defaults these
workflows are built around — a branch and a pull request for the maintainer to review,
and nothing that lands or rewrites work on its own:

- Commit and push **only** to the branch the action created for this run
  (`claude/**`). Open a pull request against `main`.
- Never commit or push to `main`, and never push to a branch you did not create.
- Never force-push.
- Never merge a pull request, and never enable auto-merge.
- Never rewrite history (`rebase`, `commit --amend`, `reset --hard` on a pushed branch).
- Never delete branches, tags or releases.
- Never change files under `.github/workflows/` unless the issue you are working on
  is explicitly about CI.

The maintainer reviews and merges every pull request by hand.
