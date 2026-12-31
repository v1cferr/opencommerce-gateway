# ADR 0010: Entity resolution and evidence merging

Status: Accepted (V1C-140)

## Context

Several providers can describe the same offer: Lomadee lists it, the
JSON-LD verifier re-reads its page. The gateway must say when sources
agree, when they disagree and when a value is old, and must check a
user's hard constraints without promoting weak data.

## Decision

- **Merge only on certain identity:** same merchant domain plus the same
  valid GTIN (normalized to 14 digits), or the same page and the same
  provider variant. MPN and title similarity are not used yet: a wrong
  merge fabricates corroboration, a missed merge only duplicates a row.
- **Marketplace sellers stay apart:** offers that name different sellers on
  one domain never merge. An offer that names no seller joins the only
  named one, and stays on its own when there are several.
- **Per-field merge by tier:** only the most current claims count
  (verified, corroborated and conflicting first, then inferred, then
  stale). Agreement between two or more providers is `corroborated`;
  disagreement is `conflicting` with every candidate and its evidence.
  Nothing is averaged, and no candidate is picked.
- **Freshness by kind:** price, Pix and installments go stale after 24h,
  stock after 6h, shipping after 24h. Values are kept and marked stale
  instead of being deleted. An expired conflict has no single value to keep,
  so it becomes unknown. A merged offer is as old as the oldest observation
  behind one of its current values.
- **Constraints have three outcomes:** `match` needs verified or
  corroborated data, or a conflict whose candidates all satisfy the
  constraint. Unknown, inferred or stale data gives `unverified`, never
  `match`. `reject` needs verified data that violates a constraint, and
  rejected offers are counted, not shown.
- **Only current values conflict.** `conflicting` is read as current, so
  inferred or stale values that disagree leave the field `unknown`.
- **A page's values are not mixed across sellers.** When one page lists
  several sellers, the offer names none of them and states a price or stock
  only if every seller states it.

## Alternatives considered

- **Fuzzy matching on titles or MPN:** higher recall, but it needs a
  labeled set to tune and measure false merges. Deferred to
  CommerceBench-BR (V1C-142).
- **Last-write-wins:** simple, but it hides disagreement between sources.

## Consequences

- Corroboration is rare until more providers overlap on GTIN.
- The TTLs are defaults with no measurement behind them yet. V1C-144
  should measure how fast prices and stock actually change.
