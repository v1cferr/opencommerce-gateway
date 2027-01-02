# Stores

The gateway knows some stores by name. They are in one file, [`catalog.json`](../internal/stores/catalog.json), which the gateway has inside and the [NixOS module](REMOTE-MCP.md) reads too.

Three things about a store are kept apart, because each has another answer and another person who gives it:

| Question            | Where                   | Who says it                                                                                                  |
| ------------------- | ----------------------- | ------------------------------------------------------------------------------------------------------------ |
| Can it be read?     | `status` in the catalog | The gateway, by reading real pages                                                                           |
| May it be used?     | `advice` in the catalog | A review of its documents, with the evidence in [Store terms](research/STORE-TERMS.md). It is not permission |
| Is it on, **here**? | `OCG_STORES`            | You, who run this gateway                                                                                    |

**Being in the catalog gives no access.** The gateway reads only the stores that you name:

```sh
gateway stores                    # the names, what is advised and why, and which are on with these settings
export OCG_STORES=kabum,patoloco  # search these, and allow their domains
```

In NixOS the same names go in `services.opencommerce-gateway-remote.catalogStores`. A name that does not exist, of a store that is not `live`, or of one that is not advised, is an error when the gateway starts, and there when the system is built.

## What the catalog says

| Status      | Meaning                                                                                                           |
| ----------- | ----------------------------------------------------------------------------------------------------------------- |
| `live`      | This gateway read real pages of it, and found offers with prices                                                  |
| `candidate` | Somebody looked, and it is not ready: no list of products, no prices for programs, or terms that need an answer   |
| `blocked`   | Its terms do not allow it, they could not be read, or it refuses automated visitors. Nobody goes around a refusal |

| Advice     | Meaning                                                                                                            |
| ---------- | ------------------------------------------------------------------------------------------------------------------ |
| `activate` | Nothing against it was found, and something for it                                                                 |
| `limits`   | Nothing against it was found. Keep the limits under `why`: most are what the gateway does, and the use is yours    |
| `ask`      | Get the permission of the store first. Then put its host in `OCG_DISCOVERY_STORES` and its domain in the allowlist |
| `no`       | Do not turn it on                                                                                                  |
| `-`        | Nobody reviewed it yet, so it cannot be named                                                                      |

| Terms          | Meaning                                                            |
| -------------- | ------------------------------------------------------------------ |
| `silent`       | They were read, and say nothing of robots or of the use of content |
| `not-found`    | The store shows no terms of use                                    |
| `personal-use` | Content is for personal use only                                   |
| `forbidden`    | Robots, or this kind of use, are not allowed                       |
| `unread`       | They could not be read                                             |

`silent` and `not-found` are not permission. They mean that nothing was found against it on the day in `checked`. Whether to read a store is your decision, and the gateway still obeys its robots.txt on each page. This is not legal advice.

Two more things, when somebody looked:

- `"lists": "for-sale"`: its sitemap leaves out what is sold out. Each answer says so, and the gateway looks for what it knew before ([ADR 0034](adr/0034-listings-that-are-known.md)).
- `search_page`: the address of its own search, with `{words}`. Only if its robots.txt and its terms allow it. It is read when the sitemap has little of what is searched for.

To teach the gateway a listing that no list has, read its page once with `verify_offer` at the local gateway. Searches find it from then on, those of remote agents too, when both use the same database.

## Live on 2027-01-02

What the offers of a few pages stated, from all over the list of each store. A small sample shows what a store can state, and not how often.

| Store              | Terms       | Offers | Price | Pix | Instalments | Stock | GTIN | Part number | Condition |
| ------------------ | ----------- | ------ | ----- | --- | ----------- | ----- | ---- | ----------- | --------- |
| `benoit`           | `not-found` | 10     | 10    | 0   | 0           | 10    | 9    | 0           | 10        |
| `brastemp`         | `silent`    | 10     | 9     | 1   | 8           | 10    | 9    | 0           | 10        |
| `bringit`          | `silent`    | 10     | 9     | 0   | 0           | 9     | 0    | 0           | 9         |
| `britania`         | `not-found` | 10     | 10    | 4   | 4           | 8     | 2    | 0           | 10        |
| `colombo`          | `silent`    | 10     | 10    | 0   | 0           | 9     | 0    | 10          | 10        |
| `comper`           | `silent`    | 4      | 4     | 0   | 0           | 4     | 0    | 0           | 0         |
| `condor`           | `silent`    | 4      | 4     | 0   | 0           | 4     | 0    | 0           | 0         |
| `dimensional`      | `silent`    | 10     | 10    | 6   | 4           | 10    | 8    | 0           | 10        |
| `fort-atacadista`  | `silent`    | 4      | 4     | 0   | 0           | 4     | 0    | 0           | 0         |
| `guerra-digital`   | `silent`    | 10     | 10    | 0   | 10          | 10    | 0    | 0           | 0         |
| `havan`            | `silent`    | 10     | 8     | 0   | 8           | 8     | 0    | 0           | 0         |
| `ibyte`            | `not-found` | 10     | 10    | 5   | 5           | 10    | 10   | 0           | 10        |
| `kabum`            | `silent`    | 10     | 10    | 10  | 10          | 10    | 0    | 0           | 0         |
| `loja-get`         | `not-found` | 10     | 10    | 10  | 5           | 10    | 10   | 0           | 10        |
| `mambo`            | `silent`    | 4      | 4     | 0   | 0           | 4     | 0    | 4           | 4         |
| `midea`            | `silent`    | 10     | 10    | 4   | 2           | 10    | 6    | 0           | 10        |
| `oficina-dos-bits` | `not-found` | 10     | 10    | 3   | 0           | 10    | 9    | 0           | 10        |
| `patoloco`         | `silent`    | 9      | 9     | 9   | 0           | 9     | 0    | 0           | 0         |
| `philco`           | `not-found` | 10     | 9     | 3   | 3           | 9     | 3    | 0           | 10        |
| `poloar`           | `not-found` | 10     | 10    | 0   | 0           | 10    | 0    | 0           | 10        |

Delivery was stated by none of them.

Nine of them are on the platform VTEX: `benoit`, `brastemp`, `britania`, `dimensional`, `ibyte`, `loja-get`, `midea`, `philco` and `poloar`. How their pages are read is in [ADR 0032](adr/0032-what-a-vtex-page-says.md), and the other stores that were looked at are in [the survey](research/VTEX-STORES.md).

`guerra-digital` is on the platform Nuvemshop, whose stores answer searches from agents. The gateway asks that endpoint instead of reading pages: one request gives up to 20 offers with price and stock, and no instalments. Why, and what it never does there, is in [ADR 0029](adr/0029-search-of-the-store.md). To read its sitemap instead, name its host in `OCG_DISCOVERY_STORES`.

### On Tray

The stores of this platform answer searches too, each on its own domain. One adapter reads all of them, so **a new one is one entry of the catalog** with `"search": "tray"`. These are what one search of each stated on 2027-01-01. The gateway confirms the three cheapest products that fit, and only those state stock, Pix, instalments and GTIN. Variants state their own stock and GTIN.

| Store            | Terms       | Search          | Offers | Price | Pix | Instalments | Stock | GTIN | Time  |
| ---------------- | ----------- | --------------- | ------ | ----- | --- | ----------- | ----- | ---- | ----- |
| `andaraki`       | `not-found` | tenis           | 155    | 155   | 0   | 0           | 155   | 134  | 0.7 s |
| `ciapc`          | `not-found` | ssd 1tb         | 2      | 2     | 1   | 1           | 1     | 1    | 0.9 s |
| `comclick`       | `not-found` | controle remoto | 20     | 20    | 0   | 0           | 3     | 3    | 1.6 s |
| `concordia`      | `silent`    | monitor         | 20     | 20    | 3   | 3           | 3     | 3    | 1.3 s |
| `mastercell`     | `not-found` | jbl             | 5      | 5     | 3   | 3           | 3     | 3    | 1.7 s |
| `mundoware`      | `not-found` | toner           | 20     | 20    | 0   | 3           | 3     | 3    | 1.8 s |
| `mypcstore`      | `silent`    | ssd 1tb         | 20     | 20    | 3   | 3           | 3     | 0    | 1.6 s |
| `oth`            | `not-found` | notebook dell   | 20     | 20    | 3   | 3           | 3     | 0    | 1.4 s |
| `papelaria-juda` | `silent`    | caderno         | 66     | 66    | 0   | 0           | 64    | 5    | 1.3 s |

None of them stated a part number, the condition or delivery.

All stores on Tray share one limit, of 60 calls a minute for your IP address. Each question goes to as many of them as the limit can finish. Why it works like this is in [ADR 0031](adr/0031-stores-on-tray.md).

**How many stores one adapter can reach.** There are [21,399 stores on Tray in Brazil](https://ecommercebase.com.br/blog/market-share-plataformas-ecommerce-brasil-2026) (October 2026). We looked at 22, from the success stories of the platform and public lists of its stores:

| Of 22 stores                                       | Stores |
| -------------------------------------------------- | ------ |
| Live in the catalog                                | 9      |
| Answer with prices, and are not live               | 2      |
| Answer without prices, or found nothing            | 2      |
| Have no endpoint                                   | 2      |
| Not asked, for their terms or because not open yet | 5      |
| Offline                                            | 2      |

So 11 of the 17 that were asked or were offline gave offers with prices. If that held for all, the adapter could read some 9,000 to 18,000 stores in Brazil. This range has only the error of a small sample (95%). The sample is not random: it has the larger and better known stores.

## Which stores a question goes to

To all that are on, when they are three or fewer. With more, a store may be left out when something says that it has nothing:

| `reason` in `not_asked` | What is known                                                                                             | Asked after all, when the others bring too little |
| ----------------------- | --------------------------------------------------------------------------------------------------------- | ------------------------------------------------- |
| `nothing_before`        | It was asked the very same in the last 24 hours, and had nothing of it                                    | Yes, unless that was in the last hour             |
| `nothing_listed`        | No address in its list of products has the words                                                          | Yes                                               |
| `shared_limit`          | Its platform has one limit for all of its stores, and others list more that fits, or had more in the past | Yes                                               |
| `not_kept`              | The question is for a watch, which keeps prices, and its terms do not allow that                          | No                                                |

"Too little" is for who asks to say, with `strategy` in `search_products`, `recommend_products` and `compare_offers`:

| `strategy`                 | Merchants with an offer that could be recommended | Time of the whole search |
| -------------------------- | ------------------------------------------------- | ------------------------ |
| `fast`                     | 2                                                 | 6 seconds                |
| `balanced`, if none is set | 5                                                 | About 20 seconds         |
| `comprehensive`            | All stores are asked                              | About 27 seconds         |

With two merchants there and five wanted, only those that were left out for `shared_limit` are asked after all: the others said that they have nothing. For one thing of a shopping list one merchant is enough. [What each one brought](research/COMMERCEBENCH-BR.md#what-each-strategy-brings) was measured.

This is only about stores that take a request for each search: those on Tray and Nuvemshop, and Lomadee. The others are looked up in their lists on disk, which costs them nothing, and they are in `sources` as always.

**`sells` in the catalog does not decide anything.** It is for you, and it is coarse: KaBuM is `hardware`, and sells office chairs.

`"list_too": true` lets the gateway read the list of a store that answers searches as well, to know this before it asks. No store has it: the limits under `why` of these stores do not allow it. Change both together, after the store or a review says that it may be done. Why all of this is so is in [ADR 0035](adr/0035-which-stores-to-ask.md).

## Groceries

`comper`, `condor`, `fort-atacadista` and `mambo` are `live`: this gateway read their pages, and their terms say nothing against it. Nothing in the catalog turns them on. What a list of ten things gave at each, and the other shops that were looked at, are in [Groceries](research/GROCERIES.md). Before you name one, know that:

- each price is that of one shop of the chain, and may not be that of your region. None of the four sells in the interior of São Paulo, as far as their pages said
- none states its delivery or service fee, so a list has the price of its items and no total

Two were read before, and are not ready:

- `sams-club` found milk, condensed milk and cream with price and stock, and then answered 429 in the middle of a list of eight things. The gateway stopped, and said that the list is incomplete.
- `savegnago` states price and stock on its pages. Its terms are on a host that does not let robots in, so [a person has to read them first](research/STORE-TERMS.md#savegnago).

## Before you ask a store

This is for every request that a program makes, and not only for the gateway: `curl`, a script, a tool of an agent.

```sh
gateway stores policy www.store.example https://www.other.example/product/1
```

| Answer         | Exit code | Meaning                                                                                                      |
| -------------- | --------- | ------------------------------------------------------------------------------------------------------------ |
| `allowed`      | 0         | Its terms were read, or it was reviewed, and its robots.txt leaves this path open                            |
| `stop`         | 3         | Ask it for nothing: it is known to refuse, its robots.txt closes this path, or that file could not be read   |
| `ask a person` | 4         | Nobody said that it may be read. For a host that is not known: read its terms, and no other page before that |

With several addresses the code is that of the worst one. `go run` turns every code but 0 into 1. It asks a host for its robots.txt once, and for nothing else. A host that is known to refuse is not asked at all.

What it knows is the catalog and the [list of refusals](../internal/stores/refusals.json), which has the hosts that are not stores to turn on. The order, what to do after a mistake, and the hook that reminds Claude Code of it, are in [Policy before collection](research/POLICY-FIRST.md).

## Look at a store

Ask for its policy and read its terms of use first. Then:

```sh
gateway stores check -dir data/discovery kabum          # one of the catalog
gateway stores check -dir data/discovery www.store.example  # or any other, by its host
```

It reads robots.txt and the sitemap, and then up to 20 product pages, one at a time. It ends at the first refusal. The answer says how many pages had an offer and what they stated. The list of a large store takes minutes.

A store whose platform answers searches is looked at with a search, which takes a second or two. `-by` is for a store that is not in the catalog yet:

```sh
gateway stores check -query "ssd 1tb" ciapc
gateway stores check -query "ssd 1tb" -by tray www.store.example
```

To know if a store is on Tray, look for `tcdn.com.br` in its home page. Use the host that its home page ends at, with or without `www.`.

To add a store, put its entry in the catalog with that answer under `shows`, where its terms are and the day. The tests refuse a store that is `live` with terms that forbid it, or that nobody read. Without an `advice` it cannot be turned on by name.
