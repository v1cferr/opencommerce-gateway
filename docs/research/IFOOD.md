# iFood: how a gateway could use it

Read on 2026-12-31, from public pages and source code. Nothing was installed or run, no account was used and no request was made to iFood's services. It is not legal advice.

## In short

- iFood has an official MCP for agents that act for consumers, with groceries, search and cart: <https://mcp-developer.ifood.com.br/>. It is the only way worth building on.
- It needs a registered agent, a security review and, for production, an account with a CNPJ. A personal account reaches the sandbox only. So there is no iFood data in this project today.
- The three community projects below work around that. We do not use, port or copy their access to iFood.

## Comparison

| Topic         | Official MCP                             | [davidmosiah/ifood-mcp](https://github.com/davidmosiah/ifood-mcp) | [arioliv/ifood-mcp](https://github.com/arioliv/ifood-mcp) | [assistente-compras-ifood](https://github.com/fabianocruz/assistente-compras-ifood) |
| ------------- | ---------------------------------------- | ----------------------------------------------------------------- | --------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Data from     | Its own service for agents               | Undocumented endpoints of the site                                | Undocumented endpoints of the site                        | A model driving the person's logged-in browser                                      |
| Signs in with | OAuth 2.1 and a client approved by iFood | Code by e-mail, or a token copied from the browser                | Code by e-mail, or a token copied from the browser        | The open session                                                                    |
| Holds         | Tokens; name, contact, addresses         | Tokens on disk                                                    | Tokens on disk                                            | A file with address, household, allergies and purchases                             |
| Orders        | Yes, with the person's consent           | Yes, off by default                                               | Yes; we found no confirmation step                        | Told not to pay, by a sentence in the prompt                                        |
| License       | Its own terms                            | MIT                                                               | MIT                                                       | MIT                                                                                 |

The first two also send the name of a browser instead of their own.

## What the official MCP would allow

- Tools to search offers, read a merchant and an item, create a cart and add to it ([list](https://mcp-developer.ifood.com.br/llms.txt)). The cart comes with [a link that opens it in the app](https://mcp-developer.ifood.com.br/pt-BR/docs/guides/mcps/cart/tools). That fits a gateway without checkout: we prepare, the person reviews and pays there.
- Permission to fill a cart [is given together with permission to order](https://mcp-developer.ifood.com.br/pt-BR/docs/guides/authentication/escopos). So the gateway would have to refuse the order and payment tools itself.
- We found no GTIN, unit of measure or stock quantity in its documentation. Equivalence between products would rest on their names.

## Before any code

1. The maintainer reads [the terms](https://mcp-developer.ifood.com.br/pt-BR/docs/terms-of-use) before creating an account. Points that matter to an open project: what may be said in public, the license over registered components, and components that iFood did not approve.
2. Ask iFood in writing whether comparing its prices with those of others, and keeping results for a benchmark, is allowed.
3. A client secret cannot be in a public repository. Each person would register their own agent. iFood has to confirm that this is fine.

What was read later, about market terms and confidentiality, is in [Where more offers could come from](ACQUISITION-AND-ACTIONS.md#ifood).

Until then OCB-BR-GROCERY-008 stays in the backlog, and baskets are developed with invented markets, behind an interface that does not know iFood: [ADR 0021](../adr/0021-baskets.md).

## Not checked

- iFood's terms for consumers and its merchant portal: both answered 403, and we stopped there.
- Whether the official MCP works as documented. Its pages give two different addresses for it.
- Its limits, prices and coverage of groceries.
