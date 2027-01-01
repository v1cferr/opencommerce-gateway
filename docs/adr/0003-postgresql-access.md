# ADR 0003: PostgreSQL 17 with pgx, embedded goose migrations, sqlc

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.
[ADR 0026](0026-sql-without-a-generator.md) proposes to replace the point about
sqlc.

## Context

PostgreSQL is the source of truth for offers, observations and evidence.
Money must be exact and schema changes reviewable.

## Decision

- PostgreSQL 17 (17.12 at the time of writing) and `jackc/pgx/v5` (MIT)
  as the driver and pool.
- Migrations: `pressly/goose/v3` (MIT) with SQL files embedded in the
  binary through `embed.FS`, applied at startup by default
  (`OCG_MIGRATE_ON_START`). A release therefore carries its own schema.
- sqlc (MIT) generates typed query code from SQL. It is in the dev shell
  and is adopted with the first real queries (V1C-138). Generating code
  for a placeholder query now would only add noise.
- The gateway connects as `ocg_app`, a role with no superuser, createdb or
  createrole rights.

## Alternatives considered

- **golang-migrate**: comparable, but goose's Provider API takes an
  `fs.FS` and an `*sql.DB` built from the pgx pool with no global state.
- **tern** (by pgx's author): pgx-native, but it has a smaller ecosystem
  and less documentation for embedded use.
- **An ORM (GORM, ent)**: it hides the SQL that money and evidence queries
  need to keep explicit.

## Consequences

- Migrating at startup suits a single instance. With several replicas,
  migrations should move to a separate job, which goose's CLI already
  supports.
