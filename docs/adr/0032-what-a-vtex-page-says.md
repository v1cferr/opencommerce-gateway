# ADR 0032: on VTEX, the page says what each price is

Status: proposed (2027-01-01, V1C-139)

## Context

VTEX has more stores in Brazil than we can look at one by one: [ecommercebase](https://ecommercebase.com.br/blog/market-share-plataformas-ecommerce-brasil-2026) counts 2,589. One way to read them all makes each store one line of the catalog.

There are two ways. VTEX documents a search for the front end of a store, which needs no key. And each product has a page, which [sitemap discovery](0015-sitemap-discovery.md) reads like that of any store.

The pages were read wrong. VTEX writes in the structured data [the best price](https://github.com/vtex-apps/structured-data), which is often only for Pix. The gateway stated it as what a card pays. Where the part number goes there may be a code of the store, and where the GTIN goes, the number of the variant.

## Decision

- **Pages are the way for VTEX.** They need no adapter for search, and a store is a line of the catalog.
- **The data that a page is drawn from says what each price and code is.** On VTEX IO this is the element `__STATE__`: what a card pays, what Pix pays, the plans, the EAN, and each seller of each variant. On FastStore it is `__NEXT_DATA__`, and only some stores put there what a card pays.
- It counts only when it tells of the same offer as the structured data: the same seller, the same best price, and no tax on top. Otherwise the page is read as any other.
- **Nothing is collapsed.** An address with several variants states only what all of them have, and prices that differ are a conflict. An address with `skuId` or `idsku` is that variant. The offer is that of the seller whom the store shows first, and the others are not read.
- The part number of VTEX IO is not stated. It may be that of the maker or a code of the store, and the page does not say which.
- **The search of the stores is not used, and there is no code for it.** It needs a yes from VTEX or from the store.

## Alternatives considered

- **An adapter for the search.** Its [description](https://github.com/vtex/openapi-schemas) says that no key is needed and that it is for a store's own front end. It says nothing of others. One call gives ten products with price, Pix, EAN and sellers, which is much better than pages. But of 18 stores whose robots.txt leaves it open, 11 answered the first call with 429 and the reason `bot`. That is a refusal, and the gateway does not go around one. Seven of the 46 stores also close it in robots.txt.
- **A guess from the structured data**, such as a price 5% above the best one. Discounts differ, and it would be made up.

## Measured

The same 24 pages, 4 of each store, read before and after on 2027-01-01. Each number is how many pages had it:

| Store         | Kind      | GTIN  | Pix price | Instalments | A wrong card price | A store code as part number |
| ------------- | --------- | ----- | --------- | ----------- | ------------------ | --------------------------- |
| `dimensional` | IO        | 0 → 4 | 0 → 4     | 0 → 2       | 4 → 0              | 4 → 0                       |
| `loja-get`    | IO        | 0 → 4 | 0 → 4     | 0 → 0       | 0 → 0              | 4 → 0                       |
| `ibyte`       | IO        | 0 → 3 | 0 → 0     | 0 → 0       | 0 → 0              | 4 → 0                       |
| `philco`      | IO        | 0 → 2 | 0 → 1     | 0 → 1       | 0 → 0              | 4 → 0                       |
| `benoit`      | FastStore | 3 → 3 | 0 → 0     | 0 → 0       | 4 → 0              | 0 → 0                       |
| `midea`       | FastStore | 3 → 3 | 2 → 2     | 1 → 1       | 0 → 0              | 0 → 0                       |

One question to each of five stores on 2027-01-01 took 2 to 10 requests and 3 to 11 seconds, for 1 to 8 offers. A sixth, `britania`, took 12 requests and 14 seconds. The search of VTEX takes one request and about a second, where it answers.

## Consequences

- Results from before `jsonld/8` may have a Pix price as the card price for these stores. They are not comparable with new ones.
- Some FastStore pages do not say what a card pays. Their price is the best one, and may be only for Pix. `poloar` is one of them. In the 10 offers of its search that day both prices were the same.
- The price is that of the store's default region. The gateway sends no postal code, so a store with prices by region may charge another one.
- Some pages of VTEX IO are over the limit of 2 MiB for a page, and are left out. The answer says that it is incomplete.
- VTEX may change this data without notice. Then the page is read as any other, and the best price comes back as the card price. `gateway stores check` shows it: Pix and GTIN fall to 0.

What was found of each store is in [the survey](../research/VTEX-STORES.md).
