#!/usr/bin/env bash
# Runs the E2E suite against a fresh stack of this checkout: builds the image, starts
# docker-compose.test.yml on free ports, runs Playwright and removes the stack again.
# Arguments go to Playwright:
#
#   make test-e2e
#   make test-e2e ARGS="search.spec.ts --repeat-each=20"
#
# The stack is named after the checkout's path, so two checkouts can run side by side.
# One run at a time per checkout: a second run removes the stack of the first.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
id="meerkat-e2e-$(printf '%s' "$root" | cksum | cut -d' ' -f1)"

free_ports() {
  node -e '
    const net = require("net");
    const servers = [1, 2].map(() => net.createServer().listen(0, "127.0.0.1"));
    Promise.all(servers.map((s) => new Promise((done) => s.on("listening", done)))).then(() => {
      console.log(servers.map((s) => s.address().port).join(" "));
      servers.forEach((s) => s.close());
    });'
}
read -r E2E_PORT E2E_MAILPIT_PORT < <(free_ports)
export E2E_PORT E2E_MAILPIT_PORT
export E2E_IMAGE="$id:latest"
export PLAYWRIGHT_BASE_URL="http://localhost:$E2E_PORT"
export MAILPIT_URL="http://localhost:$E2E_MAILPIT_PORT"

stack() { docker compose -p "$id" -f "$root/docker-compose.test.yml" "$@"; }

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    mkdir -p "$root/frontend/test-results"
    stack logs --no-color >"$root/frontend/test-results/stack.log" 2>&1 || true
    echo "The logs of the stack are in frontend/test-results/stack.log" >&2
  fi
  stack down -v --remove-orphans >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT

stack down -v --remove-orphans >/dev/null 2>&1 || true # left by a run that was killed
stack up -d --build --wait
cd "$root/frontend"
npx playwright test "$@"
