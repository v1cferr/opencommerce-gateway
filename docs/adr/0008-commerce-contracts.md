# ADR 0008: Commerce contracts, money and field-level provenance

Date: 2026-12-17. Status: Accepted. Jira: V1C-138.

## Context

Results must never present a guess as a fact, and prices must be exact.
Providers differ widely: an official API can quote shipping, a feed
cannot. Python workers and MCP clients will use the same contract.

## Decision

- **Money:** `int64` minor units plus an ISO 4217 code (`BRL` only for
  now), in JSON as `{"amount_minor": 99990, "currency": "BRL"}`. Parsing
  never goes through float and rejects extra fractional digits instead
  of rounding. Split hands out the remainder so installments sum back to
  the total. List price, Pix price and installment plan are separate
  fields.
- **Field-level provenance:** every observed value is an envelope with a
  status (`verified`, `corroborated`, `inferred`, `stale`, `conflicting`,
  `unknown`), evidence references, and candidates when sources disagree.
  `unknown` never turns into `false` or zero.
- **Contract:** JSON Schema 2020-12 in `api/schemas/v1`, written by hand
  as the language-neutral source of truth and embedded in the binary.
  It is validated with `google/jsonschema-go` (MIT), the validator the
  official MCP Go SDK uses. `format` is not asserted by that library, so
  timestamps and URLs use `pattern`.
- **Two validation layers:** the schema covers shape. Go `Validate`
  covers what JSON Schema cannot express: evidence references,
  corroboration by two providers, installment arithmetic and GTIN check
  digits. Each invalid fixture declares which layer must reject it.
- **Provider ports by capability:** `Searcher`, `OfferLookup` and
  `ShippingQuoter`. A provider implements only what it supports, and the
  registry discovers capabilities by type assertion.
- **Shipping needs an explicit parcel** (amended in V1C-139): a carrier
  prices origin CEP, destination CEP, dimensions, weight and declared
  value. Merchants rarely publish the origin or the parcel, so
  `ShippingQuoter` takes a `ShippingRequest` that the caller fills in. No
  quoter assumes a default parcel, because that would fabricate freight.
- **Services** (installation, repair, subscriptions) are a future domain
  with their own schema. They are not products, and v1 has no
  definition for them.
- **Persistence:** offers and observations are stored with V1C-140, the
  first task that writes them. The sqlc row in ADR 0007 moves there.

## Alternatives considered

- **`shopspring/decimal` or `govalues/money`:** arbitrary precision is not
  needed for BRL prices, and integer minor units avoid a dependency and
  float conversions. Revisit for rates or for currencies with three
  decimal places.
- **Generating the schema from Go types** (`jsonschema.For[T]`): this
  would make Go the source of truth. It cannot express the
  status-dependent rules, and it would tie Python consumers to Go struct
  tags.
- **OpenAPI now:** the REST endpoints arrive with V1C-143, and their
  OpenAPI 3.1 document will `$ref` these schemas.
- **One interface with every method:** this forces providers to stub
  unsupported calls and hides what they can really do.

## Consequences

- Changing the contract means a new versioned directory (`v2`). Fixtures
  in CI guard v1.
- Clients receive more structure than a flat price, which is the point:
  they can tell "unknown" apart from "zero".

## Amendment (2026-12-18): offer title

Offers carry an optional `title` field, the product name as the source
states it. Without it, a list of recommended offers cannot be read by a
person. The field follows the same rules as every other field: it has a
status and evidence, and it is cleaned as third-party text. It is for
display only and never identifies the item, which stays the GTIN's job.

When offers merge, differing titles are not a conflict, because sources
word names differently. The merged offer shows the title from the most
trusted source. The change is additive, so the schema stays `v1`.
