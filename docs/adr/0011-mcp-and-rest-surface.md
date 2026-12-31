# ADR 0011: MCP and REST surface

Status: Accepted (V1C-143)

## Context

External agents and applications need the gateway's search, comparison,
verification and shipping estimates. Agents speak MCP, applications speak
HTTP, and both read text that third parties wrote. The MVP must expose no
financial or state-changing capability.

## Decision

- **One service layer, thin adapters.** `internal/service` owns the use
  cases, their input limits and their error classes. REST (`/v1`) and MCP
  are adapters over it, so they cannot drift apart.
- **Five read-only tools:** `search_products`, `compare_offers`,
  `verify_offer`, `quote_shipping` and `get_offer`. Each is annotated read-only and
  non-destructive. Tools whose capability is not configured are not
  advertised at all.
- **`get_offer` reads stored observations.** Search and verify record
  what they return in `commerce.offer_observations`. A row is added only
  when an offer's prices, stock or URL change; seeing the same values
  again refreshes the latest row, so its age is the age of the last
  confirmation. `get_offer` returns the
  latest row, re-assessed for freshness, without contacting the source.
  Offer ids embed URLs, so REST takes the id as a query parameter
  (`GET /v1/offers?id=`). Recording never fails a read.
- **MCP through the official Go SDK**, over two transports:
  - stdio (`gateway mcp`): no port and no database, for local agents;
  - streamable HTTP at `/mcp`: stateless with JSON responses and a
    1 MiB body cap.
- **Web pages cannot use the local API.** `/v1` and `/mcp` refuse
  cross-origin browser requests, reads included, because a search spends
  the user's provider quota. Without a token they also answer only to
  `localhost`, IP addresses and `OCG_ALLOWED_HOSTS`, which stops DNS
  rebinding. `Origin` must pass the same test, because a reverse proxy may
  replace `Host` with a local address. That covers writes only, since
  browsers send no `Origin` when a page reads its own site: behind such a
  proxy the gateway needs the token. The gateway checks this itself: the SDK's protection looks
  for a loopback connection, and in a container there is none. POST
  bodies must be `application/json`, which a page cannot send elsewhere
  without permission. Browsers do not name the calling site on plain HTTP
  to a LAN address, so a gateway published on the network needs the token.
- **`cheapest` can be bought.** `compare_offers` orders every offer by
  trusted price but names as cheapest only one confirmed in stock.
- **Untrusted content stays data.**
  - Results are structured JSON, and each one carries a notice that
    offer text is third-party data.
  - Free text is stripped of control and format characters and bounded.
  - The server instructions restate the evidence rules.
  - Because every tool is read-only, injected text has no action to
    trigger.
- **Errors are classified once.** `service.Describe` maps errors to a
  status and a fixed message. Provider responses and internal details
  never reach clients.
- **Optional Bearer token** on `/v1` and `/mcp`, read from a file and
  compared in constant time. Health probes stay open. The gateway warns
  at startup when it listens beyond loopback without a token.
- **OpenAPI 3.1** documents REST and reuses the v1 commerce schema.
  Contract tests keep routes, references and responses in line with it.

## Alternatives considered

- **Stateful MCP sessions:** they enable server-to-client requests, which
  no tool needs, and add a session to protect.
- **Separate MCP and REST implementations:** faster to write, but two
  places for limits and error handling to diverge.
- **OAuth for MCP:** right for a hosted, multi-user gateway. That is not
  this deployment yet (V1C-145, V1C-146).

## Consequences

- Adding a capability means one service method plus two short adapters.
- A token becomes mandatory with the hosted deployment work (V1C-146).

## Amendment (2026-12-18): tools that change the gateway's own state

Monitoring (ADR 0013) adds `watch_product` and `unwatch`. They change only
the gateway's own watches: nothing is bought, reserved or sent to a third
party. Their annotations say so: neither is read-only, and `unwatch` is
destructive. Both are registered only when the gateway runs with its
database. The no-financial-tools rule and its test are unchanged.
