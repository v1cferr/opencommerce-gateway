# ADR 0031: ask Tray twice, under one limit for all of its stores

Status: proposed (2027-01-01, V1C-139)

## Context

[ADR 0029](0029-search-of-the-store.md) has one adapter for each platform whose stores answer agents. Tray is the second. It [documents](https://developers.tray.com.br/ia/mcp-storefront) an MCP endpoint that each store has on its own domain, without a key, and open to agents of others. Two things are not as in Nuvemshop:

- **The limit is on us, and not on the store**: 60 calls a minute for each IP address, over all stores together.
- **A search does not say if a product without variants is for sale.** Its `availability` is how long the store takes to send it. Of 15 products that the stores themselves give as not available, 14 said "Imediata". The answer about one product does say it, with the price for Pix, the instalments and the GTIN.

An offer whose stock is not confirmed is never recommended, so the search alone would give no pick in most of these stores.

## Decision

- **One search, and then one call for each of the three cheapest products that fit** the words of the query. In a shopping list it is one. The other offers stay in the answer, with their stock unknown.
- **The adapter has one limit for all stores of the platform**, and uses at most 54 calls in any minute. The last of them are kept for searches. A 429 from one store stops the calls to all of them for a minute.
- **The names of the two tools are fixed in the code.** `add-to-cart` cannot be reached.
- A GTIN that several variants of a product share is not used. Some stores fill it like that.
- The Pix price is used when there is only one, and it is not above the normal price. Of the plans, the longest without interest.
- What the two platforms have in common, which is the call and the start of an offer, is in one package, `storefront`. An adapter has only the fields of its platform.

## Alternatives considered

- **Confirm on the page**, as `verify_offer` does. It reads far more bytes, and has no Pix price. In two of four stores that were tried most pages gave no offer.
- **Believe that a search lists only what is for sale.** It looks so: three searches for products that were not available did not return them, and the 7 found products that were asked about were available. The documentation says to check, so the gateway does.
- **The tool that lists products** gives all of these fields for 50 at a time, but in the one store where it was tried it did not find products by a part of their name.
- **UCP**, which Tray has too. It needs a public profile of the agent, and states no Pix price.

## Measured

The same questions, one run of each on 2027-01-01, in a store alone. The requests of the sitemap way are without those for its lists.

| Store       | Question               | Way      | Time  | Requests | Offers | Pick, with Pix when stated |
| ----------- | ---------------------- | -------- | ----- | -------- | ------ | -------------------------- |
| `oth`       | notebook dell latitude | Sitemap  | 9.1 s | 11       | 8      | R$ 1,790.00                |
| `oth`       | notebook dell latitude | Endpoint | 1.3 s | 5        | 18     | R$ 1,521.00                |
| `oth`       | macbook air m1         | Sitemap  | 1.1 s | 2        | 2      | R$ 4,690.00                |
| `oth`       | macbook air m1         | Endpoint | 1.0 s | 2        | 1      | R$ 4,221.00, the same item |
| `mypcstore` | ssd nvme 1tb           | Sitemap  | 2.3 s | 4        | 3      | R$ 2,713.28                |
| `mypcstore` | ssd nvme 1tb           | Endpoint | 2.3 s | 5        | 13     | R$ 1,396.79                |
| `mypcstore` | memoria ddr5 32gb      | Sitemap  | 2.3 s | 3        | 3      | None                       |
| `mypcstore` | memoria ddr5 32gb      | Endpoint | 1.2 s | 4        | 13     | R$ 5,666.15                |

This is four questions in two stores. It shows that the way works, and not by how much it is better.

## Consequences

- With 54 calls a minute, a search of ten of these stores may take 40. The next one soon after has fewer products confirmed, or stores that say `rate_limited`. To ask many more stores, the gateway has to choose which ones fit the question.
- The limit is of this process. Two gateways behind one address share the 60 calls and do not know of each other.
- The contract of the platform is with its merchants, and says nothing of agents. Its documentation invites agents, and does not say if prices may be kept or compared. The terms of each store count too.
- Not every store on Tray has the endpoint: two of fifteen sent the request to a page without results.
