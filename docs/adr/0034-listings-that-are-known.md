# ADR 0034: what is sold out is found again, and nothing found is not "nobody has it"

Status: Proposed (2027-01-02, V1C-162, [#92](https://github.com/v1cferr/opencommerce-gateway/issues/92))

## Context

A search for the Intel Arc B580 gave no offers and read no page. It was taken to mean that no store has the card. A store that is on has two listings of it, both sold out, and `verify_offer` reads both rightly.

Why, as measured on 2027-01-02:

| Where one could look                          | What it has                                                                                                                      |
| --------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| The sitemap of the store, 85,955 addresses    | Neither card. 13 of 13 listed products that were read are in stock: it lists what is for sale                                    |
| Its page of graphics cards, and its search    | 60 of 60 products in stock on each, and neither card                                                                             |
| The pages of the two cards                    | Still there, with name, part number, price and "sold out"                                                                        |
| The other way around: for sale and not listed | 11 of the 60 products on the first page of the category are not in the sitemap. Partners of the store sell 10 of them            |

So the addresses could not be found in any list. How words are matched, the stock filter and the limits had no part in it: there was nothing to match. And the answer did not say any of this. The profile for remote agents ran an older version, and the newest one would have failed in the same way.

## Decision

- **An address that leaves the list of a store is kept for 180 days**, in a file next to the list, with the last day that it was there. At most 200,000 for each store. It is an address and a day: no price, and nothing that anybody asked for. When a store closes itself to robots, both files go.
- **A listing that was read before is looked for again.** The store of observations finds pages by the words of their titles, up to 180 days old. What may not be kept ([ADR 0033](0033-a-rule-for-each-source.md)) was never there.
- **The page is always read again.** What is kept says where to look, and never what something costs or if it is there.
- **What is on the list now comes first**, after a page that states the part number. The rest is read only when there is room, and at most 4 pages in a search. So a search for a common thing asks the store for no more than before, and one that finds little asks for up to 4 more.
- **A page that is not there any more, or that leads to another one, is not asked again** for 30 days, and leaves the file with the next list. It is not a fault of the store.
- **Searches for a list to buy leave the past alone:** nothing sold out can fill it.
- **When the list has little, the store's own search page is read,** for a store whose robots.txt and terms allow it and whose catalog entry names the address: one page, kept for an hour. It finds what partners sell. It does not find what is sold out, in the one store that has it today.
- **An answer says what it is.** `availability` has a conclusion (`available`, `sold_out`, `unknown_stock` or `not_found`), the offers of each kind, how many `in_stock` and `max_price` left out, and `limits`: what the sources could not show. `coverage` of a source has how many pages it lists, since when, and if it lists only what is for sale. With a part number or a GTIN, only offers that state it count, and without them only those whose title names the product and no other version of it.
- **`recommend_products` shows `sold_out` listings with their links, and recommends none.** `in_stock` still returns only what can be bought.
- **The remote profile stays read-only.** It reads the same observations with its own role, and writes nothing of what a remote client asks. The list of addresses is its own.

## Alternatives considered

- **A catalog of products of its own**, with a table of listings filled from the lists of all stores: it would be a copy of their catalogs, which some terms do not allow, to keep fresh and to match. The addresses are enough to find a page again.
- **A search engine on the web:** it would have found these pages. Each one has terms, a key and a price, and most do not let results be kept. It is worth a look of its own, for products that the gateway never saw.
- **Remember what remote clients verify:** it would let somebody outside write in the database.
- **Guess addresses** from numbers that come before and after: it is what stores block robots for.
- **Return sold-out offers also with `in_stock`:** who asks for a filter gets the filter. The count says that there is something behind it.

## Consequences

- **A product that was sold out before the gateway first looked at a store is still not found**, until somebody reads its page once, with `verify_offer` at the local gateway. The answer is then `not_found`, with the reason in `limits`. This was the first state of the two cards.
- Both files of a store together take up to some tens of megabytes.
- Looking up what was read before compares the titles of the latest 40,000 observations, in at most a second. An answer says when it could not. More than that needs an index, and a migration.
- A remote client can learn from a search that the local gateway read a page before. It cannot learn who asked, or when.
- The search page is one more request for searches that find little.
- An alert for when something is back needed no new code: `watch_product`, with the page or the words, already raises `back_in_stock`. Words work for what is sold out only since the listing is found. Watches are personal, so only the local gateway has them.
- The contract of the tools goes from 1.1 to 1.2. Nothing was taken away.
