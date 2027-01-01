# The contract for MCP clients

What somebody who connects an MCP client to a gateway can rely on, and what
they have to provide: for a client on the same machine, or one that arrives
through a reverse proxy or a tunnel of their own. How an agent should use the
answers is in [Integrating agents and applications](INTEGRATIONS.md). Why it is
like this is in [ADR 0027](adr/0027-mcp-contract.md).

Contract version: **1.1** ([`api/mcp/gateway.json`](../api/mcp/gateway.json)).
The project is pre-alpha and has no release yet: pin a commit.

## Two servers

| Server           | For                              | Tools                       | Access                        | Contract                                      |
| ---------------- | -------------------------------- | --------------------------- | ----------------------------- | --------------------------------------------- |
| `gateway`        | Your own agents, on this machine | All, with watches and a CEP | One token for everything      | [`gateway.json`](../api/mcp/gateway.json) 1.1 |
| `gateway remote` | **Agents on other machines**     | Seven, which only read      | A token and limits per client | [`remote.json`](../api/mcp/remote.json) 1.1   |

Through a tunnel or a portal, use `gateway remote`. Its address, settings, tools,
access and limits are in [Agents on other machines](REMOTE-MCP.md). What this page
says of transport, proxies, versions, checks and upgrades holds for both. Where it
gives an address, a token, a limit or a list of tools, it means `gateway`.

`gateway remote` also takes less of the protocol: a batch of JSON-RPC is refused
with 400, and a method that the tools do not need, such as `subscriptions/listen`,
with 404. So it has no streams, and it does not announce `listChanged`. A call that
it refuses counts for the limits of the client.

## At a glance

| What           | Value                                                                                                 |
| -------------- | ----------------------------------------------------------------------------------------------------- |
| Address        | `127.0.0.1:8080`. Without Compose, `OCG_HTTP_ADDR`; with it, `OCG_HTTP_PORT` is the port on the host  |
| Endpoint       | `POST /mcp`                                                                                           |
| Transport      | Streamable HTTP, without sessions, answers as JSON. stdio with `gateway mcp`. Not the old HTTP+SSE    |
| MCP versions   | `2024-11-05`, `2025-03-26`, `2025-06-18`, `2025-11-25` and `2026-07-28`                               |
| Authentication | `Authorization: Bearer <token>`, one token for the whole gateway, from `OCG_API_TOKEN_FILE`. No OAuth |
| Health         | `GET /healthz` and `GET /readyz`, without a token                                                     |
| TLS            | None. It ends at the proxy                                                                            |
| Side effects   | Two tools change the gateway's own watches. None buys, reserves, pays or writes to a third party      |

## Transport

- Send `Content-Type: application/json` and an `Accept` with **both**
  `application/json` and `text/event-stream`. Without both the answer is 400.
- Each request stands alone. There is no `Mcp-Session-Id`, so requests may go to
  different instances, and a restart loses no client.
- `GET` and `DELETE` on `/mcp` answer 405, as the specification allows.
- Answers are whole JSON documents, which a proxy may hold back or compress. The
  one exception is `subscriptions/listen` of version `2026-07-28`: a stream that
  ends after 30 seconds.
- The tools do not change while a gateway runs, although it announces
  `listChanged`. After an upgrade a client has to ask for them again.
- From version `2026-07-28` on, the headers `Mcp-Method` and, for a call,
  `Mcp-Name` are mandatory. Without them the answer is 400.

## Authentication

Put at least 32 random characters in a file and name it in `OCG_API_TOKEN_FILE`:

```sh
mkdir -p -m 700 secrets
(umask 022; openssl rand -hex 32 > secrets/api_token)
```

The folder keeps others out. The file itself has to be readable by all, because
the gateway in the container is another user: with mode 600 it does not start.

`/mcp` and `/v1` then answer 401 without it. The token says that a request is
allowed, not who sent it: whoever has it can use every tool. To change it, write
the new one to the file and restart.

Without a token the gateway answers to `localhost`, IP addresses and the names
in `OCG_ALLOWED_HOSTS`, and to others 403. **That protects from pages in a
browser, and not from a network.** Behind a proxy that replaces `Host` with the
address of the gateway, every request looks local. So:

> Behind any proxy or tunnel, set the token.

A client that only knows OAuth needs a proxy that signs the person in and adds
the token to what it passes on.

## Tools

A gateway offers only the tools that are configured, so a list shorter than this
one is not an error.

| Tool                 | Effect          | Asks third parties | Takes a CEP | Offered when                        |
| -------------------- | --------------- | ------------------ | ----------- | ----------------------------------- |
| `compare_offers`     | Reads           | Yes                | Yes         | Always                              |
| `get_offer`          | Reads           | No                 | No          | With the database                   |
| `list_alerts`        | Reads           | No                 | No          | With the database                   |
| `list_watches`       | Reads           | No                 | No          | With the database                   |
| `plan_basket`        | Reads           | Yes                | Yes         | Always                              |
| `price_history`      | Reads           | No                 | No          | With the database                   |
| `quote_shipping`     | Reads           | Yes                | Yes         | `OCG_MELHORENVIO_TOKEN_FILE` is set |
| `recommend_products` | Reads           | Yes                | Yes         | Always                              |
| `search_products`    | Reads           | Yes                | Yes         | Always                              |
| `unwatch`            | Changes watches | No                 | No          | With the database                   |
| `verify_offer`       | Reads           | Yes                | Yes         | `OCG_EGRESS_ALLOWED_DOMAINS` is set |
| `watch_product`      | Changes watches | Yes                | Yes         | With the database                   |

- "Reads" is `readOnlyHint: true`. `unwatch` is also `destructiveHint: true`.
  Hints are for the client: the gateway lets whoever has the token use all.
- Searches and re-read pages leave what they saw of public offers in the
  database, without the question. If a CEP was given and the store stated the
  delivery, its first five digits are kept with the cost.
- Some tools only read, and what they show is personal. `list_watches` and
  `list_alerts` have what somebody wants to buy, and for how much.
  `price_history` has the regions that were asked about, as `13560-***`. Leave
  these three, and the two that change watches, out of the list of a client that
  is not yours.
- Allow tools by name, and not by pattern, so that a new one waits for you.

## Health checks

| Request        | Good                                             | Bad                                | Use it for            |
| -------------- | ------------------------------------------------ | ---------------------------------- | --------------------- |
| `GET /healthz` | 200 `{"status":"ok"}`                            | No answer                          | Is the process alive? |
| `GET /readyz`  | 200 `{"status":"ok","checks":{"database":"up"}}` | 503 `{"status":"unavailable",...}` | May it get requests?  |

`gateway healthcheck` asks the second one from inside the container. Neither says
whether a store or a provider answers: that is in `sources` of each result. For a
check from end to end, with the token, use
[`mcpcontract check`](#compatibility-checks).

## Limits

| What                          | Limit                                    | Beyond it                               |
| ----------------------------- | ---------------------------------------- | --------------------------------------- |
| Body of a request             | 1 MiB                                    | 413                                     |
| Headers                       | 16 KiB, and about 4 KiB of tolerance     | 431                                     |
| Work for a request            | 30 seconds                               | The work is ended                       |
| Time to send a request        | 5 seconds for the headers, 15 for all    | The connection is closed                |
| A connection without requests | 60 seconds                               | It is closed                            |
| Pages of one store            | 5 in a row, then one every 5 seconds     | Tool error that says 429                |
| `plan_basket`                 | 14 things, 25 seconds                    | Tool error, or the rest in `incomplete` |
| `watch_product`               | `OCG_MAX_WATCHES` at the same time (100) | Tool error                              |
| Requests of one client        | **None**                                 | Limit them in the proxy                 |

Give a proxy a timeout of at least 40 seconds. The list of tools with every
schema is about 115 KB, which matters to a client that puts all of it in front
of a model.

A tool that fails answers with HTTP 200, `isError: true` and a text such as
`error 429: ...`. The numbers are those of the
[REST API](INTEGRATIONS.md#rest). Arguments that the schema refuses have a text
without a number. A notification is answered with 202. An HTTP status of 400 or
more is about the request itself, and not about the tool.

## Behind a reverse proxy or a tunnel

What the proxy has to do:

- end TLS, and pass `POST` on to `/mcp`. A path prefix is fine if it is taken
  off first;
- pass `Content-Type`, `Accept` and every header that starts with `Mcp-` on, and
  `Authorization` too, or put the token of the gateway there itself;
- say who may come in. The gateway only knows one token;
- limit the requests of each client, which `gateway` does not and `gateway remote`
  does;
- publish `/mcp` and nothing else. `/v1` takes the same token, and `/readyz` says
  whether the database is up.

`Host` may be kept or replaced. `X-Forwarded-*` headers are ignored. Requests
that a browser makes for a page of another site are refused with 403, whatever
the token, and there is no CORS: connect from a program or a server.

A tunnel that runs in a container does not reach the loopback of the host. Give it
a network that it shares with the gateway and not with PostgreSQL, in a
`compose.override.yaml` beside `compose.yaml`:

```yaml
services:
  gateway:
    networks: [default, edge]
networks:
  edge:
    name: ocg-edge
```

The tunnel joins `ocg-edge` and uses `http://gateway:8080/mcp`. No port is opened.

This is tested: see `internal/httpapi/proxy_test.go` for a public name with TLS,
`Host` kept and replaced, a prefix, a proxy that adds the token, and two
instances. On 2027-01-01 a gateway with PostgreSQL also passed
`mcpcontract check` behind Caddy 2.11.9 with TLS and HTTP/2, and another
container in `ocg-edge` reached `http://gateway:8080/mcp` and not PostgreSQL. No service of a
tunnel, and no client other than the official Go SDK, was tried for this document.

## Settings for production

The least that a gateway needs to be used through a proxy, in `.env` for Compose:

```sh
OCG_VERSION=<the commit that you run>
OCG_API_TOKEN_FILE=./secrets/api_token
# Read the terms of each store first.
OCG_EGRESS_ALLOWED_DOMAINS=<stores>
OCG_DISCOVERY_STORES=<hosts of these stores>
```

The rest is set by `compose.yaml`: PostgreSQL, the port on loopback only, a
container that does not run as root and cannot write outside its volume, a
restart when it stops, and the health check. The database passwords and all
settings are in [Development](DEVELOPMENT.md).

- Without `OCG_API_TOKEN_FILE` nothing stops who reaches the port.
- Without stores or a provider every search is empty, and that is no error.
- Keep the PostgreSQL volume: watches and price history are there.

**Not there yet:** signed images
([#54](https://github.com/v1cferr/opencommerce-gateway/issues/54)), and a service
for `gateway remote` in `compose.yaml`. It runs as a program or with the NixOS
module.

## Versions and promises

The contract has every tool with its input, its output and its hints, one field
in each line. Descriptions are not in it: they may get better at any time.

| Change                                                                           | Version   |
| -------------------------------------------------------------------------------- | --------- |
| A tool is renamed or removed                                                     | Major     |
| An input is removed, becomes mandatory or accepts less                           | Major     |
| A field of an answer is removed, may now be missing or null, or has another type | Major     |
| A tool stops being read-only, starts to destroy or starts to ask third parties   | Major     |
| A new tool, a new optional input, a new field in an answer                       | Minor     |
| A description, or a better answer in the same form                               | No change |

- **A tool gets a new name by having both for a while.** The new one comes in a
  minor version and the description of the old one says what to use. The old one
  goes in the next major version, and not earlier.
- A new field in an answer is a minor change. Read the schemas again after an
  upgrade: they refuse fields that they do not list.
- A test fails when the tools are not what the file says. CI compares the file
  with the one of the branch that a change goes into, and refuses an
  incompatible change without a new major version.
- What no schema says, the check does not see: that a `limit` goes up to 100, or
  what a text means.

To change the contract: run
`go test ./internal/mcpserver -run TestToolsAreTheContract -update`, change
`version` in the file as the table says, and run `scripts/mcp-contract.sh`.

## Compatibility checks

`mcpcontract` lists the tools of a running gateway and compares them with the
contract. It calls none of them, so it costs nothing and changes nothing.

```sh
go build -o bin/mcpcontract ./cmd/mcpcontract
(umask 077 && printf 'Authorization: Bearer %s\n' "$(cat secrets/api_token)" > secrets/mcp_headers)

bin/mcpcontract check -endpoint http://127.0.0.1:8080/mcp -headers-file secrets/mcp_headers \
  -need search_products,recommend_products,verify_offer
```

For `gateway remote`, add `-contract api/mcp/remote.json`, its address and the token
of a client. A client with fewer tools sees the others as not offered.

`-need` is the list of tools that your client is allowed to use. The headers file
may have more lines, for a proxy that asks for its own. They are never sent to
another address, even if the proxy redirects to a page to sign in.

| Ends with | Meaning                                                                          |
| --------- | -------------------------------------------------------------------------------- |
| 0         | Every tool that you need is there, and the others are as promised or not offered |
| 1         | A client could break: a needed tool is missing, or one is not what it was        |
| 2         | It could not tell: no connection, no access, or a wrong file                     |

## How to upgrade

1. See what changes, before anything runs. It ends with 1 if the new version is
   not honest about an incompatible change, and prints each one in any case:

   ```sh
   git fetch origin
   git show origin/main:api/mcp/gateway.json > /tmp/next.json   # or remote.json
   bin/mcpcontract diff api/mcp/gateway.json /tmp/next.json
   ```

   A line with `INCOMPATIBLE` about a tool that you use means: change the client
   or its list first.
2. Keep a copy of the database. Migrations run at the start, and there is no way
   back without it. It has the whole CEP of each delivered watch: keep it in
   `secrets/`, which Git ignores, or outside the repository.

   ```sh
   (umask 077; docker compose exec -T postgres pg_dump -U ocg_admin -Fc opencommerce > secrets/backup.dump)
   ```

3. Check out the new commit, set `OCG_VERSION` to it, and run
   `docker compose up -d --build --wait`.
4. Build `mcpcontract` again and run `check` with `-need`, first on
   `127.0.0.1` and then on the public address.
5. Restart the clients, or have them ask for the tools again.

To go back, check out the commit from before with its `OCG_VERSION`. If a
migration ran in between, the old gateway needs the old database. This **deletes
the database** and makes it again from the copy. What was seen since is lost:

```sh
docker compose stop gateway
docker compose exec -T postgres pg_restore -U ocg_admin --clean --if-exists --create -d postgres < secrets/backup.dump
docker compose up -d --build --wait
```

Leave out none of the options: without `--create` a table of the newer version
stays behind, and the next upgrade fails.

Tried on 2027-01-01 with Compose and one watch: from `main` at 4202dfc (schema 5)
to this version (schema 7), back with the copy, and up again.
