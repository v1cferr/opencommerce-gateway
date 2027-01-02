# Stores on VTEX

Looked at on 2027-01-01, for [ADR 0032](../adr/0032-what-a-vtex-page-says.md). Terms and robots.txt change: read them again before you turn a store on. This is not legal advice.

## What was asked

Which Brazilian stores on VTEX could this gateway read, in which way, and how many more are there like them? The stores are well-known names, electronics first, and not a random sample.

- **Robots** is the verdict of the gateway's own parser for the address of the search. Product pages are open in all of them but `www.pbkids.com.br`, which closes everything, and `www.rihappy.com.br`, whose robots.txt answered 429.
- **Terms** uses the words of [the catalog](../STORES.md#what-the-catalog-says). `silent` and `not-found` are not permission.
- **What was seen** is from a few requests to each store, one a second, under the gateway's own name.

| Store                         | Sells                   | Search, in robots.txt | Terms        | What was seen                                     |
| ----------------------------- | ----------------------- | --------------------- | ------------ | ------------------------------------------------- |
| `loja.intelbras.com.br`       | electronics             | open                  | forbidden    | nothing was read                                  |
| `loja.wap.ind.br`             | home appliances         | open                  | forbidden    | nothing was read                                  |
| `br-store.acer.com`           | computers               | open                  | silent       | the search said 429; pages not read               |
| `www.br.vaio.com`             | computers               | open                  | personal-use | nothing was read                                  |
| `www.ibyte.com.br`            | computers               | closed (1)            | not-found    | 10 offers from pages                              |
| `www.lojaget.com.br`          | computer accessories    | closed                | not-found    | 10 offers from pages                              |
| `www.multilaser.com.br`       | electronics             | open                  | not-found    | the search said 429; pages not read               |
| `www.fujioka.com.br`          | electronics             | open                  | not-found    | the search said 429; pages not read               |
| `www.lojatcl.com.br`          | televisions             | open                  | forbidden    | nothing was read                                  |
| `www.philco.com.br`           | appliances, televisions | closed                | not-found    | 10 offers from pages                              |
| `www.britania.com.br`         | appliances              | closed                | not-found    | 10 offers from pages                              |
| `www.americanas.com.br`       | marketplace             | open                  | silent       | the search answered                               |
| `www.webcontinental.com.br`   | appliances, marketplace | open                  | not-found    | the search said 429; pages not read               |
| `www.benoit.com.br`           | appliances, furniture   | open (2)              | not-found    | 10 offers from pages, and the search answered     |
| `www.lojasmm.com`             | appliances, furniture   | open                  | silent       | the search said 429; pages not read               |
| `www.brastemp.com.br`         | appliances              | open                  | silent       | 10 offers from pages, and the search answered     |
| `www.consul.com.br`           | appliances              | open                  | silent       | the search answered                               |
| `www.compracerta.com.br`      | appliances              | open                  | silent       | the search said 429; pages not read               |
| `www.kitchenaid.com.br`       | appliances              | open                  | silent       | no offer on 20 pages                              |
| `loja.electrolux.com.br`      | appliances              | open                  | unread       | nothing was read                                  |
| `www.midea.com.br`            | air conditioning        | open                  | silent       | 10 offers from pages, and the search answered     |
| `www.poloar.com.br`           | air conditioning        | open                  | not-found    | 10 offers from pages, and the search answered     |
| `www.friopecas.com.br`        | air conditioning        | open                  | not-found    | the search said 429; pages not read               |
| `www.adias.com.br`            | air conditioning        | open                  | forbidden    | nothing was read                                  |
| `www.elgin.com.br`            | air conditioning        | open                  | forbidden    | nothing was read                                  |
| `www.arno.com.br`             | small appliances        | open                  | forbidden    | 10 pages, before its terms of sale were found (3) |
| `www.cadence.com.br`          | small appliances        | open                  | not-found    | the search said 429; pages not read               |
| `www.oster.com.br`            | small appliances        | open                  | not-found    | nothing was read                                  |
| `www.mondial.com.br`          | small appliances        | open                  | forbidden    | nothing was read                                  |
| `www.polishop.com.br`         | home                    | closed                | forbidden    | 11 pages, before its terms were read well (3)     |
| `www.zonacriativa.com.br`     | home, gifts             | open                  | forbidden    | nothing was read                                  |
| `www.dimensional.com.br`      | electrical material     | open                  | silent       | 10 offers from pages, and the search answered     |
| `www.copafer.com.br`          | building material       | open                  | not-found    | the search said 429; pages not read               |
| `www.telhanorte.com.br`       | building material       | open                  | not-found    | the search said 429; pages not read               |
| `www.queroquero.com.br`       | building material       | open                  | unread       | nothing was read                                  |
| `www.dpaschoal.com.br`        | car parts               | open                  | not-found    | nothing was read                                  |
| `www.drogal.com.br`           | pharmacy                | open                  | forbidden    | nothing was read                                  |
| `www.drogariasaopaulo.com.br` | pharmacy                | open                  | forbidden    | nothing was read                                  |
| `www.drogariaspacheco.com.br` | pharmacy                | open                  | forbidden    | nothing was read                                  |
| `www.drogariavenancio.com.br` | pharmacy                | open                  | not-found    | the search said 429; pages not read               |
| `www.extrafarma.com.br`       | pharmacy                | open                  | not-found    | nothing was read                                  |
| `www.farmaciaindiana.com.br`  | pharmacy                | open                  | not-found    | nothing was read                                  |
| `www.paguemenos.com.br`       | pharmacy                | closed                | unread       | nothing was read                                  |
| `www.epocacosmeticos.com.br`  | cosmetics               | open                  | unread       | 429 to the request for its terms                  |
| `www.pbkids.com.br`           | toys                    | closed                | unread       | robots closes its products too                    |
| `www.rihappy.com.br`          | toys                    | unknown               | unread       | 429 to the request for robots.txt                 |

1. Its file closes `/api/` in a group for one other robot, and the parser reads it as open. What it means is clear, so it counts as closed.
2. It has no robots.txt.
3. The first look at their terms missed the clause. The lists of their pages were deleted, their pages were not read again, and both are blocked in the catalog. See [Policy before collection](POLICY-FIRST.md).

"The search said 429" is the answer to the first call, with the reason `bot`. Nobody asked those stores again that day, so their pages were not tried either. The 18 calls were made before it was decided that this search needs a yes first. It is not asked any more.

## What the gateway can reach

| Of the 46 stores                                           | Stores |
| ---------------------------------------------------------- | ------ |
| Terms that forbid it                                       | 12     |
| Terms for personal use only                                | 1      |
| Terms that could not be read                               | 6      |
| Nothing found against it, and product pages open to robots | 27     |
| Of these 27, pages were read                               | 10     |
| Of these 10, pages gave offers with prices                 | 9      |
| Of these 27, robots.txt leaves the search open             | 23     |
| Of these 23, the search was asked, once                    | 18     |
| Of these 18, it answered                                   | 7      |

So pages reach about 27 of 46 stores, or 59%, if the others are like the 10. The search reaches 7 of the 18 that were asked, and VTEX does not say that others may use it.

**How many more:** [ecommercebase](https://ecommercebase.com.br/blog/market-share-plataformas-ecommerce-brasil-2026) counts 2,589 stores in Brazil (October 2026). At 59% that is about 1,500. It is a rough figure: the 46 were not chosen at random, small stores may have other terms, and many of them sell what nobody asks this gateway for. What does not change is the cost: reading the terms, one check, and one line in the catalog.

## What VTEX documents

Read in its [API descriptions](https://github.com/vtex/openapi-schemas) on 2027-01-01:

- The search of products, version 1, "does not require authentication or permissions". It is described for the store's own front end.
- The older searches still answer. VTEX calls one of them legacy, and announces the end of the other.
- There is no number for the limit, only the advice to slow down after a 429.
- Nothing was found that allows or forbids use by others, there or in the public contract for Brazil.

## Groceries

They were not looked at here. The catalog has `savegnago`, `covabra` and `sams-club`, which are a matter of their own.
