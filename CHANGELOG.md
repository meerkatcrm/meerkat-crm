# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

## [Unreleased]

### Added

- **Richer contacts list**: filter by several circles, sort by last update or last name, and pick
  a compact view.
- **Phone numbers in a standard form**: a number is stored in the international format (E.164) when
  its contact is saved, so one number written two ways is found, merged and imported as one. Choose a
  default country in the settings for numbers without "+", and whether CardDAV sends numbers in the
  standard form or as you typed them. Numbers already stored change when their contact is next saved.
- **Circles page** ([#186](https://github.com/meerkatcrm/meerkat-crm/issues/186)): see all your
  circles and their contacts in one place, give a circle a colour and a description, rename or
  delete it, and create one before it has any contacts.
- **Social profiles** ([#443](https://github.com/meerkatcrm/meerkat-crm/issues/443)): LinkedIn,
  GitHub and other profiles are a contact field of their own. You can edit, search and export them,
  and they sync with your phone and CardDAV server.
- **Add a contact to an existing activity** ([#459](https://github.com/meerkatcrm/meerkat-crm/issues/459)):
  pick it on the contact's page instead of entering it again.
- **Several images per note and activity** ([#452](https://github.com/meerkatcrm/meerkat-crm/issues/452)):
  add up to 20, put them in order and view them full screen.
- **Photo gallery** ([#452](https://github.com/meerkatcrm/meerkat-crm/issues/452)): keep up to 50 photos
  per contact and use any of them as the profile picture.

### Changed

- **Select contacts by their avatar**: the list shows 25 per page.
- **Copies made before an upgrade expire**: the database copies in `pre-upgrade/` are deleted after
  30 days, once an upgrade has succeeded. They used to keep deleted contacts and accounts for much
  longer.

### Deprecated

- **The single `image` field in the API** ([#452](https://github.com/meerkatcrm/meerkat-crm/issues/452)):
  it and its endpoints only reach the first image of a note or activity.

### Fixed

- **Sync no longer marks unchanged contacts as updated**: a phone that writes a contact back
  unchanged no longer moves its last-update date.
- **Failed upgrades keep the copy you need**: a container that restarted again and again during a
  failed upgrade deleted the copy from before the upgrade, the only one the old version can open.
- **Today's date of death was refused** ([#455](https://github.com/meerkatcrm/meerkat-crm/issues/455)):
  this happened in time zones ahead of UTC.
- **Contacts deleted in Meerkat stayed in Apple Contacts**: they now disappear there with the next
  sync.
- **Lists in Apple Contacts no longer become contacts**: they are kept for your devices, but not
  shown as people in Meerkat.
- **Sync keeps more contact details**: company cards, cards without a name, custom labels, repeated
  job details and special characters now come back unchanged from phones and CardDAV servers.
- **Outdated deletions are refused**: a device can no longer delete a contact that has changed since
  its last sync.

### Security

- **Docker image with current security fixes**: the 2.0.1 image contains system packages with known
  vulnerabilities that already have a fix.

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

## [1.6.2] - 2026-07-25

### Fixed

- **All-in-one image on ARM**: the image now runs on ARM servers such as a Raspberry Pi.

## [1.6.1] - 2026-07-14

### Fixed

- **Docker health check** ([#175](https://github.com/meerkatcrm/meerkat-crm/issues/175)): the container
  was reported as unhealthy on some systems.

## [1.6.0] - 2026-07-12

### Added

- **Calendar sync**: events from your iCal calendars, also password-protected ones, become
  activities. You choose how often each calendar is read.
- **French translation**.
- **ISO date format**: enter and show dates as YYYY-MM-DD.

### Changed

- **One Docker image**: Meerkat now ships as a single all-in-one image, which the default
  `docker-compose.yml` uses. The separate backend and frontend images are still published.

### Fixed

- **Line breaks in text fields**: multi-line text on a contact is shown with its line breaks.

## [1.5.0] - 2026-06-23

### Added

- **More contact fields**: new optional fields that you can turn on or off, and fields that take
  several values, such as addresses. The import reads them too.
- **Email through your own SMTP server**: reminder, birthday and password reset emails no longer
  need Resend.
- **Spanish translation**.
- **Custom address types**: label an address with a type of your own.
- **Today's birthdays stand out** on the dashboard.

### Changed

- **Integrations page**: a new layout that matches the rest of the app.

## [1.4.1] - 2026-05-23

### Fixed

- **Reminder times**: set `REMINDER_TIMEZONE` so that reminders go out at the configured time in
  your time zone.

## [1.4.0] - 2026-05-19

### Added

- **Webhooks**: notify other software when something changes in Meerkat.

## [1.3.6] - 2026-05-04

### Fixed

- **Phone sync with large address books**: syncing many contacts ran into the request limit.

## [1.3.5] - 2026-04-27

### Added

- **Network graph**: center it on a contact and filter it by circle.

### Changed

- **Italian translation**: updated.

## [1.3.4] - 2026-04-17

### Added

- **Type to find a circle**: the circle dropdown on a contact filters as you type.

### Changed

- **API tokens for all users** ([#108](https://github.com/meerkatcrm/meerkat-crm/issues/108)): they are
  no longer limited to administrators.

### Fixed

- **Open a contact in a new tab** ([#110](https://github.com/meerkatcrm/meerkat-crm/issues/110)):
  Cmd-click or Ctrl-click in the contact list now works.

## [1.3.3] - 2026-04-13

### Added

- **Close registration**: `DISABLE_REGISTRATION=true` stops new users from signing up.

### Fixed

- **Wrong dates west of UTC**: dates could be shown wrongly in time zones behind UTC.

## [1.3.2] - 2026-04-11

No user-facing changes: dependency updates and clearer documentation for SSO.

## [1.3.1] - 2026-04-10

### Added

- **SSO with self-hosted providers**: `OIDC_TRUST_EMAIL=true` accepts email addresses that the
  provider has not marked as verified.

## [1.3.0] - 2026-04-10

### Added

- **Single sign-on**: sign in through an OIDC provider, as a new user or linked to an existing
  account.
- **Pets as relationships**: cat, dog and pet are new relationship types.

## [1.2.3] - 2026-04-06

### Fixed

- **ARM64 Docker images**: repairs the images introduced in 1.2.2.

## [1.2.2] - 2026-04-06

### Added

- **Docker images for ARM64**, for a Raspberry Pi and similar servers.

## [1.2.1] - 2026-04-05

### Added

- **Italian translation**.

### Fixed

- **Dialogs keep your input**: a click outside a dialog no longer closes it.

## [1.2.0] - 2026-04-03

### Added

- **API tokens**: administrators can create tokens to script against Meerkat or connect other
  applications.
- **Run the container as your own user**: `PUID` and `PGID` set its user and group.

### Changed

- **Shorter usernames**: one character is enough.

## [1.1.0] - 2026-03-31

### Added

- **Birthday separators** ([#67](https://github.com/meerkatcrm/meerkat-crm/issues/67)): they are typed
  for you as you enter a date.
- **Health check from outside**: `/health` is reachable through the web address, for monitors such
  as Uptime Kuma.

### Fixed

- **Password length**: passwords longer than 72 characters are refused.

## [1.0.0] - 2026-03-26

First stable release: contacts with circles and relationships, notes and activities on a timeline,
reminders by email, upcoming birthdays and sync with your phone through CardDAV, in English and
German.

Versions before 1.0.0 were development versions without release notes.

[Unreleased]: https://github.com/meerkatcrm/meerkat-crm/compare/v2.0.1...main
[2.0.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.8.0...v2.0.0
[1.8.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.7.0...v1.8.0
[1.7.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.7.0...v1.7.1
[1.7.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.6.2...v1.7.0
[1.6.2]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.6.1...v1.6.2
[1.6.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.6.0...v1.6.1
[1.6.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.4.1...v1.5.0
[1.4.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.6...v1.4.0
[1.3.6]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.5...v1.3.6
[1.3.5]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.4...v1.3.5
[1.3.4]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.3...v1.3.4
[1.3.3]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.2...v1.3.3
[1.3.2]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.1...v1.3.2
[1.3.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.2.3...v1.3.0
[1.2.3]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.2.2...v1.2.3
[1.2.2]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.2.1...v1.2.2
[1.2.1]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/meerkatcrm/meerkat-crm/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/meerkatcrm/meerkat-crm/releases/tag/v1.0.0
