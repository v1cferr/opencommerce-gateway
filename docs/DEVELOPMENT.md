# Development

How to run and test the gateway. How work is planned and followed is in
[Project management](PROJECT-MANAGEMENT.md).

## Prerequisites

- Docker with Compose v2.
- Either Nix with flakes (recommended: `nix develop` provides Go 1.27,
  golangci-lint, goose, sqlc, govulncheck, gitleaks, syft, markdownlint
  and psql at pinned versions) or the same tools installed by hand at the
  versions in `flake.lock` and `.github/workflows/ci.yml`.

## Run the local testbed

```sh
# One-time: generate the two database passwords (git-ignored).
mkdir -p -m 700 secrets
for f in ocg_postgres_admin_password ocg_db_password; do
  [ -s "secrets/$f" ] || (umask 022; openssl rand -hex 24 > "secrets/$f")
done

docker compose up -d --build --wait
curl -s http://127.0.0.1:8080/healthz   # {"status":"ok"}
curl -s http://127.0.0.1:8080/readyz    # {"status":"ok","checks":{"database":"up"}}
docker compose logs -f gateway
docker compose down          # keep data
docker compose down -v       # also delete the database volume
```

Both passwords reach the containers as files under `/run/secrets`, never as
environment variables, so `docker inspect` does not show them. The folder is
`0700`; the files are world-readable inside it because the PostgreSQL and
gateway containers run as different non-root users. `cp .env.example .env`
is optional: it changes ports and log level, and enables optional providers. The init script that
creates the `ocg_app` role runs only on an empty volume: after changing
`secrets/ocg_db_password`, run `docker compose down -v`.

## Run the gateway outside Docker

```sh
docker compose up -d --wait postgres
export OCG_DATABASE_URL="postgres://ocg_app@127.0.0.1:55432/opencommerce?sslmode=disable"
export OCG_DATABASE_PASSWORD_FILE="$PWD/secrets/ocg_db_password"
nix develop -c go run ./cmd/gateway
```

## Configuration

| Variable                     | Default          | Notes                                                                                                  |
| ---------------------------- | ---------------- | ------------------------------------------------------------------------------------------------------ |
| `OCG_DATABASE_URL`           | (required)       | `postgres://` URL; never logged                                                                        |
| `OCG_DATABASE_PASSWORD_FILE` | (unset)          | File holding the DB password; overrides the URL's password. Compose uses it                            |
| `OCG_HTTP_ADDR`              | `127.0.0.1:8080` | Must be loopback unless `OCG_ALLOW_NON_LOOPBACK=true`                                                  |
| `OCG_ALLOW_NON_LOOPBACK`     | `false`          | Deliberate exposure; set `OCG_API_TOKEN_FILE` too, or anyone who reaches the port can use it           |
| `OCG_MIGRATE_ON_START`       | `true`           | Applies embedded migrations at startup                                                                 |
| `OCG_LOMADEE_API_KEY_FILE`   | unset            | File with a Lomadee affiliate API key; enables the Lomadee provider                                    |
| `OCG_EGRESS_ALLOWED_DOMAINS` | unset            | Comma-separated domains `verify_offer` may read (subdomains included); unset disables it               |
| `OCG_STORES`                 | unset            | Stores of the [catalog](STORES.md) to search, by name; each adds its domain and its host to these two  |
| `OCG_DISCOVERY_STORES`       | unset            | Hosts whose sitemap is read to find products; each must be in the allowed domains                      |
| `OCG_DISCOVERY_DIR`          | unset            | Folder for the lists of pages; required with the stores                                                |
| `OCG_MELHORENVIO_TOKEN_FILE` | unset            | File with a Melhor Envio token; enables `quote_shipping`                                               |
| `OCG_MELHORENVIO_USER_AGENT` | unset            | Required with the token: application name and contact e-mail                                           |
| `OCG_MELHORENVIO_SANDBOX`    | `true`           | Use the sandbox API; set `false` for production                                                        |
| `OCG_API_TOKEN_FILE`         | unset            | Bearer token (32+ characters) required on `/v1` and `/mcp`                                             |
| `OCG_ALLOWED_HOSTS`          | unset            | Comma-separated host names that clients may use without a token, besides `localhost` and IP addresses  |
| `OCG_WATCH_INTERVAL`         | `6h`             | Base interval between checks of a watch (15m to 7 days); it adapts between this and 8x                 |
| `OCG_MAX_WATCHES`            | `100`            | Cap on active watches                                                                                  |
| `OCG_OBSERVATION_RETENTION`  | `4320h`          | Offer observations older than this are purged daily, except each offer's latest                        |
| `OCG_COUNTRY`                | `BR`             | Market for searches; only `BR` for now                                                                 |
| `OCG_LOCALE`                 | `pt-BR`          | `pt-BR` or `en-US`                                                                                     |
| `OCG_LOG_LEVEL`              | `info`           | `debug`, `info`, `warn`, `error`                                                                       |
| `OCG_SHUTDOWN_TIMEOUT`       | `15s`            | Drain time on SIGTERM, at most `5m`                                                                    |
| `OCG_INFERENCE_MODE`         | `mock`           | Only `mock` is accepted; `commercebench` has its own switch ([ADR 0020](adr/0020-inference-budget.md)) |
| `OCG_PAYMENTS_ENABLED`       | `false`          | `true` is refused                                                                                      |

`gateway remote` has settings of its own: see [Agents on other machines](REMOTE-MCP.md#start-it).

Compose keeps the lists in its `discovery` volume. Anywhere else,
`OCG_DISCOVERY_DIR` is required with `OCG_STORES` or `OCG_DISCOVERY_STORES`. The first list of a large store takes
minutes; until then that store answers `error`.

## Tests and checks

```sh
nix develop                                   # enter the pinned toolchain
go test -race ./...                           # unit tests
PGPASSWORD="$(cat secrets/ocg_db_password)" OCG_TEST_DATABASE_URL="postgres://ocg_app@127.0.0.1:55432/opencommerce?sslmode=disable" \
  go test -race -count=1 -tags integration ./...   # needs the Compose database
golangci-lint run --build-tags=integration ./...
govulncheck ./...
gitleaks git .
markdownlint-cli2 "**/*.md"
```

Integration tests take turns on the database. Stop the gateway first
(`docker compose stop gateway`) if it uses the same one: its scheduler would
run the watches that the tests create.

CI runs these checks and a few more on every pull request; see
[Continuous integration](CI.md).

## How late checks run

A measurement, not a promise. One test runs the scheduler by the clock on the
wall, against PostgreSQL and simulated stores. It is skipped unless
`OCG_MEASURE_LAG` says for how long, and it fails for no lag, however long:

```sh
docker run -d --rm --name ocg-lag -e POSTGRES_USER=ocg_ci -e POSTGRES_HOST_AUTH_METHOD=trust -e POSTGRES_DB=ocg_test \
  -p 127.0.0.1:55433:5432 --tmpfs /var/lib/postgresql/data postgres:17.12-alpine
until docker exec ocg-lag pg_isready -q -h 127.0.0.1 -U ocg_ci -d ocg_test; do sleep 1; done
OCG_MEASURE_LAG=60s OCG_TEST_DATABASE_URL="postgres://ocg_ci@127.0.0.1:55433/ocg_test?sslmode=disable" \
  go test -count=1 -tags integration -run TestMeasureLag -v ./internal/postgres
docker stop ocg-lag
```

Two runs of 60 s on 2027-01-01 differed by less than 0.1 s, in all but the
middle of the second row. This is the first:

| Checks                         | Number | Lag p50 | Lag p95 | Longest lag |
| ------------------------------ | ------ | ------- | ------- | ----------- |
| The first of each, all at once | 100    | 2.55 s  | 4.86 s  | 5.12 s      |
| The others, as they became due | 277    | 0.59 s  | 0.95 s  | 1.53 s      |

- **Conditions:** 100 watches (the default cap), a tick of 1 s, 20 checks a
  tick, intervals of 10 to 80 s, and stores that answer in 50 ms, where one
  check in three finds another price. Go 1.27.5, PostgreSQL 17.12 in memory in
  a container, and an Intel i5-11400 that was also busy with other work (a load
  of 6 to 7 on 12 threads).
- **Limits:** the gateway ticks once a minute, not once a second, so its lag is
  longer. By arithmetic, and not measured: 100 watches that are due together
  need 5 ticks, so the last ones start 4 to 5 minutes late. Checks run one
  after the other, so slow stores add to it, and so do the 30 s between two
  pages of one host and the limits of providers, which are not in this
  measurement. Nor are a database on a disk, or on another machine.
- **In a running gateway,** `max_lag` in the log line `monitor tick` has the
  longest of each tick.

## Benchmark

```sh
go run -buildvcs=true ./cmd/commercebench run      # every ready case in invented stores, offline, also part of the tests
```

Runs with real stores are described in
[CommerceBench-BR](research/COMMERCEBENCH-BR.md). They are never part of CI.

One test calls the Anthropic API for real, for at most US$ 0.01. It is skipped
unless all of this is set:

```sh
OCG_ANTHROPIC_API_KEY_FILE="$PWD/secrets/anthropic_api_key" OCG_INFERENCE_LEDGER=/full/path/to/ledger.jsonl \
OCG_INFERENCE_LIVE_TEST="yes, spend up to 0.01 dollars" go test -run TestLive -v ./internal/inference/anthropic
```

## Migrations

Add `internal/postgres/migrations/NNNNN_name.sql` with `-- +goose Up` and
`-- +goose Down` sections. The gateway embeds and applies migrations at
startup.

There is no command to go back. Make a backup before an upgrade
(`pg_dump -Fc`). A gateway from before delivered watches (schema 3) cannot
create watches in a newer schema: restore the backup, or run
`goose down-to 3` with these files, before starting it. Going down stops the
watches that the old schema cannot hold, such as those by delivered price.
