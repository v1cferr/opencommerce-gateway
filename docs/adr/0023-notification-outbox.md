# ADR 0023: Notifications leave through an outbox

Status: Proposed (V1C-136).

## Context

Alerts are in the database, and whoever wants them has to ask
([ADR 0013](0013-price-monitoring.md)). A low price is useful on the day it
appears. Sending a message can fail after the alert was stored, and a crash can
come between sending it and writing that it was sent.

An alert is also personal. It says what somebody wants to buy, and a watch with
delivery knows their CEP.

## Decision

- **A table, `alert_deliveries`, is the outbox.** It has one row for each alert
  and channel, unique, written in the transaction that stores the alert. An
  alert that exists is never one that nobody will send.
- **Workers take rows as they take watches:** with a lease and `SKIP LOCKED`.
  A failure waits longer each time. After some days the row is given up, and
  stays there to be seen.
- **At least once, with the same number.** Nobody can promise "exactly once"
  over a network. Each row has one identifier for all its attempts, so the
  receiver can drop what it has seen.
- **Destinations come only from the configuration of the operator.** No tool of
  MCP or REST adds, changes or shows one. Otherwise a hostile page or a
  confused agent could send data to a place of its choice.
- **The egress client sends,** without following redirects. Private addresses
  stay blocked, except the one that the operator writes down for a server at
  home.
- **What is sent is little:** the kind of alert, the price, what it includes,
  the time, and the address of the offer. Never the query, the CEP, a token,
  or text written by a store as if it were ours.
- **ntfy first,** on a server of the operator. The public one works too, but
  anybody who knows the name of the topic reads it. Messages open the page of
  the store; they have no buttons that do something.
- **Then webhooks,** signed as
  [Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md)
  says, in its version `v1`: HMAC-SHA256 over number, time and body. A redirect
  is a failure, and the answer 410 turns the destination off.
- **Off by default.** Without a channel in the configuration no row is written.

## Alternatives considered

- **Sending when the alert is raised:** loses it in a crash, or repeats it
  without a number to tell.
- **A message broker:** one more service, for a few messages a day
  ([ADR 0007](0007-deferred-components.md)).
- **Letting a client choose the destination:** convenient, and a way out for
  data.
- **E-mail:** needs an account to send from, and is slower to be seen. It can
  be another channel later.
- **Asking every few minutes:** works today with `list_alerts`, and stays.

## Consequences

- A channel that is added later does not get old alerts.
- The same message may arrive twice. ntfy may show both, unless its number for
  a message is enough to replace the first. That has to be tried.
- The address of an offer already says what somebody looks for. That is why the
  server should be one's own.
- A new table, so going back to an older gateway needs the steps in
  [Migrations](../DEVELOPMENT.md#migrations).
