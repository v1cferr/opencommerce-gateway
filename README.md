# OpenCommerce Gateway

Source-available, local-first, Brazil-first agentic commerce infrastructure for reliable product and service discovery, price intelligence, continuous monitoring, and eventually human-authorized transactions.

**Status: pre-alpha.** Search, product pages, recommendations and price monitoring work over REST and MCP, and are tested against synthetic fixtures. Finding products through the sitemaps of stores that allow it, and reading their pages, was also tried on a few real stores. The Lomadee search answers, mostly with [old data](docs/research/PROVIDER-AUDIT.md#lomadee-live). The Melhor Envio shipping API has not been called live yet. No claim is made about coverage or accuracy. There are no payment features. The [roadmap](docs/ROADMAP.md) says what exists and what does not.

## Quick start

See [Development](docs/DEVELOPMENT.md). In short: generate the two password files in `secrets/`, run `docker compose up -d --build --wait`, then `curl http://127.0.0.1:8080/readyz`.

## Goals

- Federated search across Brazilian providers, with evidence-backed price, product identity, availability and CEP-specific delivery verification.
- Unified REST and MCP tools that cannot buy or pay, independent of any specific LLM.
- Deterministic monitoring and optional remote inference through user-configured providers.
- Reproducible quality evaluation with CommerceBench-BR.
- Local self-hosting, with payments explicitly disabled in the MVP.

## Documentation

- [Architecture](docs/ARCHITECTURE.md) and [decision records](docs/adr/README.md)
- [Development](docs/DEVELOPMENT.md)
- [Threat model](docs/THREAT_MODEL.md)
- [Roadmap](docs/ROADMAP.md)
- [CommerceBench-BR](docs/research/COMMERCEBENCH-BR.md)
- [Provider audit](docs/research/PROVIDER-AUDIT.md)
- [Groceries](docs/research/GROCERIES.md)
- [Integrating agents and applications (MCP and REST)](docs/INTEGRATIONS.md)
- [The contract for MCP clients: connecting, limits, upgrades](docs/MCP-CONTRACT.md)
- [Agents on other machines](docs/REMOTE-MCP.md): a few tools that only read
- [Public roadmap](https://github.com/users/v1cferr/projects/4): what is in progress, blocked and open to contribute
- [Project management](docs/PROJECT-MANAGEMENT.md) and [instructions for coding agents](AGENTS.md)
- [Contributing](CONTRIBUTING.md) and [continuous integration](docs/CI.md)
- [Security](SECURITY.md)

Stack: Go, PostgreSQL, REST, MCP and Compose today; Python acquisition workers and others are added when a task needs them ([ADR 0007](docs/adr/0007-deferred-components.md)). No local LLM required.

## License

Source-available under the [PolyForm Shield License 1.0.0](LICENSE.md). You may use, study, modify and self-host it, including inside a company, but not to provide a product that competes with it. This is not an OSI open source license. Contributions require agreeing to the [CLA](CLA.md).
