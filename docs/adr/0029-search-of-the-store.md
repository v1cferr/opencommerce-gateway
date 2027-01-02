# ADR 0029: ask the store, when it answers agents

Status: proposed (2027-01-01, V1C-139)

## Context

[Sitemap discovery](0015-sitemap-discovery.md) reads one page for each offer, at the pace of one a second. It is the way when a store offers nothing better, and it leaves most pages that fit an open question unread.

Platforms began to give each of their stores an endpoint for the agents of shoppers. Nuvemshop [documents](https://nuvemshop.dev/en-US/ai-agents/storefront-mcp) one over MCP, which needs no key and no login, and says so. It takes 200 calls a minute for each store, from all clients together. One of its eight tools changes a real cart.

## Decision

- When the catalog says that a store answers searches, the gateway asks it instead of reading its sitemap. The operator who wants the sitemap names the host in `OCG_DISCOVERY_STORES`.
- **One adapter for a platform, and not for a store.** A store is a line of the catalog.
- **The name of the tool is fixed in the code.** No input can lead to another tool, such as the one that changes a cart. The gateway does not pass the tools of a store on to its clients.
- robots.txt is asked about the address first, as for any page.
- The gateway takes at most a quarter of the documented limit.
- What the answer says to a model ("instructions") and its near matches are not read. Values that it does not state stay unknown: this endpoint has no Pix price, no instalments, no GTIN and no condition.
- It sends one request without opening a session, which the endpoint accepts. So there is no MCP client here, only the JSON of one call.

## Alternatives considered

- **UCP**, a standard that several platforms follow. It asks for a public page with the profile of the agent, which nobody has made yet. It stays the next candidate.
- **The MCP client of the Go SDK.** It opens a session first, so three requests instead of one, for a tool whose name and arguments are fixed.
- **Both ways for one store.** The same offer would come twice, from more requests.

## Measured

One store and the same question, "ssd nvme 1tb", one run of each on 2027-01-01:

| Way      | Time  | Offers | Pages that fit and were not read | Pick        |
| -------- | ----- | ------ | -------------------------------- | ----------- |
| Sitemap  | 8.2 s | 8      | 25                               | R$ 1,279.00 |
| Endpoint | 0.9 s | 20     | 0                                | the same    |

For five other questions neither way gave a pick in that store. The store's search wants all words, so a long question finds nothing there.

## Consequences

- An answer has at most 20 products. The endpoint has no second page, and does not say how many were left out.
- The [terms of the platform](../research/STORE-TERMS.md#nuvemshop) were read, and do not say whether prices may be kept or compared. Somebody should ask. Until then the store stays off unless the operator turns it on, as all stores are.
- The price for a CEP needs a cart, so it stays out: see [ADR 0024](0024-cart-needs-a-person.md).
- Tray documents a similar endpoint. It would be the second adapter.
