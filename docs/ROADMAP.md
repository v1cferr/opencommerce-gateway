# Public roadmap

The direction, in large pieces. What is being worked on now, and what is open
to contribute, is in the
[GitHub Project](https://github.com/v1cferr/opencommerce-gateway/projects); see
[Project management](PROJECT-MANAGEMENT.md).

"Built" means implemented on `main` and covered by automated tests with
synthetic fixtures. "Live check pending" means that a part of it has
not been tried against the real service: the Lomadee search and Melhor Envio
shipping APIs need credentials from the maintainer, and paid inference needs
the maintainer to allow it.

| Phase  | Deliverable                                                          | State                     |
| ------ | -------------------------------------------------------------------- | ------------------------- |
| P0     | Repository bootstrap, ADRs, CI and reproducible local testbed        | Built                     |
| P0     | Canonical commerce schema and capability-based provider contracts    | Built                     |
| P0     | Provider feasibility audit and Brazilian federated discovery         | Built, live check pending |
| P0     | Evidence-first extraction, matching and CEP verification             | Built, live check pending |
| P0     | Read-only REST and MCP tools                                         | Built                     |
| P0     | CommerceBench-BR pilot and reproducible evaluation                   | First cases built         |
| P0     | Optional Anthropic runtime, mocks/replay, budget safeguards          | Built, live check pending |
| P1     | Durable monitoring, price history and alerts                         | Built                     |
| P1     | BYOK/BYOA and authorized subscription integrations                   | Planned                   |
| P1     | Self-hosted release, documentation and security hardening            | Planned                   |
| Future | Services, commerce protocols, checkout and human-authorized payments | Not started               |

No production-ready claims before evidence. Begin with a narrow end-to-end product search slice; expand provider coverage only after measuring quality.
