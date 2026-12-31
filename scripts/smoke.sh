#!/usr/bin/env bash
# Boots the real gateway image with PostgreSQL through compose.yaml and
# checks that it works from the outside. Everything is disposable: its own
# Compose project, volume, passwords and random loopback ports, so it never
# touches the local testbed.
#
#   scripts/smoke.sh                               # build the image, then test it
#   SMOKE_IMAGE_VERSION=ci scripts/smoke.sh        # test opencommerce-gateway:ci as is
set -euo pipefail
cd "$(dirname "$0")/.."

project="ocg-smoke-$$"
OCG_SECRETS_DIR="$(mktemp -d)" # mktemp makes it 0700
export OCG_SECRETS_DIR
export OCG_VERSION="${SMOKE_IMAGE_VERSION:-$project}"
export OCG_HTTP_PORT=0 OCG_POSTGRES_PORT=0 # 0 = any free port
for f in ocg_postgres_admin_password ocg_db_password; do
  openssl rand -hex 24 >"$OCG_SECRETS_DIR/$f"
  chmod 0644 "$OCG_SECRETS_DIR/$f" # the containers run as other users
done

compose() { docker compose --env-file /dev/null -p "$project" "$@"; }

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    compose ps -a || true
    compose logs --tail 50 || true
  fi
  compose down -v --timeout 20 >/dev/null 2>&1 || true
  if [ -z "${SMOKE_IMAGE_VERSION:-}" ]; then
    docker image rm "opencommerce-gateway:$OCG_VERSION" >/dev/null 2>&1 || true
  fi
  rm -rf "$OCG_SECRETS_DIR"
  exit "$status"
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

# expect PATH TEXT: GET must answer 2xx with a body containing TEXT.
expect() {
  local body
  body="$(curl -fsS --max-time 10 "$base$1")" || fail "GET $1"
  [[ "$body" == *"$2"* ]] || fail "GET $1 answered: $body"
  echo "ok: GET $1"
}

find_base() { base="http://$(compose port gateway 8080)"; }

if [ -n "${SMOKE_IMAGE_VERSION:-}" ]; then
  compose up -d --no-build --wait --wait-timeout 90
else
  compose up -d --build --wait --wait-timeout 90
fi
find_base
expect /healthz '"status":"ok"'
expect /readyz '"database":"up"'

# A second start must cope with a database that is already migrated.
compose restart gateway >/dev/null 2>&1
compose up -d --no-build --wait --wait-timeout 60 >/dev/null 2>&1 || fail "gateway did not come back after a restart"
find_base
expect /readyz '"database":"up"'

# SIGTERM must drain and exit cleanly, not be killed.
compose stop --timeout 20 gateway >/dev/null 2>&1
code="$(docker inspect -f '{{.State.ExitCode}}' "$(compose ps -aq gateway)")"
[ "$code" = 0 ] || fail "gateway exited with $code on SIGTERM"
echo "ok: clean shutdown"
echo "smoke test passed"
