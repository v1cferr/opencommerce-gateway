# ADR 0007: Components deferred until a measured need

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

The epic names these components, but the foundation does not need them.
Each one is added in the task that first needs it, together with an ADR
update.

| Component                 | Deferred to              | Trigger to adopt                                                         |
| ------------------------- | ------------------------ | ------------------------------------------------------------------------ |
| Official MCP Go SDK       | V1C-143                  | First MCP tool exposed                                                   |
| OpenTelemetry SDK         | V1C-139                  | First outbound provider calls worth tracing                              |
| Python acquisition worker | V1C-139                  | A provider that Go cannot extract reliably (Scrapy or Playwright needed) |
| SearXNG                   | V1C-139                  | Provider audit shows metasearch adds recall within its terms of use      |
| sqlc generated code       | V1C-138                  | First real queries                                                       |
| Temporal                  | V1C-144 or later         | Persisted jobs in PostgreSQL stop being enough                           |
| Inference adapters        | V1C-141                  | Budget guard and mock/replay harness exist                               |

Not planned without a demonstrated requirement: Kubernetes, NATS,
OpenSearch, Redis-compatible caches and vector databases.
