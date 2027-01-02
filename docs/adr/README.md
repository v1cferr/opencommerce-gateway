# Architecture Decision Records

Each record states one decision, its context and its consequences, so the
reason survives after the people who made it move on. Records are
immutable once accepted: to change a decision, add a record that
supersedes it.

| ADR                                            | Decision                                                | Status   |
| ---------------------------------------------- | ------------------------------------------------------- | -------- |
| [0001](0001-modular-monolith.md)               | Go modular monolith with hexagonal boundaries           | Accepted |
| [0002](0002-http-and-logging.md)               | Chi router and standard-library structured logging      | Accepted |
| [0003](0003-postgresql-access.md)              | PostgreSQL 17 with pgx, embedded goose migrations, sqlc | Accepted |
| [0004](0004-local-runtime.md)                  | Compose testbed, loopback by default, Nix dev shell     | Accepted |
| [0005](0005-license.md)                        | PolyForm Shield 1.0.0 with a CLA                        | Accepted |
| [0006](0006-supply-chain.md)                   | Pinning, vulnerability and secret scanning, SBOM        | Accepted |
| [0007](0007-deferred-components.md)            | Components deferred until a measured need               | Accepted |
| [0008](0008-commerce-contracts.md)             | Commerce contracts, money and field-level provenance    | Accepted |
| [0009](0009-federated-discovery.md)            | Federated discovery and provider access rules           | Accepted |
| [0010](0010-entity-resolution.md)              | Entity resolution and evidence merging                  | Accepted |
| [0011](0011-mcp-and-rest-surface.md)           | MCP and REST surface                                    | Accepted |
| [0012](0012-recommendation-ranking.md)         | Recommendation ranking                                  | Accepted |
| [0013](0013-price-monitoring.md)               | Price monitoring                                        | Accepted |
| [0014](0014-merge-gate.md)                     | One required check and an image smoke test              | Accepted |
| [0015](0015-sitemap-discovery.md)              | Product discovery through store sitemaps                | Accepted |
| [0016](0016-delivered-price.md)                | Prices delivered to a CEP                               | Accepted |
| [0017](0017-commercebench.md)                  | CommerceBench-BR runs the gateway itself                | Accepted |
| [0018](0018-benchmark-cases.md)                | Benchmark cases are files with a versioned schema       | Accepted |
| [0019](0019-browser-worker.md)                 | A browser worker is optional, and not built yet         | Accepted |
| [0020](0020-inference-budget.md)               | Inference is an experiment behind a budget              | Accepted |
| [0021](0021-baskets.md)                        | A list is planned exactly, and a person buys it         | Accepted |
| [0022](0022-browser-for-pages-that-need-it.md) | A real browser, only for pages that need it             | Proposed |
| [0023](0023-notification-outbox.md)            | Notifications leave through an outbox                   | Proposed |
| [0024](0024-cart-needs-a-person.md)            | A cart needs a person                                   | Proposed |
| [0025](0025-plan-basket-for-agents.md)         | Agents can ask for the plan of a list                   | Accepted |
| [0026](0026-sql-without-a-generator.md)        | SQL is written by hand, without a generator             | Accepted |
| [0027](0027-mcp-contract.md)                   | The MCP tools are a versioned contract                  | Accepted |
| [0028](0028-remote-profile.md)                 | Agents elsewhere get a server of their own              | Accepted |
| [0029](0029-search-of-the-store.md)            | Ask the store, when it answers agents                   | Proposed |
| [0030](0030-versions-and-sources.md)           | Unknown names stay open, and a page is one offer        | Proposed |
| [0031](0031-stores-on-tray.md)                 | Ask Tray twice, under one limit for all of its stores   | Proposed |
| [0032](0032-what-a-vtex-page-says.md)          | On VTEX, the page says what each price is               | Proposed |
| [0033](0033-a-rule-for-each-source.md)         | Each source says what may be kept, and for how long     | Proposed |
| [0034](0034-listings-that-are-known.md)        | Sold out is found again, and not found has limits       | Proposed |
| [0035](0035-which-stores-to-ask.md)            | Ask the stores that may have it first                   | Proposed |

Template: Context, Decision, Alternatives considered, Consequences.
