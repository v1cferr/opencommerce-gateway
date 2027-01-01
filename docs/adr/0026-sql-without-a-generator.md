# ADR 0026: SQL is written by hand, without a generator

Status: Proposed (V1C-137). It would replace the sqlc point of
[ADR 0003](0003-postgresql-access.md) and its row in
[ADR 0007](0007-deferred-components.md).

## Context

ADR 0003 said that sqlc would be adopted with the first real queries. They came,
were written by hand with pgx, and nobody recorded why. sqlc is in the dev shell,
with no configuration and no generated code. Either the code or the record has
to change.

What there is in `internal/postgres`, on 2027-01-01:

- **15 statements** in two files, `offers.go` (5) and `monitor.go` (10), of 493
  lines together. Two of them only take a lock.
- **Most are short.** The long ones are where the care is: recording an offer is
  one statement of 17 lines that refreshes or adds a row, and claiming watches
  uses `FOR UPDATE SKIP LOCKED`.
- **Four statements return a whole watch,** of 26 columns, through one constant
  and one function, `scanWatch`. It matches columns by position, and ending a
  check passes 16 parameters by position.
- **Every statement runs against a real PostgreSQL** in the integration tests, in
  CI on each pull request. They cover 84% of the package, and what is left of
  these two files is the handling of errors. They also check what no generator
  can: two workers that claim at once, recordings that overlap, a limit under
  concurrency.

sqlc 1.31.1 was tried outside the repository on five of them, the two long ones
included. It understood all five, so it is not a question of whether it can.

## Decision

Stay with SQL written by hand and pgx. Do not adopt sqlc now.

- A new statement comes with an integration test that runs it and reads back
  what it wrote, with a different value in each column of the same type.
- Look at this again when one of these happens: a mistake in the order or the
  type of columns gets past the tests; the package passes about 40 statements;
  or a second person changes queries often.

## Alternatives considered

- **Adopt sqlc, as promised.** Its real gain is to check names and types of
  columns when the code is generated, without a database, and to match columns
  and fields by itself. That is the weak point of `scanWatch`. Against it, for 15
  statements:
  - The five of the trial became 472 lines of Go, close to the 493 that the whole
    of the two files has today.
  - It makes types of the database (`pgtype.Interval`, `pgtype.Int8`), and the
    code that turns them into money, durations and watches stays to be written.
    Types can be overridden, with more configuration.
  - Conditions that statements share, as `sameTarget`, would be repeated, since
    each statement is whole. Three that return the same watch got three
    equal types; asking for the whole row may avoid that.
  - CI would need one more step, to refuse generated code that is out of date.
- **Use sqlc only to check** (`sqlc vet` or `compile`), with no generated code. It
  needs the statements in files of their own, and checks less than the
  integration tests, which run them.
- **`pgx.CollectRows` with names instead of positions.** It is in pgx already and
  would remove the risk in `scanWatch`. It is a good next step if the first
  reason above is near, and needs no decision here.

## Consequences

- If accepted, sqlc leaves `flake.nix` and the text of
  [Development](../DEVELOPMENT.md) and [Architecture](../ARCHITECTURE.md). If
  refused, there is an issue to adopt it, and ADR 0003 stands.
- A wrong column name is found by the integration tests, which need a
  PostgreSQL, and not by the compiler. Who runs only `go test ./...` sees it
  first in CI.
- Order of columns and parameters stays a thing to review by eye, with tests
  behind it.
