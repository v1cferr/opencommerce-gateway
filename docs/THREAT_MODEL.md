# Threat model

Status: initial, for the V1C-137 foundation. Review it whenever a new trust
boundary appears: provider calls, MCP tools, browser workers, inference.

## Scope and assets

| Asset                      | Why it matters                                          |
| -------------------------- | ------------------------------------------------------- |
| Database credentials       | Full read and write access to offers and evidence       |
| Future provider/API keys   | Billing and account abuse (inference budget is USD 300) |
| User queries and CEPs      | Personal data under LGPD; can reveal a home address     |
| Evidence and price records | Wrong data leads to wrong purchases                     |
| Host running the gateway   | Self-hosted on user machines and home networks          |

## Trust boundaries

1. Clients (agents, CLI, browsers) to the gateway REST API, and later MCP.
2. Gateway to PostgreSQL.
3. Gateway to external providers, websites and MCP servers (future).
4. Gateway to inference providers (future, V1C-141).

## Threats and controls (STRIDE)

| Threat                                                     | Category              | Control now                                                                                                                                                                                                                                                                             | Planned                                                                            |
| ---------------------------------------------------------- | --------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Gateway reachable from the LAN or internet without auth    | Spoofing, Info leak   | Loopback-only listen by default; Compose binds ports to 127.0.0.1; optional Bearer token (`OCG_API_TOKEN_FILE`, constant-time) on /v1 and /mcp; startup warning when listening beyond loopback without a token                                                                          | Token mandatory for any non-loopback deployment (V1C-146)                          |
| Credentials leak into logs, errors or git                  | Info disclosure       | `Secret` type, redacted parse errors, no query/header logging, gitleaks, password files in git-ignored `secrets/` mounted as Compose secrets                                                                                                                                            | Secret manager integration for remote deployment                                   |
| Readiness errors reveal internal hosts                     | Info disclosure       | `/readyz` returns only up/down; cause goes to logs                                                                                                                                                                                                                                      | -                                                                                  |
| SSRF through user-supplied URLs (provider fetch, webhooks) | Elevation, Info leak  | `internal/egress`: HTTPS-only domain allowlist, private/link-local/CGNAT/metadata IPs refused after DNS resolution with the vetted IP dialed, redirects re-checked, body cap; healthcheck is loopback-only                                                                              | Configurable allowlist when the verifier is exposed through the API (V1C-143)      |
| Prompt injection from scraped pages or MCP payloads        | Tampering, Elevation  | Every tool is read-only, so injected text cannot trigger a state change; results are structured JSON with a notice that offer text is data; free text is stripped of control and format characters and bounded; MCP server instructions restate the rule; inference is locked to `mock` | Validate structured LLM outputs before use (V1C-141)                               |
| Malicious or compromised external MCP server               | Tampering, Spoofing   | The gateway does not consume external MCP servers                                                                                                                                                                                                                                       | Per-server allowlist, no credential forwarding, output schema validation (V1C-145) |
| Browser or DNS-rebinding attack on the local MCP endpoint  | Spoofing, Elevation   | The MCP SDK rejects non-localhost `Host` headers on loopback; cross-origin requests are refused (`Sec-Fetch-Site`/`Origin`); sessions are stateless, so there is nothing to hijack; 1 MiB body cap                                                                                      | None planned                                                                       |
| Request flood or slowloris                                 | Denial of service     | Header, read, write and idle timeouts; 1 MiB body limit; 16 KiB header limit; DB pool cap                                                                                                                                                                                               | Rate limiting per client and provider (V1C-139)                                    |
| Runaway paid inference                                     | Denial of wallet      | Live inference refused by config                                                                                                                                                                                                                                                        | Reservations and hard budget cap before any live call (V1C-141)                    |
| Fabricated or stale prices presented as verified           | Tampering (integrity) | Not applicable yet                                                                                                                                                                                                                                                                      | Field-level evidence and verification states (V1C-140)                             |
| Stored data reveals what people searched for               | Info disclosure       | Only public offer data is stored (`commerce.offer_observations`): never the query, CEP, token or requester; rows are written only when an offer changes                                                                                                                                 | Retention limit for observations (V1C-144)                                         |
| Unauthorized payments                                      | Elevation             | `OCG_PAYMENTS_ENABLED=true` refuses to start                                                                                                                                                                                                                                            | Out of MVP; separate trust zone if ever built (V1C-147)                            |
| Database privilege abuse after compromise                  | Elevation             | Gateway uses `ocg_app` (no superuser, createdb or createrole)                                                                                                                                                                                                                           | Separate migration role from the runtime role                                      |
| Container escape or host tampering                         | Elevation             | Distroless, nonroot, read-only rootfs, all capabilities dropped, no-new-privileges                                                                                                                                                                                                      | Image signing and provenance (V1C-146)                                             |
| Vulnerable or tampered dependency                          | Tampering             | Pinned modules, images and actions; govulncheck; SBOM; Dependabot                                                                                                                                                                                                                       | Signed releases                                                                    |

## Out of scope for now

Multi-tenant isolation, TLS termination, remote deployment hardening and
payment flows. Each one needs a review of this document before it is built.
