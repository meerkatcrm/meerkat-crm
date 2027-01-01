---
title: Principles
parent: Development
nav_order: 7
---

# Principles

Meerkat CRM is a personal CRM that one person can run at home and keep running for
years, maintained in spare time. Every feature is paid for twice: once when it is
written, and again on every upgrade, bug report and dependency update after that. These
principles say what the project optimizes for, so that a contributor can tell before
writing code whether a change fits.

They are not absolute. A change may break one when the pull request says which, and why
the benefit is worth it. The [architecture review](#how-these-are-used) reads this page.

## What must stay true

1. **One container, one port, one process.** The Go binary serves the web app, the API
   and CardDAV. No second service is needed to run Meerkat: no separate database
   server, cache, queue, search engine, worker or reverse proxy.
2. **SQLite is the only database.** Data lives in one file under `/app/data`, and photos
   under `/app/static/photos`. A backup is a copy of those two folders. Support for
   another database engine is out of scope.
3. **Pure Go, no CGO.** The image is cross-compiled for amd64 and arm64 as a static
   binary. A dependency that needs CGO or a system library breaks that.
4. **Everything beyond the core is optional.** OIDC, email, CardDAV, calendar sync and
   every other integration is off until configured, and the app works without it and
   without internet access. No feature may send data to a third party unless the user
   set it up.
5. **Upgrades are safe and automatic.** Migrations run on startup and ship a `.down.sql`.
   An upgrade must not rewrite user data in bulk, lose what the user typed, or need
   manual steps. Prefer a value computed next to the original over a conversion of it.
6. **Few dependencies, each one justified.** A new Go module or npm package has to do
   something that would be clearly worse to write here, and be maintained. A new
   language, framework, build tool or UI library is a design decision, not a detail of
   a feature.
7. **Configuration stays small.** Each environment variable is documented in
   `.env.example` and mirrored in the Unraid template, so a new one needs a default
   that works for most people. Prefer a setting in the app to an environment variable,
   and a good default to a setting.

## Proportion

The size of a change should match what users get from it.

- **Build the small version first.** A feature that needs a new page, several endpoints,
  background reconciliation and a migration is usually a smaller feature with extras.
  Ship the core and see whether the extras are missed.
- **Reuse what exists.** Follow the existing controller, service, hook and component
  patterns before adding a new abstraction, and extend an existing screen before adding
  one.
- **Do not add friction to common tasks.** Adding and editing a contact must not gain a
  mandatory step, prompt or dialog for the sake of a less common feature.
- **Count the permanent cost.** New endpoints are public API and have to stay
  compatible. New tables and columns need migrations forever. Every user-facing string
  exists in six languages. Work done on every save or every request is paid for by
  everyone, including those who never use the feature.
- **No speculative generality.** No plugin systems, configuration layers or
  abstractions for a second use case that does not exist yet.

As a rough guide, a change that adds more than about 500 lines of application code,
not counting tests and translations, or that adds a dependency, a migration or a
configuration option, should start as an issue that describes the approach. Agreeing on
the design first is cheaper for everyone than reworking a finished pull request.

## How these are used

Pull requests above that size, or that touch dependencies, migrations, the Docker setup
or `.env.example`, get an architecture section in the AI review comment. It weighs the
change against this page and says whether it looks proportionate. It is advisory: it
never blocks a merge by itself, and a maintainer makes the call.
