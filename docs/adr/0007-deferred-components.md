# ADR 0007: Components deferred until a measured need

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.
[ADR 0026](0026-sql-without-a-generator.md) proposes to replace the row about
sqlc.

The epic names these components, but the foundation does not need them.
Each one is added in the task that first needs it, together with an ADR
update.

| Component                      | Deferred to                    | Trigger to adopt                                                                                                |
| ------------------------------ | ------------------------------ | --------------------------------------------------------------------------------------------------------------- |
| Official MCP Go SDK            | V1C-143                        | First MCP tool exposed                                                                                          |
| OpenTelemetry SDK              | V1C-142                        | Benchmark needs per-provider P95 latency that logs cannot give                                                  |
| Python worker (Scrapy)         | Unscheduled (V1C-140 decision) | A domain that allows automated access publishes product data that JSON-LD, microdata and OpenGraph do not cover |
| Browser rendering (Playwright) | Unscheduled (V1C-140 decision) | Same as above and the data only exists after JavaScript runs; never to get past anti-bot measures or a refusal  |
| SearXNG                        | Unscheduled (V1C-139 audit)    | A metasearch engine whose upstream terms allow automated queries; it returns no prices either way               |
| sqlc generated code            | V1C-138                        | First real queries                                                                                              |
| Temporal                       | V1C-144 or later               | Persisted jobs in PostgreSQL stop being enough                                                                  |
| Inference adapters             | V1C-141                        | Budget guard and mock/replay harness exist                                                                      |

Amended in V1C-139 and V1C-140: the provider audit and the maintainer's
extraction decision moved the rows for OpenTelemetry, SearXNG and the
Python worker. Extraction stays in Go (JSON-LD, microdata, OpenGraph) on
domains that allow automated access.

Not planned without a demonstrated requirement: Kubernetes, NATS,
OpenSearch, Redis-compatible caches and vector databases.

## Amendment (2026-12-17): pages with several products

A live test on real marketplace pages showed product pages that carry
several products. The main product sits inside a `BuyAction`, the model
is a `ProductGroup` with its variants, and the two can disagree on price
and stock. The verifier now:

- reads products inside `BuyAction`, `mainEntity` and `@graph`, and the
  variants of a `ProductGroup`;
- does not descend into related products or item lists;
- picks the product the URL refers to, in order of strength:
  1. the only product on the page;
  2. a product or offer whose `url` is the page itself;
  3. a SKU found in the path.
- answers "ambiguous" instead of guessing when the deciding signal
  matches several products;
- treats a price of 0 as a placeholder, never as free.
