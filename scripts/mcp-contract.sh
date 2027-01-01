#!/usr/bin/env bash
# Compares the contracts of the MCP tools with those of the branch that a
# change goes into, and refuses what would break a client without a new major
# version. Usage: scripts/mcp-contract.sh [BASE], by default origin/main.
set -euo pipefail
cd "$(dirname "$0")/.."

base=$(git rev-parse --verify --quiet "${1:-origin/main}^{commit}") || {
  echo "no such commit: ${1:-origin/main}" >&2
  exit 2
}
tmp=$(mktemp -d)
trap 'rm -r "$tmp"' EXIT
go build -o "$tmp/mcpcontract" ./cmd/mcpcontract

git ls-tree -r --name-only "$base" api/mcp >"$tmp/files"
status=0
while read -r file; do
  [[ $file == *.json ]] || continue
  echo "== $file"
  if [[ ! -f $file ]]; then
    echo "the contract is gone: every client of it would break"
    status=1
    continue
  fi
  git show "$base:$file" >"$tmp/base.json"
  "$tmp/mcpcontract" diff "$tmp/base.json" "$file" || status=1
done <"$tmp/files"
grep -q '\.json$' "$tmp/files" || echo "the base branch has no contract yet: nothing to compare"
exit "$status"
