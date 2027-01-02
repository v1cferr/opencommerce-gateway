# Public roadmap

The direction, in large pieces. What is being worked on now, and what is open
to contribute, is in the
[GitHub Project](https://github.com/users/v1cferr/projects/4); see
[Project management](PROJECT-MANAGEMENT.md).

"Built" means implemented on `main` and covered by automated tests with
synthetic fixtures. "Live check pending" means that a part of it has
not been tried against the real service: the Melhor Envio shipping API needs
credentials from the maintainer, and paid inference needs the maintainer to
allow it. The Lomadee search was tried on 2027-01-01, and
[found wanting](research/PROVIDER-AUDIT.md#lomadee-live).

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

## Next stage

An order proposed on 2026-12-31, and not decided by the maintainer yet. It starts with what helps today's user without new access, and leaves for last what costs money, depends on somebody else, or changes something outside the gateway. The pilot of [CommerceBench-BR](research/COMMERCEBENCH-BR.md) comes before all of it: what it shows may change this order.

The reasons and the sources are in [Where more offers could come from](research/ACQUISITION-AND-ACTIONS.md).

| #  | Item                                             | Issue                                                                                                                              | Depends on                                  | Needs the maintainer                        |
| -- | ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- | ------------------------------------------- |
| 1  | `plan_basket` over MCP and REST (built)          | [#39](https://github.com/v1cferr/opencommerce-gateway/issues/39)                                                                   | -                                           | -                                           |
| 2  | Two limits of watches and names ((a) built)      | [#40](https://github.com/v1cferr/opencommerce-gateway/issues/40), [#41](https://github.com/v1cferr/opencommerce-gateway/issues/41) | The pilot, for the second                   | -                                           |
| 3  | Outbox and ntfy                                  | [#42](https://github.com/v1cferr/opencommerce-gateway/issues/42)                                                                   | ADR 0023                                    | Phone, and where the server runs            |
| 4  | Signed webhooks                                  | [#43](https://github.com/v1cferr/opencommerce-gateway/issues/43)                                                                   | 3                                           | -                                           |
| 5  | GLANCE                                           | [#44](https://github.com/v1cferr/opencommerce-gateway/issues/44), [#45](https://github.com/v1cferr/opencommerce-gateway/issues/45) | Newest alerts first in `list_alerts`        | Which project it is                         |
| 6  | A provider for groceries                         | [#46](https://github.com/v1cferr/opencommerce-gateway/issues/46)                                                                   | 1                                           | A token (CPF), and reading terms            |
| 7  | More stores                                      | [#47](https://github.com/v1cferr/opencommerce-gateway/issues/47)                                                                   | The pilot, to know what is missing          | An Awin account                             |
| 8  | Delivery cost without typing the CEP by hand     | [#48](https://github.com/v1cferr/opencommerce-gateway/issues/48)                                                                   | The permission of a store                   | Asking a store                              |
| 9  | Browser: a report, then Playwright for one store | [#49](https://github.com/v1cferr/opencommerce-gateway/issues/49)                                                                   | ADR 0022, and the bar in it                 | -                                           |
| 10 | Browser Use with the Anthropic API               | [#50](https://github.com/v1cferr/opencommerce-gateway/issues/50)                                                                   | 9, and the budget of V1C-141                | A personal key, and a go-ahead for each run |
| 11 | The official MCP of iFood                        | [#51](https://github.com/v1cferr/opencommerce-gateway/issues/51)                                                                   | Answers in writing                          | The questions to iFood, and a CNPJ          |
| 12 | A cart that a person approves                    | [#52](https://github.com/v1cferr/opencommerce-gateway/issues/52)                                                                   | ADR 0024 and 1; a real market only after 11 | Accepting ADR 0024                          |

### 1. `plan_basket` over MCP and REST

- **Built:** an agent gives a list or a recipe, and gets the plan that only the benchmark could ask for, over both. See [ADR 0025](adr/0025-plan-basket-for-agents.md) and [the example](INTEGRATIONS.md#a-shopping-list).
- **Limits:** no real market tells us its fees, so most answers have no total and say why. It was tested with invented markets only; 6 would bring real ones.

### 2. Two known limits

- **Goal:** (a) a second item within the target raises an alert even when the store of the first never answers again. Built: the watch stores when it last found that item, and the 48 hours of [ADR 0016](adr/0016-delivered-price.md) count from there. (b) Names of versions that only one maker uses are not taken for the model itself. Built, and [ADR 0030](adr/0030-versions-and-sources.md) is proposed: an unknown name after the model leaves the offer to be checked.
- **Why now:** an alert that is missed is a silent failure. For names, the pilot says whether a model finds them (strategy D), or a part number is enough.
- **Done when:** (a) a time of last sight is stored for that item, with a migration and a test of 30 days in which the store is gone. (b) The cases are in the benchmark, without a list of products in the code.

### 3. Outbox and ntfy

- **Goal:** an alert reaches the phone without anybody asking.
- **Why here:** it makes the watches useful each day, and costs nothing.
- **Done when:** tests that stop the process between storing, sending and writing down lose no alert; a second attempt has the same number; no query, CEP or token is in a message; a redirect and a private address that was not allowed are refused; and one real message arrives at the maintainer's own server.

### 4. Signed webhooks

- **Goal:** other programs of the operator act on alerts.
- **Why here:** a second channel over the same outbox shows that it is not made for ntfy only.
- **Done when:** the official Go library of Standard Webhooks accepts the signature, 410 turns the destination off, and the tests of item 3 pass for it.

### 5. GLANCE

- **Goal:** the watches and the newest alerts on a start page.
- **Why here:** small, but it waits for an answer, and for an order that `list_alerts` does not have.
- **Done when:** an example of configuration was tried against a local gateway with its token in a file, and it shows the newest alerts first.

### 6. A provider for groceries

- **Goal:** real packs and prices for the lists of item 1.
- **Why here:** lists are of little use without markets. First the sizes of Open Food Facts from an export, then the last sales of Economiza Alagoas, then the pages of one supermarket.
- **Done when:** ODbL was read and a decision written down; each source has synthetic fixtures in its format and tests of when it fails; a last sale is never called an offer; and the share of packs of the pilot with a known size is measured before and after.

### 7. More stores

- **Goal:** stores for what the pilot did not find.
- **Why here:** only the pilot tells which are missing. More stores without that are only more requests.
- **Done when:** one store that allows it answers a request that no store answered before. Common Crawl may name hosts, and a person adds each after reading its terms.

### 8. Delivery cost

- **Goal:** the total at the door, from the store.
- **Why here:** it is what most answers lack, but only a store can give it. Estimates of carriers stay marked as such.
- **Done when:** the limit of Melhor Envio (250 a minute) is respected by the client (built); and one store agreed in writing and its answer to a public CEP is verified, or the refusals are written down.

### 9. Browser

- **Goal:** fields that only a script shows, in stores that allow us.
- **Why here:** no store needed it when we looked. The report costs no request, since it reads the pages that the pilot kept.
- **Done when:** the report is there and says whether the bar of [ADR 0022](adr/0022-browser-for-pages-that-need-it.md) is met. If it is: one store, a replay with the same value, tests that the proxy stops paths, redirects and hosts, and memory and time measured.

### 10. Browser Use

- **Goal:** to measure whether an agent in a browser finds what the others miss (strategy C).
- **Why here:** it costs money, and has the largest surface.
- **Done when:** with a fake model and local pages, the proxy stops at the budget and a hostile page reaches neither a key nor another host. Only then a paid run, over the same requests as A and D, with its cost for each task done.

### 11. The official MCP of iFood

- **Goal:** fees, minimum orders and offers of markets, for the plans of item 1.
- **Why here:** it is the best fit, and the one we control least. The questions can be sent today; code waits for the answers.
- **Done when:** the answers are written down, without anything that is confidential; then a client with a list of operations that leaves out cart, order and payment, tested in the sandbox. If the results cannot be published, it stays out of the public benchmark.

### 12. A cart that a person approves

- **Goal:** the approved plan becomes a cart that the person opens and pays.
- **Why last:** it is the first thing that changes something outside. Until there is a real market, a person gets a list to copy.
- **Done when:** in an invented market, nothing is prepared without an approval from the page; one that is used, old or for another proposal is refused; a dearer price asks again; and no code can order or pay. A real market needs a record of its own.
