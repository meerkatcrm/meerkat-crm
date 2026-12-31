---
title: API Reference
nav_order: 8
has_children: false
---

# API Reference

The endpoints converted to the OpenAPI contract so far are in the
[API Explorer](api-explorer.html), with their parameters, request bodies and responses.
It is rendered from [openapi.json](openapi.json), an OpenAPI 3.1 document generated from
the code, so both are always current. Import that file into Postman or Bruno, or feed it
to a client generator. The rest of this page is written by hand.

## Base URL

```
/api/v1
```

## Authentication

Auth endpoints (`/login`, `/register`, `/logout`, `/password-reset/*`) are public. All other endpoints require authentication.

Admin endpoints (`/admin/*`) additionally require the user to have the admin flag set.

Login sets an httpOnly JWT cookie. Subsequent requests must include it (i.e. send with `credentials: 'include'`). The cookie name and domain are configured via `COOKIE_DOMAIN` and `COOKIE_SECURE`.

Sessions are sliding: when a request authenticated by the cookie arrives with less than half of `JWT_EXPIRY_HOURS` left, the response carries a fresh `auth_token` cookie. The renewal stops at `JWT_MAX_SESSION_HOURS` after login, and also once the user has been deleted or has changed their password. A session already issued keeps working until it expires. Bearer tokens (JWT or API) are never refreshed.

Alternatively, API tokens can be used in the `Authorization` header:

```
Authorization: Bearer meerkat_<token>
```

API tokens are created and managed in the web app under Settings, Integrations, or with the [API token endpoints](#api-tokens). A token always has normal user rights: admin endpoints refuse it. The plaintext token is only returned once at creation time.

## Error Responses

All errors follow the same structure:

```json
{
  "code": "NOT_FOUND",
  "message": "Contact not found",
  "details": {}
}
```

Common error codes:

| Code | HTTP status |
|---|---|
| `UNAUTHORIZED` | 401 |
| `INVALID_CREDENTIALS` | 401 |
| `TOKEN_EXPIRED` | 401 |
| `FORBIDDEN` | 403 |
| `NOT_FOUND` | 404 |
| `VALIDATION_ERROR` | 400 |
| `INVALID_INPUT` | 400 |
| `ALREADY_EXISTS` | 409 |
| `RATE_LIMIT_EXCEEDED` | 429 |
| `INTERNAL_ERROR` | 500 |

## Request IDs

Every request and response carries an `X-Request-ID` header created by the middleware.

---

## Endpoints

### Auth

| Method | Path | Description |
|---|---|---|
| `POST` | `/register` | Create a new user account |
| `POST` | `/login` | Authenticate and set session cookie |
| `POST` | `/logout` | Clear session cookie |
| `POST` | `/check-password-strength` | Validate a password without registering |
| `POST` | `/password-reset/request` | Send a password reset email |
| `POST` | `/password-reset/confirm` | Apply a password reset token |

### Users

| Method | Path | Description |
|---|---|---|
| `GET` | `/users/me` | Get the current user |
| `POST` | `/users/change-password` | Change password |
| `PATCH` | `/users/language` | Update UI language preference |
| `PATCH` | `/users/date-format` | Update date format preference |
| `PATCH` | `/users/mcp` | Turn the [MCP server](mcp.md) on or off (`{"mcp_enabled": true}`). Off by default. Refuses API tokens |
| `GET` | `/users/custom-fields` | Get custom field names |
| `PATCH` | `/users/custom-fields` | Update custom field names |

### Contacts

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts` | List contacts (supports search and circle filter). `search` matches name, nickname, e-mail addresses and phone numbers: case and accents are ignored (`zoe` finds `Zoë`), and every word must match the start of a word, in any order (`mül zo`). It also matches the names of relationships without a contact of their own, anywhere in the name. Without `sort` the best match comes first (for a substring search: names that start with the term). Search terms are cut at 200 characters and 32 words. Terms made only of digits and phone punctuation (`795550`; in a term that also has letters, numbers match the start of a word), with no letters or digits, or in a script written without spaces between words (Chinese, Japanese, Korean, Thai, Lao, Khmer, Myanmar, Tibetan) are substring searches. `search` on `/notes` and `/activities` matches the same way but keeps date order |
| `POST` | `/contacts` | Create a contact |
| `GET` | `/contacts/:id` | Get a contact (supports filtering the returned fields) |
| `PUT` | `/contacts/:id` | Update a contact |
| `DELETE` | `/contacts/:id` | Delete a contact |
| `POST` | `/contacts/:id/archive` | Archive a contact |
| `POST` | `/contacts/:id/unarchive` | Unarchive a contact |
| `GET` | `/contacts/circles` | List the names of all circles, those without contacts included |
| `GET` | `/contacts/random` | Get five random contacts |
| `GET` | `/contacts/birthdays` | Get upcoming birthdays |
| `POST` | `/contacts/:id/profile_picture` | Upload a profile picture (multipart) |
| `GET` | `/contacts/:id/profile_picture` | Get a contact's profile picture |
| `GET` | `/proxy/image` | Proxy an external image URL for upload preview |

### Relationships

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts/:id/relationships` | List outgoing relationships |
| `GET` | `/contacts/:id/incoming-relationships` | List incoming relationships |
| `POST` | `/contacts/:id/relationships` | Create a relationship |
| `PUT` | `/contacts/:id/relationships/:rid` | Update a relationship |
| `DELETE` | `/contacts/:id/relationships/:rid` | Delete a relationship |

### Circles

| Method | Path | Description |
|---|---|---|
| `GET` | `/circles` | List the circles with their `color`, `description` and `contact_count` |
| `POST` | `/circles` | Create a circle that no contact is in yet (`201`) |
| `PUT` | `/circles` | Set a circle's colour and description, and rename it with `new_name` |
| `DELETE` | `/circles?name=` | Delete a circle and take every contact out of it |

A circle is named in the body or the query, not the path. A name is looked up as written first and without regard to case otherwise; where contacts carry two spellings (`Family` and `family`), each is a circle of its own that shares the colour and description, and a rename or delete changes only the one named. Which contacts are in a circle is the `circles` list of each contact: a circle exists when a contact is in it or when it was created here, and contacts join and leave through `PUT /contacts/:id` or `POST /contacts/bulk-update`. `contact_count` leaves out archived contacts and those in the trash.

`PUT /circles` replaces the colour (a hex colour such as `#1976d2`) and the description. With `new_name` the circle is renamed on every contact, those in the trash included, and in the circle filters of the CardDAV server and the birthdays; a name another circle has is refused with `409`. `DELETE /circles` keeps the contacts and leaves the circle filters as they are. Contacts changed by either send `contact.updated`.

### Gifts

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts/:id/gifts` | List the contact's gift ideas and the gifts given to and received from them |
| `POST` | `/gifts` | Create a gift |
| `GET` | `/gifts/:id` | Get a gift with its contacts |
| `PUT` | `/gifts/:id` | Replace a gift's details and contacts |
| `DELETE` | `/gifts/:id` | Delete a gift |

A gift has a `title`, a `status` (`idea`, `given` or `received`), at least one contact in `contact_ids`, and optionally a `description`, a `url` and a `date` (`YYYY`, `YYYY-MM` or `YYYY-MM-DD`).

`PUT /gifts/:id` replaces the contacts, except that a contact in the trash keeps its link: it can be neither chosen nor removed until it is restored.

Webhook events: `gift.created`, `gift.updated` (both with the gift as the API returns it) and `gift.deleted` (with its `id`). Gifts deleted along with a contact that is deleted for good send no event.

### Life Events

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts/:id/life-events` | List a contact's life events, latest first; events without a year come last |
| `POST` | `/contacts/:id/life-events` | Create a life event |
| `PUT` | `/contacts/:id/life-events/:eid` | Update a life event |
| `DELETE` | `/contacts/:id/life-events/:eid` | Delete a life event |

`POST` / `PUT` body (`type` is any text up to 50 characters; `date` is `YYYY-MM-DD`, or `--MM-DD` when the year is unknown; `note` is optional):

```json
{
  "type": "Wedding",
  "date": "2015-06-01",
  "note": "By the lake"
}
```

### Employment History

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts/:id/employment-history` | List entries, current and most recent first |
| `POST` | `/contacts/:id/employment-history` | Create an entry |
| `PUT` | `/contacts/:id/employment-history/:eid` | Update an entry |
| `DELETE` | `/contacts/:id/employment-history/:eid` | Delete an entry |
| `POST` | `/contacts/:id/employment-history/:eid/end` | End a current entry (sets `end_date` to the optional `date` query parameter, `YYYY-MM-DD`, or else today in UTC); `400` if already ended |

`POST` / `PUT` body:

```json
{
  "organization": "Acme Inc.",
  "department": "Engineering",
  "job_title": "Developer",
  "role": "Team lead",
  "start_date": "2021-03",
  "end_date": "",
  "notes": ""
}
```

At least one of `organization`, `department`, `job_title` or `role` is required (entries backfilled from a contact with only a job title have no organization). `start_date` and `end_date` accept `YYYY`, `YYYY-MM` or `YYYY-MM-DD`; an empty `end_date` marks the entry as current, and `end_date` must not be before `start_date`. Responses wrap the entry (or list) in an `employment_history` key.

Every change recomputes the contact's `organization`, `department`, `job_title` and `role` from the current entry with the latest `start_date`. Entries can be embedded in `GET /contacts` with `includes=employment_history`, and are included in `GET /contacts/:id` as `employment_histories` (not when the `fields` filter is used). Webhook events: `employment_history.created`, `employment_history.updated`, `employment_history.deleted`.

Creating a contact with these fields, `PUT /contacts/:id`, importing, or a CardDAV sync with non-empty values updates the current entry, or creates one if none exists. Changing a value overwrites the current entry, so to record a job change and keep the previous job, end the entry and create a new one through the endpoints above.

`PUT /contacts/:id` keeps the stored value of any of these fields that is blank or missing, so it can't clear them. Importing and CardDAV sync replace all four unless all four are blank. Blanking all four does not end or delete the entry: the values are re-derived from it (end or delete the entry instead).

`PUT /contacts/:id`, CardDAV and remote address book sync treat values identical to the most recently ended entry as stale: the values are re-derived from the current entry, or emptied if there is none, and no entry is created or changed. To reopen a job through the API, create a new entry through the endpoints above.

### Notes

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts/:id/notes` | List notes for a contact |
| `POST` | `/contacts/:id/notes` | Create a note for a contact |
| `GET` | `/notes` | List unassigned notes |
| `POST` | `/notes` | Create an unassigned note |
| `GET` | `/notes/:id` | Get a note |
| `PUT` | `/notes/:id` | Update a note |
| `DELETE` | `/notes/:id` | Delete a note |

### Search

| Method | Path | Description |
|---|---|---|
| `GET` | `/search?q=` | Search contacts, notes, activities and gifts at once. The answer has a group per kind (`contacts`, `notes`, `activities`, `gifts`), each with its `total` and one page of `items`; `type` answers one group only, `page` and `limit` (default 25, at most 100) page through it. `q` matches as `search` on `/contacts` does. Contacts match by any of their text (names, e-mail addresses, phone numbers, organization, job title, department, role, middle name, addresses, websites, messenger handles, circles, the text fields, the note, custom field values), best match first and archived ones last; `detail` is the text that matched when the name did not, `detail_field` the field it is from and `detail_name` the name of a custom field; notes (of every contact, and unassigned) and activities match by their text, newest first. Contacts in the trash and their notes are not found. Matched text comes as segments (`{"text": "Zoë", "match": true}`), never as HTML: `name` and `detail` of a contact, `snippet` of a note, `title` and `snippet` of an activity or a gift. Gifts match by title and description, newest first, and come with their `status`, `date` and `contacts` (`id` and `name`); a gift whose contacts are all in the trash is not found |

### Activities

| Method | Path | Description |
|---|---|---|
| `GET` | `/activities` | List all activities. `fromDate` and `toDate` (`YYYY-MM-DD`) keep the activities with at least one day in that range |
| `POST` | `/activities` | Create an activity. The optional `end_date` is the last day of an activity that spans several days: it is stored as a day, an end on the day of `date` is stored as none, and one before `date` answers `400` |
| `GET` | `/activities/:id` | Get an activity |
| `PUT` | `/activities/:id` | Update an activity. `end_date` is replaced like the other fields: leaving it out removes it |
| `DELETE` | `/activities/:id` | Delete an activity |
| `GET` | `/contacts/:id/activities` | List activities for a contact |
| `POST` | `/contacts/:id/activities` | Add the contact to existing activities, `{"activity_ids": [1, 2]}` (at most 100). Those who already took part stay, and so does everything else about the activities, except `UpdatedAt` of those the contact joins. Changes all of them or, on an error, none |

### Images

A note or an activity takes up to 20 images, a contact up to 50, in an order you set. A contact can get more when a profile picture from elsewhere, such as a sync, joins its images because another one replaces it, or when contacts are merged. `image_ids` of a note or an activity lists them.

| Method | Path | Description |
|---|---|---|
| `GET` | `/contacts/:id/images` | A contact's own images, which of them is the profile picture, and the images of its notes and activities |
| `PUT` | `/contacts/:id/profile_image` | Cut the profile picture from one of the contact's images, `{"image_id": 3, "crop": {"x": 0.1, "y": 0, "width": 0.5}}`. The crop is a square in fractions of the image's size; without it the centre is used |
| `POST` | `/notes/:id/images`, `/activities/:id/images`, `/contacts/:id/images` | Add an image (multipart field `image`; JPEG, PNG or HEIC, at most 10 MB) after the ones already there. Answers its `id` and all `image_ids` |
| `PUT` | `/notes/:id/images`, `/activities/:id/images`, `/contacts/:id/images` | Set the order, `{"image_ids": [3, 1, 2]}`. Name every image once; `409` when the images have changed meanwhile |
| `GET` | `/images/:id` | Download an image. `?thumbnail=true` gives a copy of at most 480 pixels. An id always stands for the same picture, so it can be cached for good |
| `DELETE` | `/images/:id` | Delete an image. If it is a contact's profile picture, that goes too |
| `GET`, `POST`, `DELETE` | `/notes/:id/image`, `/activities/:id/image` | **Deprecated**, use the endpoints above. Download, replace or remove the first image, for clients that know one image only. The field `image` of a note or an activity, also deprecated, is the name of that file |

### Reminders

| Method | Path | Description |
|---|---|---|
| `GET` | `/reminders` | List all reminders |
| `GET` | `/reminders/upcoming` | List upcoming reminders (used by dashboard) |
| `GET` | `/reminders/:id` | Get a reminder |
| `PUT` | `/reminders/:id` | Update a reminder |
| `DELETE` | `/reminders/:id` | Delete a reminder |
| `POST` | `/reminders/:id/complete` | Mark a reminder complete (creates timeline entry) |
| `GET` | `/contacts/:id/reminders` | List reminders for a contact |
| `POST` | `/contacts/:id/reminders` | Create a reminder for a contact |
| `GET` | `/contacts/:id/reminder-completions` | List completion history for a contact (timeline entries) |
| `DELETE` | `/reminder-completions/:id` | Delete a completion entry |

### Import

| Method | Path | Description |
|---|---|---|
| `POST` | `/contacts/import/upload` | Upload a CSV file, returns parsed preview data |
| `POST` | `/contacts/import/preview` | Apply column mapping, returns contacts with duplicate detection |
| `POST` | `/contacts/import/confirm` | Execute the import with per-row decisions. The result lists each row that was not imported in `skipped_rows`, with its row number, name, `reason` (`skipped` in the preview, `invalid`, or `failed`) and, for the last two, a `detail`. A row that also has an entry in `errors` repeats it in `error` |
| `POST` | `/contacts/import/vcf/upload` | Upload a VCF file, returns contacts with duplicate detection |
| `POST` | `/contacts/import/vcf/confirm` | Execute the VCF import. Same result as `/contacts/import/confirm`, including `skipped_rows` |
| `POST` | `/import` | Import a file from `GET /export` into the current account (multipart field `file`). Add `?dry_run=true` to get the result without saving anything |

`POST /import` returns, for `contacts`, `relationships`, `activities`, `notes`, `life_events`, `employment_history`, `gifts` and `reminders`, how many records were `created`, how many were `existing` (already in the account and left unchanged) and how many were `skipped`. It also returns `custom_fields_added`, `warnings` (at most 50) and `more_warnings` (how many more there were). Contacts are matched to existing ones by email, name or phone, as in the CSV import; importing the same file twice adds nothing. A file that is not a data export, or a `dry_run` value other than `true`, `false`, `1`, `0`, `t` or `f` (as written or in capitals), is rejected with `400`.

### Export

| Method | Path | Description |
|---|---|---|
| `GET` | `/export` | Download all data as CSV, in sections (`=== CONTACTS ===`, `=== RELATIONSHIPS ===`, `=== ACTIVITIES ===`, `=== NOTES ===`, `=== LIFE EVENTS ===`, `=== EMPLOYMENT HISTORY ===`, `=== GIFTS ===`, `=== REMINDERS ===`) that `POST /import` reads back |
| `GET` | `/export/vcf` | Download all contacts as VCF (includes photos) |
| `GET` | `/contacts/:id/vcf` | Download one contact as VCF, named after the contact |

### Network

| Method | Path | Description |
|---|---|---|
| `GET` | `/graph` | Get contact network graph data |

### API Tokens

| Method | Path | Description |
|---|---|---|
| `GET` | `/api-tokens` | List all API tokens for the current user |
| `POST` | `/api-tokens` | Create an API token — returns the plaintext token once |
| `DELETE` | `/api-tokens/:id` | Revoke an API token |

`POST /api-tokens` body:

```json
{ "name": "my token" }
```

Response includes `token` (the `meerkat_…` plaintext value) only on creation. Subsequent list responses omit it.

### Calendar feed (ICS)

| Method | Path | Description |
|---|---|---|
| `GET` | `/ics-feed` | Whether the user has a feed: `enabled`, `created_at`, `last_fetched_at` |
| `POST` | `/ics-feed` | Create the feed, or give it a new URL (the old one stops working) |
| `DELETE` | `/ics-feed` | Revoke the feed |

`POST /ics-feed` answers `201` with `feed` and `path`, the path of the feed on the server (`/ics/<token>.ics`, outside `/api/v1`). Only a hash of the token is stored, so the path is returned this once.

`GET /ics/<token>.ics` is the feed itself: the user's birthdays and open reminders as `text/calendar`. It takes no other credentials, answers `404` to every unknown token, and supports `If-None-Match`.

### Sign-in for native apps

An app can get an API token without the user pasting one, and without ever seeing a password. The flow follows OAuth 2.0 Device Authorization ([RFC 8628](https://www.rfc-editor.org/rfc/rfc8628)) and works the same for password and SSO accounts. It is not a general OAuth server: there is no client registration, no scopes and no refresh token. The result is an ordinary API token, which the user can revoke under **Settings → Integrations**.

| Method | Path | Description |
|---|---|---|
| `POST` | `/device-auth` | Start a sign-in (no authentication) |
| `POST` | `/device-auth/token` | Poll for the API token (no authentication) |
| `GET` | `/device-auth/request?user_code=…` | Look up a pending sign-in (used by the approval page) |
| `POST` | `/device-auth/approve` | Approve a pending sign-in, body `{ "user_code": "…" }` (used by the approval page) |
| `POST` | `/device-auth/deny` | Deny a pending sign-in, body `{ "user_code": "…" }` (used by the approval page) |

**1. Start.** The app sends the name the token should get. The user sees this name when they approve, so name the app and the device.

```http
POST /api/v1/device-auth
Content-Type: application/json

{ "name": "Meerkat for iPhone" }
```

```json
{
  "device_code": "pZ3s…43 characters…",
  "user_code": "BCDF-GHJK",
  "verification_uri": "https://crm.example.com/device",
  "verification_uri_complete": "https://crm.example.com/device?user_code=BCDF-GHJK",
  "expires_in": 600,
  "interval": 5
}
```

**2. Ask the user.** Open `verification_uri_complete` in the browser (or show it as a QR code), or show `verification_uri` and the `user_code` for the user to type. Show the `user_code` in the app either way: the approval page asks the user to compare it. The user signs in as usual, sees the token name, and approves or denies. Keep the `device_code` secret.

**3. Poll.** Every `interval` seconds, until `expires_in` has passed:

```http
POST /api/v1/device-auth/token
Content-Type: application/json

{ "device_code": "pZ3s…" }
```

After approval the answer is `200` with the token, exactly once:

```json
{ "id": 7, "name": "Meerkat for iPhone", "created_at": "2026-01-15T10:30:00Z", "token": "meerkat_…" }
```

Until then the answer is `400` in the usual [error format](#error-responses), with one of RFC 8628's codes in `error.code`:

| `error.code` | Meaning | What the app does |
|---|---|---|
| `authorization_pending` | The user has not decided yet | Keep polling |
| `slow_down` | Polled again before `interval` seconds had passed | Wait longer, keep polling |
| `access_denied` | The user denied the sign-in | Stop |
| `expired_token` | The request expired, its token was already fetched, or the `device_code` is unknown | Stop; start again if the user wants to |

Both endpoints are rate limited per IP address like login; a `429` means the same as `slow_down`. The verification URLs are built from `FRONTEND_URL`, so set it to the address users open in their browser.

### Admin

| Method | Path | Description |
|---|---|---|
| `GET` | `/admin/users` | List all users |
| `GET` | `/admin/users/:id` | Get a user |
| `PATCH` | `/admin/users/:id` | Update a user (e.g. set admin flag) |
| `DELETE` | `/admin/users/:id` | Delete a user |
| `GET` | `/admin/backups` | List the server's backups and the backup settings |
| `POST` | `/admin/backups` | Make a backup now |
| `GET` | `/admin/backups/:id/download` | Download a backup (`.tar.gz`) |
| `DELETE` | `/admin/backups/:id` | Delete a backup |

The backup routes refuse API tokens: a backup holds every user's data.

### Health

| Method | Path | Description |
|---|---|---|
| `GET` | `/health` | Health check (no auth, no versioning). Accessible directly (without prepending base URL). |
