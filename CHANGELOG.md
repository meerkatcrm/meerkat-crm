# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

> **Developers**: keep entries short, see
> [CLAUDE_INSTRUCTIONS.md § Changelog](.github/CLAUDE_INSTRUCTIONS.md#changelog).

Releases before 1.7.0 are described on the
[releases page](https://github.com/meerkatcrm/meerkat-crm/releases).

## [Unreleased]

### Added

- **Social profiles** ([#443](https://github.com/meerkatcrm/meerkat-crm/issues/443)): LinkedIn,
  GitHub and other profiles are a contact field of their own. You can edit, search and export them,
  and they sync with your phone and CardDAV server.

### Changed

- **Copies made before an upgrade expire**: the database copies in `pre-upgrade/` are deleted after
  30 days, once an upgrade has succeeded. They used to keep deleted contacts and accounts for much
  longer.

### Fixed

- **Failed upgrades keep the copy you need**: a container that restarted again and again during a
  failed upgrade deleted the copy from before the upgrade, the only one the old version can open.
- **Contacts deleted in Meerkat stayed in Apple Contacts**: they now disappear there with the next
  sync.
- **Lists in Apple Contacts no longer become contacts**: they are kept for your devices, but not
  shown as people in Meerkat.
- **Sync keeps more contact details**: company cards, cards without a name, custom labels, repeated
  job details and special characters now come back unchanged from phones and CardDAV servers.
- **Outdated deletions are refused**: a device can no longer delete a contact that has changed since
  its last sync.

### Internal

- **Dev server listens on localhost only**: use `yarn start --host` to open it from another device.

## [2.0.1] - 2026-12-27

### Fixed

- **Docker image on arm64**: the 2.0.0 image did not start on a Raspberry Pi, Apple Silicon or other
  ARM servers.

## [2.0.0] - 2026-12-27

> **Breaking change**: the separate `-backend` and `-frontend` images are gone. Move to
> `ghcr.io/meerkatcrm/meerkat-crm` with the current `docker-compose.yml`; volumes and ports stay the
> same.
>
> **Breaking change**: an older version cannot open the upgraded database, so back up your database
> and photos first. Contacts you deleted earlier appear in the new trash and are deleted for good
> after 30 days, unless you change `TRASH_RETENTION_DAYS`.
>
> **Breaking change**: set `ENCRYPTION_KEY`, which protects stored passwords and a future version
> will require, and, behind a reverse proxy, `TRUSTED_PROXIES`. Without the second, one visitor who
> hits a limit blocks everyone.
>
> **Breaking change**: several API responses and status codes changed. The [release
> notes](https://github.com/meerkatcrm/meerkat-crm/releases/tag/v2.0.0) list them, with all upgrade
> steps.

### Added

- **Trash**: deleted contacts can be restored with their notes, reminders, relationships and photo
  for 30 days.
- **Search everything**: the search in the header finds contacts, notes, activities and gifts, by
  any text in them and regardless of accents.
- **Gifts**: keep gift ideas and gifts given or received on an optional tab of a contact.
- **Life events**: add events such as First met, Wedding or New job to a contact's timeline.
- **Images on notes and activities** ([#159](https://github.com/meerkatcrm/meerkat-crm/issues/159)):
  each can carry one image, shown in the timeline.
- **Bulk edit and previous/next** ([#246](https://github.com/meerkatcrm/meerkat-crm/issues/246)):
  change circles and fields of many contacts at once, or archive them, and step through the list
  from an open contact.
- **Built-in backups**: administrators can make and download backups of the database and photos
  under Settings. Set `BACKUP_ENABLED=true` for a daily one.
- **Import a data export** ([#191](https://github.com/meerkatcrm/meerkat-crm/issues/191)): restore
  contacts, notes, activities, reminders and more from the CSV file that Export Data creates. A
  preview shows what will be added.
- **Immich** ([#60](https://github.com/meerkatcrm/meerkat-crm/issues/60)): link contacts to the
  people in your Immich photos and take over their picture and birthday, or choose photos for notes
  and activities.
- **AI assistants**: an optional MCP server lets an assistant such as Claude look up contacts and
  add notes, activities, reminders and gifts. It is off by default and cannot delete contacts.
- **Calendar feed**: subscribe to birthdays and open reminders from any calendar app through a
  secret link.
- **Start and end dates on relationships**
  ([#179](https://github.com/meerkatcrm/meerkat-crm/issues/179)): ended relationships are marked in
  the list and can be hidden in the network graph.
- **Activities over several days**: activities can have an end date, and longer calendar events are
  imported with theirs.
- **Mark a contact as yourself** ([#184](https://github.com/meerkatcrm/meerkat-crm/issues/184)): you
  are left out of birthday lists and Stay in Touch, and the network graph can center on you.
- **Note field** ([#290](https://github.com/meerkatcrm/meerkat-crm/issues/290)): the notes box of a
  contact on your phone now shows in Meerkat and can be edited there.
- **Gender in your own words, and pronouns**
  ([#193](https://github.com/meerkatcrm/meerkat-crm/issues/193)): gender is now free text, and
  pronouns have their own field.
- **Remove a profile picture** ([#312](https://github.com/meerkatcrm/meerkat-crm/issues/312)): a
  contact's picture can now be deleted.
- **Paste a profile picture** ([#315](https://github.com/meerkatcrm/meerkat-crm/issues/315)): use an
  image from the clipboard without saving it as a file first.
- **Filter birthdays by circle** ([#346](https://github.com/meerkatcrm/meerkat-crm/issues/346)): the
  filter applies to the dashboard, the daily email and the webhook.
- **Add a circle to an activity** ([#186](https://github.com/meerkatcrm/meerkat-crm/issues/186)):
  all its contacts are added in one step.
- **More control over imports**: filter and sort the preview, set an action for all shown rows, and
  add everyone to circles. The result says why a row was skipped.
- **Sign-in for native apps** ([#348](https://github.com/meerkatcrm/meerkat-crm/issues/348)):
  approve an app with a code in the browser; it never sees your password.
- **Phone sync with SSO** ([#360](https://github.com/meerkatcrm/meerkat-crm/issues/360)): the
  CardDAV server accepts an API token as the password, for accounts without one.
- **SSO-only sign-in**: `DISABLE_PASSWORD_LOGIN=true` turns off passwords, and `OIDC_PROVIDER_NAME`
  sets the name on the SSO button.
- **Password reset without email**: `meerkat reset-password <user>` gives a locked-out user a new
  password.
- **Monitoring**: optional Prometheus metrics at `/metrics`.

### Changed

- **One process in the Docker image**
  ([#328](https://github.com/meerkatcrm/meerkat-crm/issues/328)): it no longer contains nginx and
  can run as any user.
- **Search matches the start of words**: `mull` finds "Müller", but `ller` no longer does.
- **Regrouped settings**: they are now under Account, Contacts, Integrations and Import & export.
- **Clearer errors**: forms explain what is wrong in your language, a locked account says for how
  long, and sync errors say what failed.
- **Phone numbers and email addresses are links**: click one on the contact page to call or write.
- **Calendar buttons on date fields**: pick a date or type it as before.
- **Contacts without a name** show their organization or email address.
- **Documentation has a new address**: [docs.meerkat-crm.com](https://docs.meerkat-crm.com). Old
  links redirect.

### Removed

- **Anniversary field**: existing anniversaries are now life events on the timeline and still sync
  to your phone.

### Fixed

- **Recurring reminders drifted**: a monthly reminder on the 31st stayed on the 28th after February.
  A birthday on 29 February now returns to the 29th in leap years.
- **Edits in macOS Contacts created duplicates**
  ([#345](https://github.com/meerkatcrm/meerkat-crm/issues/345)): they now update the contact.
- **Birthdays without a year on Apple devices**
  ([#336](https://github.com/meerkatcrm/meerkat-crm/issues/336)): syncing no longer changes them.
- **Sync could overwrite the wrong contact**: a contact on the server with only the same name could
  replace the details of yours.
- **Sync stops if most contacts are missing on the server**: they used to be deleted in Meerkat too.
- **Circles survive a sync**: several circles came back from a CardDAV server as one.
- **Imports no longer lose or duplicate data**: updating contacts from CSV or Monica keeps details
  the source lacks, and confirming twice adds nothing twice.
- **More CSV files can be read**: files separated by semicolons or tabs, or saved by older Windows
  programs, now import correctly.
- **Calendar events shortly after midnight** no longer land on the day before.

### Security

- **Password changes end all other sessions** at once.
- **Nobody can lock you out by guessing your password**: failed sign-ins now count per account and
  address.
- **Leaked API tokens cannot create new ones**: revoking the token is enough.
- **Credentials stay with their server**: sync and import refuse redirects that would send them
  elsewhere.

### Internal

- **OpenAPI document for the whole API**: it generates the frontend types and the [API
  reference](https://docs.meerkat-crm.com/api-explorer.html).
- **Dev stage**: `make stage-up` runs the app with test data, a CardDAV server and a mail catcher.

## [1.8.0] - 2026-11-10

> **Breaking change**: images are now published at `ghcr.io/meerkatcrm/*`. Update the `image:` lines
> in your compose file, or you will not get this or later releases.
>
> **Breaking change**: `JWT_EXPIRY_HOURS` is now the longest idle time, and `JWT_MAX_SESSION_HOURS`
> limits the whole session. Everyone signs in once more. `FRONTEND_URL=*` no longer works together
> with SSO.
>
> **Breaking change**: some API errors and status codes changed. The [release
> notes](https://github.com/meerkatcrm/meerkat-crm/releases/tag/v1.8.0) list them, with all upgrade
> steps.

### Added

- **Find and merge duplicates**: Meerkat lists contacts that share a name, email address or phone
  number. You choose which details to keep when you merge them.
- **Employment history**: a new tab lists past and current jobs.
- **Simplified Chinese translation**.
- **Choose which circles sync to your phone**: sync all contacts, only some circles, or all except
  some.
- **Deceased contacts**: mark a contact as deceased to leave them out of birthday reminders.
- **Birthday reminders on the contact page**
  ([#176](https://github.com/meerkatcrm/meerkat-crm/issues/176)): turn them on or off at any time.
  They follow changes of the birthday.
- **Export a single contact as a vCard**: choose version 3.0 or 4.0, also for the export of all
  contacts.
- **Hide empty contact fields**: an optional setting; a button shows them when you want to fill them
  in.

### Changed

- **Stay signed in while you use Meerkat**: active users are no longer logged out after a fixed
  time.
- **Faster first load**: the initial download is about half the size.
- **Better on phones and at high zoom**: pages no longer scroll sideways, and buttons show their
  full label.
- **Collapsible sidebar**: it is wider and can shrink to icons.
- **Monica import keeps more**: children without a contact of their own are kept with their
  birthdays, and the report lists each skipped item.

### Fixed

- **Recurring reminders stopped after you completed them once**: this affected every birthday
  reminder since 0.6.0. They return at their next date.
- **Birthday reminders on the wrong day**: far east of UTC they were saved a day early.
- **Sync with Mailbox.org and similar servers**
  ([#255](https://github.com/meerkatcrm/meerkat-crm/issues/255)): it used to fail with an error.
- **Older vCard files** ([#250](https://github.com/meerkatcrm/meerkat-crm/issues/250)): importing
  version 2.1 kept only the name.
- **Contacts deleted on a phone** now also lose their notes, reminders and relationships in Meerkat,
  and details removed there no longer come back.
- **Dates follow your preferred format**
  ([#232](https://github.com/meerkatcrm/meerkat-crm/issues/232)) in activities, the timeline and the
  network graph.

### Security

- **Deleted users lose access at once**: their API tokens and sessions stop working, and their
  stored credentials are deleted.
- **Login and password reset no longer reveal which accounts exist**.
- **Webhooks cannot be tricked into reaching private addresses** when you block those.

### Internal

- **Vite replaces Create React App** for the frontend build.
- **Linting and formatting run in CI**, and `make precommit` runs the same checks locally.

## [1.7.1] - 2026-11-08

### Added

- **Notice that the project has moved**: the login page says that new releases come from
  `ghcr.io/meerkatcrm/*`. This is the last release at the old address.

## [1.7.0] - 2026-08-12

### Added

- **Import from Monica**: an assistant brings your data over from a Monica server.
- **Sync with your own CardDAV server**: Meerkat can connect to an address book elsewhere, besides
  being a server itself.
- **Create a contact while adding a relationship**: no need to leave the dialog.
- **GIF and WebP profile pictures**.

### Changed

- **The network graph remembers your filters**.

### Fixed

- **SSO with more providers**: sign-in now also works if the provider sends the email address and
  profile separately.
- **Profile photos in vCard imports**: they were discarded when you imported several contacts at
  once.

[Unreleased]: https://github.com/meerkatcrm/meerkat-crm/compare/v2.0.1...main
[2.0.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.8.0...v2.0.0
[1.8.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.7.0...v1.8.0
[1.7.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.6.2...v1.7.0
