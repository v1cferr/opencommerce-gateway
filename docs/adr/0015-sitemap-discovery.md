# ADR 0015: Product discovery through store sitemaps

Status: Accepted (V1C-142)

## Context

Lomadee was the only source that could find a product, and it needs a key.
Without one, the gateway could read a page that somebody pointed to, but it
could not find any. A known address is not discovery: the reference case of
CommerceBench-BR starts from a person's words.

Store search pages are usually closed to robots, and public store search APIs
need each store's permission (see the
[provider audit](../research/PROVIDER-AUDIT.md)). A sitemap is different: it is
the list of pages that a store publishes for robots to read.

## Decision

- **Each store is a provider of its own.** `OCG_DISCOVERY_STORES` names the
  hosts. Every one has its own outcome, rate limit, timeout and circuit
  breaker, so a store that fails shows in `sources` and not as an empty
  answer.
- **The list of pages is kept on disk** (`OCG_DISCOVERY_DIR`), refreshed once a
  day, one file a second. A list that cannot be refreshed is used for up to 7
  days. A file that is broken or closed to robots is skipped, with a warning.
  While the old list is good, one that lost more than a tenth of its pages to
  failed files does not replace it, and the store is asked again a day later.
  Five failed files end a refresh.
- **The address picks the candidates, the page decides.** A search compares the
  query with the words of each address, and reads at most 4 pages per store
  through the same verifier as `verify_offer`. Nothing is recommended from an
  address alone.
- **The rules of ADR 0009 apply to every file and page.** A store that starts
  to refuse robots loses its list at once. Answering 401 or 403 to every file
  of the list is a refusal too, whatever robots.txt says, and the store is
  asked again only a day later.
- **An answer 429 pauses the store for 10 minutes**, for searches and for the
  list.
- **A search gives what it could read.** When some pages fail or time runs
  out, the source answers `partial` with the offers it has.
- **Off by default.** The operator chooses the stores and is the one who reads
  their terms: robots.txt is checked by the gateway, terms are not.

## Alternatives considered

- **A crawler:** finds pages that no sitemap lists, for many more requests to
  the store.
- **The search API of store platforms:** faster and with prices, but the data
  is each store's, and none gave permission.
- **Storing the lists in PostgreSQL:** the lists can be rebuilt at any time, a
  file is enough, and `gateway mcp` runs without a database.

## Consequences

- A product whose address says nothing about it is not found.
- The first search in a new store has to wait for its list, minutes in a large
  one. Until then the store answers `error`.
- Coverage is what stores allow. Several of the largest refuse robots or AI
  agents, and stay out.
