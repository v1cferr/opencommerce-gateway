# ADR 0001: Go modular monolith with hexagonal boundaries

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

## Context

The gateway has to put many commerce providers behind one REST and MCP
interface. There is one maintainer, no measured load, and the first
milestone is a local testbed.

## Decision

- One Go binary (`cmd/gateway`) with packages under `internal/`.
- Adapters live at the edge (`internal/httpapi`, `internal/postgres`). The
  commerce core arrives with V1C-138 and depends only on ports
  (interfaces) that it declares itself.
- Provider ports are split by capability (search, lookup, verify,
  shipping, history), not by vendor, so a provider implements only what it
  supports.
- Packages are created when they have code. Empty layers are not
  scaffolded ahead of time.

## Alternatives considered

- **Microservices**: independent deploys are not needed yet, and the
  network hops, distributed tracing and partial failures would cost more
  than they give a single maintainer.
- **Generated layered scaffolds** (controllers, services, repositories for
  each entity): these produce empty abstractions before there is a
  domain to shape them.

## Consequences

- A capability can move out into its own service later, because its port
  is already its contract.
- Discipline replaces deployment boundaries. `internal/` and review keep
  adapters from importing each other.
