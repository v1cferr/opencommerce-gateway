# ADR 0007: Components deferred until a measured need

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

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
