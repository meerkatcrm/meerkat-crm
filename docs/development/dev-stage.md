---
title: Dev stage
parent: Development
nav_order: 5
---

# Dev stage

A local stack that runs the image built from your checkout next to the services it integrates with. Use it to try a change the way users run it. It holds made-up data only.

| Service | Address | Login |
|---|---|---|
| Meerkat (all-in-one image) | <http://localhost:7400> | `dev` |
| Baikal (CardDAV and CalDAV) | <http://localhost:8800>, admin at `/admin/` | `dev`, admin user `admin` |
| Immich (photos and people) | <http://localhost:2283> | `dev@stage.test` |
| Mailpit (catches outgoing mail) | <http://localhost:8825> | none |

Every login uses the public test password `Stage-Only-Passw0rd!`. Ports are bound to `127.0.0.1`, so other devices cannot reach the stage until you [turn on HTTPS](#phones-on-your-network-https).

## Set up

You need Docker with Compose 2.17 or newer, `make`, and 10 GB of free disk space. Go, Node and Python are not needed.

```bash
make stage-doctor   # check this machine
make stage-up       # build and start; the first build takes several minutes
make stage-seed     # add test data and run a contact and an Immich sync
```

To change ports or the password, `cp dev/.env.example dev/.env` and edit it. A changed `STAGE_USER` or `STAGE_PASSWORD` needs `make stage-reset` first.

## Daily use

- After a code change: `make stage-up` rebuilds and restarts Meerkat. Migrations run on startup.
- `make stage-logs` follows all logs.
- `make stage-down` stops the stage and keeps its data; `make stage-reset` deletes it.

## Check that it works

`make stage-seed` ends with `seeded`. It can be run again at any time. Then:

1. Sign in to Meerkat. There are four contacts: two created in Meerkat (Mira, Milo) and two pulled from Baikal (Berta, Bruno).
2. Under Settings → Integrations, the CardDAV connection shows a successful sync and the calendar subscription is listed. Sync the calendar there to import its event.
3. Add a contact in Meerkat, sync again, and it appears in Baikal. `make stage-seed` also runs a contact sync.
4. Under Settings → Integrations, Immich shows a sync without an error. Mira, Milo and Bruno have the drawn face of the Immich person of their name; Milo got his birthday from Immich, and Mira's was written to Immich. Ida Immich matches no contact: link her by hand from a contact's page (the Immich button in its header).

## Addresses inside and outside the stage

Meerkat reaches Baikal by its service name. Enter these URLs in Meerkat's settings:

- Contacts: `http://baikal/dav.php/`
- Calendar: `http://baikal/dav.php/calendars/dev/default/`
- Immich: `http://immich:2283`, with an API key from Immich's Account Settings (permissions `person.read`, `person.update`, `asset.read` and `asset.view`)

A backend started natively with `go run main.go` uses `http://localhost:8800/dav.php/` and `http://localhost:2283` instead. Set `CARDDAV_ENABLED=true` in `backend/my_environment.env` if it should also serve CardDAV.

## Phones on your network (HTTPS)

Phones need HTTPS and a certificate they trust. `make stage-https` adds Caddy in front of Meerkat, with a certificate from Caddy's own CA:

```bash
make stage-https
```

It adds `STAGE_URL` (your computer's `.local` name, such as `https://my-mac.local:7443`) and `COMPOSE_PROFILES=https` to `dev/.env`, then starts the stage. `make stage-doctor` checks both.

- Ports 7443 and 7480 listen on your whole network, unlike the others. Anyone on it can sign in with the public password, so on a shared network set your own `STAGE_PASSWORD` in `dev/.env` first and run `make stage-reset`. The CA download on 7480 is plain HTTP: install it only on a network you trust.
- Meerkat now accepts sign-ins only at `STAGE_URL`, so use that address on your computer too: <http://localhost:7400> refuses them. To stop the browser warning there, open `dev/.caddy/caddy/pki/authorities/local/root.crt` and trust it (on macOS: Keychain Access, **Always Trust**).
- `.local` names only resolve on the same network. Guest networks that isolate devices block them; on Linux, `avahi-daemon` must be running.

### iPhone

1. In Safari, open `http://<your-mac>.local:7480` (the host from `STAGE_URL`) and allow the download.
2. **Settings → Profile Downloaded → Install.**
3. **Settings → General → About → Certificate Trust Settings**: turn on **Caddy Local Authority**.
4. **Settings → Apps → Contacts → Contacts Accounts → Add Account → Other → Add CardDAV Account** (iOS 17 and older: **Settings → Contacts → Accounts**):
   - Server: `<your-mac>.local:7443`
   - User name `dev`, and the stage password.
5. Under **Settings → Apps → Contacts → Default Account**, keep iCloud, so contacts you add on the phone do not land in the stage.

Contacts edited in Meerkat show up on the phone at its next refresh (pull down in the Contacts list).

Caddy's CA is kept in `dev/.caddy/`, which `make stage-reset` leaves alone, so phones keep trusting the stage. Delete the folder to start a new CA; then install it on the phones again and remove the old profile.

To turn HTTPS off, run `make stage-down`, delete the two lines from `dev/.env`, and run `make stage-up`.

## How it is built

- [dev/compose.yml](../../dev/compose.yml): services and defaults
- [dev/baikal/provision.php](../../dev/baikal/provision.php): creates Baikal's config, user, address book and calendar, replacing the web installer
- [dev/seed/seed.py](../../dev/seed/seed.py): test data and Meerkat's connections. Immich runs without its machine-learning container, so the seed uploads four drawn portraits and tags the faces itself
- [dev/caddy/Caddyfile](../../dev/caddy/Caddyfile): HTTPS, and the CA download on port 7480

The stage is separate from the E2E stack in `docker-compose.test.yml`. Never point the E2E suite at it.
