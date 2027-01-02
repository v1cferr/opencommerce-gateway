# Architecture

Implemented (V1C-137): configuration, REST health and readiness, PostgreSQL connectivity and migrations, Compose testbed. Implemented (V1C-138): exact money, the canonical model with field-level provenance, the v1 JSON Schema contract with fixtures, and capability-based provider ports. Implemented (V1C-139): federated search with per-provider timeout, rate limit and circuit breaker, `GET /v1/search`, an SSRF-safe egress client, and three providers (Lomadee search, a robots-respecting JSON-LD verifier, Melhor Envio shipping estimates). Implemented (V1C-140, first slice): entity resolution by GTIN, per-field evidence merging (corroborated or conflicting), freshness by field kind and hard-constraint checks in search, and deterministic microdata and OpenGraph extraction after JSON-LD. Implemented (V1C-143): MCP tools (stdio and streamable HTTP) and REST over one service layer, an OpenAPI 3.1 contract and an optional API token; offer observations recorded in PostgreSQL and served by `get_offer`; deterministic recommendations by confirmed price ([ADR 0012](adr/0012-recommendation-ranking.md)); durable price and stock watches with deduplicated alerts, scheduled in PostgreSQL ([ADR 0013](adr/0013-price-monitoring.md)); see [INTEGRATIONS.md](INTEGRATIONS.md). Implemented (V1C-142, V1C-148): plans of a whole shopping list ([ADR 0021](adr/0021-baskets.md), [ADR 0025](adr/0025-plan-basket-for-agents.md)). Everything else below is proposed. Decisions are recorded in [ADRs](adr/README.md).

## Scope

Federated discovery and verification of Brazilian products, initially Southeast Brazil logistics by configurable CEP. Extend to service discovery, price monitoring and eventually secure human-authorized commerce. Self-hosted, provider-agnostic, deterministic-first, evidence-first.

```mermaid
flowchart TD
 A[Agents / CLI / Web clients] --> G[Go REST / MCP gateway]
 G --> C[Commerce core: catalog, discovery, verification, ranking]
 C --> R[Capability-based provider router]
 R --> P[Official feeds / APIs / regional MCPs]
 R --> W[Python acquisition workers: Scrapy / Playwright]
 R --> S[SearXNG discovery]
 C --> D[(PostgreSQL: offers, observations, evidence)]
 C --> I[Optional inference port: Anthropic / BYOK / authorized BYOS]
 J[Durable monitoring jobs] --> C
 J --> N[Notifications]
```

## Stack decisions

Go + Chi, official MCP SDK, pgx with hand-written SQL ([ADR 0026](adr/0026-sql-without-a-generator.md) proposes to keep it), PostgreSQL; Python/Scrapy/Playwright workers only where beneficial; SearXNG as optional metasearch. React/TypeScript later. Compose and OCI packaging; OpenTelemetry baseline. Pin supported versions at implementation time and record licenses. Temporal for durable workflows when simple persisted jobs no longer suffice; Valkey, NATS, OpenSearch, object storage, OPA, OpenBao and Kubernetes optional after measured need.

## Canonical contracts

Product, ProductVariant (GTIN/MPN/attributes), Merchant, Offer, Provider, PriceObservation, StockObservation, ShippingQuote, SourceEvidence. Distinguish list price, Pix price, installment total, fees, currency and shipping. Use integer minor units or exact decimals, never floating-point monetary authority. Each observed field includes source URL, timestamp, extraction method and verification status (verified/corroborated/inferred/stale/conflicting/unknown). Never conflate unavailable information with false. Keep service schemas separate.

## Search pipeline

Parse intent and mandatory constraints; expand query in pt-BR; federate search; normalize/deduplicate; resolve identities; validate attributes; verify live offer, stock and delivery when supported; rank by explicit criteria; return structured results, timestamps, partial errors and evidence. Results without confirmed mandatory attributes must not be represented as verified matches.

## Provider architecture

Capability-specific ports (search, lookup, verify, shipping, history), versioned contracts, timeout, bounded concurrency, circuit breakers, rate limiting, backoff and provider health. Prefer official integrations and respect access restrictions. Browser automation is fallback, not a bypass. External MCP servers are untrusted integrations. A provider may state that its data is not stored, or is current for less time ([ADR 0033](adr/0033-a-rule-for-each-source.md), proposed).

## Runtime AI

No local model required. Anthropic API for opt-in experiments; mock/replay defaults. User-configurable API keys and external MCP clients; subscription adapters only where officially authorized. Model/version pinning, per-task and aggregate cost limits, reservations, redaction, consent for fallback. Development billing is separate from runtime.

## Monitoring and future payments

Persist watchlists and observations; adaptive polling or webhooks; idempotent notification delivery and restart recovery. Measure freshness, do not guarantee instantaneous updates. Payments disabled in MVP. Future protocols ACP/UCP/AP2 and authorized providers require separate trust zone, amount/payee-bound consent, bank-side authentication, expiration, idempotency, reconciliation, audit and security review.

## Quality gates

Contract/unit/integration/E2E tests, offline and opt-in live benchmarks, threat model, secret scanning, dependency/license review, reproducible setup. All performance targets are hypotheses until measured.
