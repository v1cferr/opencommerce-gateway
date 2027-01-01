# ADR 0013: Price monitoring

Status: Accepted (V1C-144)

## Context

People want to be told when a product gets cheaper or comes back in
stock. That needs jobs that survive restarts, deduplicated alerts,
politeness towards third-party sites and a clear signal when data is
old. The roadmap names Temporal as an option once it is justified.

## Decision

- **Jobs live in PostgreSQL.**
  - A watch is a row in `commerce.watches`.
  - Workers claim due watches with `FOR UPDATE SKIP LOCKED` and a lease.
  - A worker that dies leaves a lease that expires, and the next process
    resumes the job. Concurrent workers never share a watch.
  - Each watch is claimed right before its check, and an outcome is stored
    only under the lease it was claimed with.
  - The outcome of a check and its alerts are written in one transaction.
- **Two kinds of watch:**
  - `page` re-reads one product page through the verifier (allowlist and
    robots.txt apply);
  - `query` follows the pick of `recommend_products`.
- **Alerts on confirmed values only:**
  - `price_drop`, `below_target` (crossing the target) and
    `back_in_stock`;
  - an unconfirmed value never raises an alert and never erases the last
    confirmed state;
  - price alerts wait while the offer is out of stock. When it is back, its
    price is compared with the last one it could be bought at, and the
    target is judged again;
  - a query watch is out of stock when every source answered and every
    matching offer is confirmed as sold out. One that is not sure is enough
    for it not to be;
  - a page that now leads to another address or GTIN fails its check: the
    price of another product is not news about this one;
  - a unique dedup key (watch, kind, offer, price, observation time)
    makes each change alert once.
- **Adaptive, polite scheduling:**
  - a change resets the interval to the base (`OCG_WATCH_INTERVAL`,
    default 6 h, at least 15 min);
  - no change doubles it, up to 8 times the base;
  - failures back off exponentially, up to 24 h;
  - two page checks on the same host are at least 30 s apart;
  - a query watch that meets a provider's rate limit, or its pause after
    failures, waits about a minute with the other query watches, which is not a
    failure;
  - due watches run in the order of their last check, so a crowded host
    starves neither its own watches nor other hosts;
  - active watches are capped (`OCG_MAX_WATCHES`, default 100).
- **Freshness is measured, not promised.**
  - Each tick logs how late checks ran (`max_lag`).
    [Development](../DEVELOPMENT.md#how-late-checks-run) has a measurement.
  - Watches expose `last_success_at`, `last_confirmed_at` and a `stale`
    flag. A check can succeed and confirm nothing, so `stale` counts from
    the last confirmed price or sold-out state: more than twice the current
    interval ago.
  - Price history points are re-assessed for freshness when they are read.
- **History and retention.**
  - `offer_observations` is the history: a row is written only on change,
    and says when its values were first and last seen.
  - `delivery_observations` does the same for the delivery cost that a shop
    states, by destination ([ADR 0016](0016-delivered-price.md)). It is apart,
    or a search for another place, or for none, would look like a change.
  - Rows last seen longer ago than `OCG_OBSERVATION_RETENTION` (default 180
    days) are purged daily, except each offer's latest row. Deliveries have
    no such exception.
- **Alerts are pulled, not pushed.** `list_alerts` pages by id. Webhooks
  would send data to arbitrary URLs, which is an SSRF and exfiltration
  surface, so they wait for a concrete need.
- **Agents may create and stop watches.** These are the first tools that
  change state, and only the gateway's own:
  - `watch_product` is idempotent and non-destructive. Watching again with
    another target price replaces the old one;
  - `unwatch` is marked destructive;
  - descriptions tell agents to act only when the user asks;
  - the cap bounds what injected text could cause.

## Alternatives considered

- **Temporal:** durable workflows, retries and history out of the box.
  But it is a cluster to run and to secure, for jobs that a single table
  with leases already makes durable. Reconsider if workflows grow
  multi-step or the job count outgrows one database.
- **An in-process timer per watch:** simpler, but lost on restart and
  duplicated by replicas.
- **Push alerts (webhooks, e-mail):** deferred; see above.

## Consequences

- One more background loop in the gateway. Shutdown waits for it, and a
  check cut short is retried after the lease.
- With no provider configured, query watches fail and back off, and
  `list_watches` shows the failures.
