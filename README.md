# Meerkat - a simple CRM for your personal life

<p align="center">
  <img src="docs/assets/meerkat-crm-logo.svg" alt="Meerkat CRM Logo" width="180" />
</p>

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Backend: Go](https://img.shields.io/badge/Backend-Go-00ADD8?logo=go)](https://go.dev/)
[![Frontend: React](https://img.shields.io/badge/Frontend-React-61DAFB?logo=react)](https://react.dev/)


## About the project
Meerkat CRM (Contact Relationship Management) is a self-hosted solution to keep track of your important contacts. As your digital rolodex it reminds you of birthdays, helps you to keep in mind dietary habits as well as names of spouses of contacts - and much more.

You can find the detailed documentation here: [docs.meerkat-crm.com](https://docs.meerkat-crm.com/)


> [!TIP]
>**[Click here to try the Demo!](https://demo.meerkat-crm.com/login?username=demo&password=test_12345)** (user: demo, password: test_12345)
>
> Demo instance will be started on demand, expect some seconds delay. Demo data is reset periodically. Photo upload is disabled.

<p align="center">
  <img src="docs/assets/screengrab.gif" alt="Meerkat CRM Demo" />
</p>

## Features
- Contact management
    - add and search contacts
    - group contacts by circles (e.g. friends, family, work), each with a colour and a description
    - store relationships of contacts (e.g. spouses, children)
    - employment history with current and past jobs
    - CardDAV server for two-way synchronization with your phone's contact list and CardDAV client to use with your own external server
    - Network graph to visualize your contacts and relationships
    - custom fields for anything the standard fields don't cover
    - life events (e.g. weddings, anniversaries) on the contact's timeline
- Notes and activities
    - social network style timeline for contacts
    - notes assigned to individual contacts
    - activities with one or multiple contacts
    - general notes (for e.g. journaling)
    - search across contacts, notes, activities and gifts from one search field
- Reminders
    - Keep in touch through reminders and get e-mail notifications (via SMTP or resend)
    - See upcoming birthdays
- Integrations
    - Import data (from CSV, VCF and Monica), export data to CSV and VCF
    - Connect external calendars (CalDAV/ICS) to import activities, and subscribe to your reminders and birthdays as a calendar feed
    - Connect to you immich instance to sync profile photos and birthdays and easily add photos to notes and activities
    - Webhooks to integrate with your own systems
    - SSO
    - built-in MCP server so your AI assistants can look up contacts and add notes, activities and reminders (off by default)
- Usability
    - Multiple languages (currently EN, DE, IT, ES, FR, ZH)
    - Light and dark mode


## Installation

### Docker (Recommended)

Meerkat CRM ships as a single all-in-one image (`ghcr.io/meerkatcrm/meerkat-crm`)
that bundles the frontend and backend into one container. The easiest way to run
it is with Docker Compose:

1. **Download the Docker Compose file:**
    ```sh
    curl -O https://raw.githubusercontent.com/meerkatcrm/meerkat-crm/main/docker-compose.yml
    curl -O https://raw.githubusercontent.com/meerkatcrm/meerkat-crm/main/.env.example
    ```

2. **Configure environment:**
    ```sh
    # Copy the environment template
    cp .env.example .env

    # Edit with your settings
    nano .env
    ```

3. **Start the container:**
    ```sh
    docker compose up -d
    ```

4. **Access the application:**
    Open http://localhost:7300 in your browser.

Prefer to skip Compose? You can run the image directly. 

```sh
docker run -d --name meerkat --restart unless-stopped \
  -p 7300:8080 \
  -e JWT_SECRET_KEY='<paste a secret here, changing it will invalidate logins>' \
  -e ENCRYPTION_KEY='<output of: openssl rand -base64 32; keep it with your backups>' \
  -v "$(pwd)/data:/app/data" \
  -v "$(pwd)/photos:/app/static/photos" \
  ghcr.io/meerkatcrm/meerkat-crm:latest
```

All other settings are optional, see [`.env.example`](.env.example) for e-mail notifications, CardDAV, SSO, backups and monitoring. Pass them with additional `-e` flags, or use `--env-file .env`.


## Community projects
- [Helm chart](https://github.com/stone/helm-charts) to deploy Meerkat CRM on Kubernetes, also listed on [Artifact Hub](https://artifacthub.io/packages/helm/stone/meerkat-crm)

These projects are maintained by their authors, not by the Meerkat CRM project, and are not official.


## Contributing

### Bugs and feature requests
Meerkat CRM is actively developed. You can [open an issue](https://github.com/meerkatcrm/meerkat-crm/issues/new/choose) to report a bug or request a new feature.

You can also participate and open up a pull request. 


### Development
To set up this repository for development, follow these steps:

1. **Clone the repository:**
    ```sh
    git clone https://github.com/meerkatcrm/meerkat-crm.git
    cd meerkat-crm
    ```

1. **Run the backend:**
Ensure you have [Go](https://golang.org/doc/install) installed. Then, set up your environment configuration:
   ```sh
    cd backend
    
    # Copy the example environment file and configure it with your settings
    # Set PROFILE_PHOTO_DIR in .env to an absolute path before starting.
    cp .env.example .env
    
    # Install dependencies and run
    go mod tidy
    source .env
    go run main.go
   ```
   The project uses an SQLite database for storage. Database migrations run automatically on startup.


1. **Run the frontend (in a second terminal):**
   ```sh
   cd frontend

   # sets REACT_APP_API_URL to the backend URL
   cp .env.example .env 

   yarn install
   yarn start
   
   # The app is then available at http://localhost:7300
   ```

You can find a more comprehensive overview for developers in the [developer README](README-developer.md).
Run make precommit before opening a pull request; it runs formatting, linting, type checks and unit tests. User-facing changes also need an entry in the [changelog](CHANGELOG.md). To run the whole app with test data and real integrations, see the dev stage (docs/development/dev-stage.md).

## Alternative software
Notable other personal CRM systems are
* [MonicaHQ](https://www.monicahq.com/) (open-source)
* [Dex](https://getdex.com/) (paid offering with social media integration)
* [Mesh](https://me.sh/) (paid offering with focus on automation)

