#!/usr/bin/env bash
# Teaches the local gateway product pages that no list of a store has, such as
# those of products that are sold out. Each page is read once, now, and what it
# states is kept in the database, so the gateway needs one. Searches find the
# product from then on, those of remote agents too when they use that database.
#
#   scripts/remember.sh https://store.example/produto/123 [another page ...]
#
# OCG_URL is the local gateway (http://127.0.0.1:8080), and OCG_API_TOKEN_FILE
# the file with its token, if it has one. Run it again at any time: a page that
# is known is only read again.
set -euo pipefail

url="${OCG_URL:-http://127.0.0.1:8080}"
if [ $# -eq 0 ]; then
  echo "say which pages: scripts/remember.sh https://store.example/produto/123" >&2
  exit 2
fi
for tool in curl jq; do
  command -v "$tool" >/dev/null || { echo "needs $tool" >&2; exit 2; }
done

# The token goes through a pipe: arguments of a process can be seen by others.
call() { # method path [body]
  {
    printf 'silent\nshow-error\nmax-time = 40\nheader = "Content-Type: application/json"\n'
    if [ -n "${OCG_API_TOKEN_FILE:-}" ]; then
      printf 'header = "Authorization: Bearer %s"\n' "$(tr -d '\r\n' <"$OCG_API_TOKEN_FILE")"
    fi
  } | curl --config - --request "$1" ${3:+--data "$3"} --write-out '\n%{http_code}' "$url$2"
}

failed=0
for page in "$@"; do
  answer="$(call POST /v1/offers/verify "$(jq -cn --arg url "$page" '{url: $url}')")" || { failed=1; continue; }
  code="${answer##*$'\n'}" body="${answer%$'\n'*}"
  if [ "$code" != 200 ]; then
    echo "not read ($code): $page: $(jq -r '.error? // empty' <<<"$body" 2>/dev/null || true)" >&2
    failed=1
    continue
  fi
  id="$(jq -r '.offer.id' <<<"$body")"
  # Only what is in the database can be asked for by its id.
  kept="$(call GET "/v1/offers?id=$(jq -rn --arg id "$id" '$id | @uri')")" || kept=$'\n000'
  if [ "${kept##*$'\n'}" = 200 ]; then
    jq -r '.offer | "kept: \(.title.value // "no title"), \(.stock.value // "stock unknown"), \(.observed_at)"' <<<"$body"
  else
    echo "read, but not kept (no database, or the store does not allow it): $page" >&2
    failed=1
  fi
done
exit "$failed"
