# ADR 0002: Chi router and standard-library structured logging

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

## Context

The REST adapter needs routing, middleware and observability without
taking the project away from `net/http`.

## Decision

- `github.com/go-chi/chi/v5` (MIT). Handlers stay `http.Handler`, so any
  standard middleware works and nothing is framework-specific.
- `log/slog` writes JSON logs. Secrets use a `config.Secret` type that
  redacts itself in `fmt`, `slog` and text marshaling. Request logs leave
  out query strings and headers, because both can carry tokens or a
  user's CEP.
- `/healthz` reports liveness and never touches dependencies. `/readyz`
  pings PostgreSQL and hides the failure cause from callers.
- OpenTelemetry: logs stay compatible through slog. The OTel SDK and an
  exporter come with the first provider calls, which are the first spans
  worth tracing (ADR 0007).

## Alternatives considered

- **Go 1.22+ `http.ServeMux` patterns alone**: viable, but Chi's route
  groups and middleware stack suit per-capability routers better. The
  cost is small, because Chi has no transitive dependencies.
- **Gin or Echo**: their own context types tie handlers to the framework.
- **zap or zerolog**: faster, but slog is standard and fast enough at this
  scale.

## Consequences

- No `RealIP` middleware: client IPs are not trusted until a reverse proxy
  is configured on purpose.
