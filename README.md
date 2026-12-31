# OpenCommerce Gateway

Open-source, local-first, Brazil-first agentic commerce infrastructure for reliable product and service discovery, price intelligence, continuous monitoring, and eventually human-authorized transactions.

**Status: pre-alpha. Architecture and roadmap only; no working search, monitoring or payment features are claimed.**

## Goals
- Federated search across Brazilian providers, with evidence-backed price, product identity, availability and CEP-specific delivery verification.
- Unified read-only REST and MCP tools, independent of any specific LLM.
- Deterministic monitoring and optional remote inference through user-configured providers.
- Reproducible quality evaluation with CommerceBench-BR.
- Local self-hosting, with payments explicitly disabled in the MVP.

## Documentation
- [Architecture](docs/ARCHITECTURE.md)
- [Roadmap](docs/ROADMAP.md)
- [CommerceBench-BR](docs/research/COMMERCEBENCH-BR.md)
- [Engineering instructions](CLAUDE.md)
- [Contributing](CONTRIBUTING.md)
- [Security](SECURITY.md)

Proposed stack: Go, Python, PostgreSQL, MCP, REST, Compose. No local LLM required. Apache-2.0 is the intended license; the license file must be installed before code distribution.
