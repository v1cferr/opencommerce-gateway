# ADR 0009: Federated discovery and provider access rules

Status: Accepted (V1C-139)

## Context

Search answers come from third parties with different limits, terms and
reliability. One slow or failing source must not block an answer, and no
source may be used beyond the access its owner offers. The provider audit
(docs/research/PROVIDER-AUDIT.md) found few official Brazilian search
sources: Mercado Livre search is reported as blocked, Amazon requires
affiliate sales, and large retailers refuse automated clients outright.

## Decision

- **Fan-out with an explicit outcome per provider.** `internal/federation`
  queries every Searcher concurrently. Each call has a timeout, a
  token-bucket rate limit and a consecutive-failure circuit breaker with
  a half-open trial. The answer lists every provider as `ok`, `timeout`,
  `error`, `rate_limited`, `circuit_open` or `partial` (some offers are
  missing, ADR 0015), and is flagged partial when any is not `ok`. A provider that ignores cancellation is abandoned, not
  awaited.
- **Refuse, never queue, at a rate limit.** A provider's documented limit
  is configured so it cannot be exceeded in any window (Lomadee: burst 1
  plus 9 per minute for a 10-per-minute limit). An exhausted bucket skips
  the provider for that search.
- **The contract is enforced at the boundary.** Offers that fail
  `Validate` (no source URL, no timestamp, invented values) are dropped
  and counted, never forwarded.
- **Freshness is reported, not hidden.** Aggregator data is `verified`
  only while its own update time is under 24 hours old, then `stale`.
  Carrier quotes are always `inferred`: they are not the merchant's price.
- **Page reads go through one egress client.** HTTPS only, a domain
  allowlist, private and special addresses refused after DNS resolution
  with the vetted IP dialed (no rebinding), redirects re-checked, bodies
  capped, an honest bot User-Agent.
- **robots.txt is stricter than RFC 9309.** A 401 or 403 on robots.txt
  means "disallow all" (the RFC says "allow all"), because a site that
  refuses robots.txt to us is refusing automated clients. A 403 on a page
  is final: no retry with another identity, header set or proxy. A server
  error or a 429 on robots.txt also blocks the page, but only for five
  minutes, because it is a failure and not a rule. Redirect targets are checked
  against robots.txt before they are followed.
- **AI-agent opt-outs apply to us.** The gateway fetches pages on a
  person's behalf for an AI assistant, like `ChatGPT-User`, `Claude-User`
  and `Perplexity-User`. When robots.txt names any of them in a group
  that disallows the path, the gateway does not read the page, whatever
  the rules for its own token. Opt-outs aimed only at training crawlers
  (`GPTBot`, `ClaudeBot`) do not apply. Added after a live test: a large
  Brazilian marketplace opts out exactly those agents.
- **A redirect away from the page is final.** When the response comes
  from another path and holds no product data (a bot check or login
  wall), the lookup fails with a distinct error and is not retried.
- **No automatic fallback.** Providers run only when their credentials
  are configured. With none, searches succeed with zero sources rather
  than reaching for an unconfigured, scraped or paid source.

## Alternatives considered

- **Waiting for rate-limit tokens:** gives complete answers but lets one
  provider's quota set the latency of every search.
- **A resilience library** (e.g. a generic circuit breaker package): the
  breaker needed is about 50 lines; `golang.org/x/time/rate` covers the
  token bucket.
- **SERP-scraping APIs for Google Shopping:** broad coverage, but they
  depend on violating Google's terms. Rejected.

## Consequences

- Coverage is limited to what official channels offer. The audit, not
  the code, is where coverage grows.
- Partial answers are normal; clients must read `sources`.
- Shipping estimates need an explicit parcel (ADR 0008 amendment), so
  they are not attached to search results automatically.

## Amendment (2027-01-01): page reads and quotes have a policy too

`verify_offer`, page watches and `quote_shipping` went around the limits of this
record, which only searches had. They now use the same rate limiter and circuit
breaker, and are refused, never queued: 429 at a limit, 502 during a pause after
failures.

- **Pages:** for each domain of the egress allowlist, 5 in a row and then one
  every 5 seconds. No store told us a limit, so this is a guess on the modest
  side. It adds to the page a second that a search may read.
- **Quotes:** Melhor Envio
  [documents 250 requests a minute](https://docs.melhorenvio.com.br/reference/faq.md)
  for each account. A burst of 10 and 240 a minute never exceed it.
- **What counts as a failure** is a provider that does not answer. A page that
  robots may not read, or that has no product, says nothing about the store.
- **A watch that is refused by the gateway itself** waits about a minute, which
  is not a failure, as query watches do. When the store answers 429, the watch
  counts a failure and slows down: asking again within a minute would ignore
  what the store said.
- Limits are in the memory of one process. `gateway mcp` and a running gateway
  each have their own.
