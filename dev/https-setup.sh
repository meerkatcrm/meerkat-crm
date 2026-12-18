#!/bin/sh
# Turns on HTTPS for the dev stage by adding STAGE_URL and COMPOSE_PROFILES to dev/.env.
# Leaves values that are already set. To turn HTTPS off again, delete both lines.
cd "$(dirname "$0")" || exit 1
[ -f .env ] || cp .env.example .env
# A last line without a newline would swallow the first line added below
[ -z "$(tail -c 1 .env)" ] || echo >> .env

# Lowercase: browsers send the Origin host in lowercase, and Meerkat compares it exactly
host=$( (scutil --get LocalHostName 2>/dev/null || hostname -s) | tr "[:upper:]" "[:lower:]")
grep -q '^STAGE_URL=' .env || echo "STAGE_URL=https://$host.local:7443" >> .env

if ! grep -q '^COMPOSE_PROFILES=' .env; then
    echo "COMPOSE_PROFILES=https" >> .env
elif ! grep -q '^COMPOSE_PROFILES=.*https' .env; then
    echo "dev/.env sets COMPOSE_PROFILES without https: add it there" >&2
    exit 1
fi
grep -E '^(STAGE_URL|COMPOSE_PROFILES)=' .env
