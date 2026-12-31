# ADR 0004: Compose testbed, loopback by default, Nix dev shell

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

## Decision

- **Docker Compose** runs PostgreSQL and the gateway. Published ports bind
  to `127.0.0.1` only. The gateway container is read-only, drops all
  capabilities, runs as nonroot on distroless, and is probed by its own
  `healthcheck` subcommand, which accepts loopback URLs only.
- **Loopback by default**: the config refuses a non-loopback listen
  address unless `OCG_ALLOW_NON_LOOPBACK=true`. Compose sets that flag
  inside the container, because the container network is not the host
  network.
- **Secrets** are git-ignored files in `secrets/`, mounted as Compose
  secrets under `/run/secrets`. The gateway reads its password through
  `OCG_DATABASE_PASSWORD_FILE`, so no password appears in the container
  environment or in `docker inspect`. Environment-sourced Compose secrets
  were rejected because Compose cannot mount them into a read-only
  container.
- **`flake.nix`** pins every development tool through `flake.lock`. CI
  installs the same versions through pinned actions.

## Alternatives considered

- **Kubernetes or kind**: out of scope until multi-node deployment is a
  requirement.
- **Testcontainers in tests**: convenient, but it pulls a large dependency
  tree and needs Docker inside CI jobs. A plain `OCG_TEST_DATABASE_URL`
  works with Compose, CI service containers or any PostgreSQL.

## Consequences

- PostgreSQL traffic inside the Compose network is unencrypted
  (`sslmode=disable`). That is acceptable on a single host. Remote
  deployment needs TLS (V1C-146).
