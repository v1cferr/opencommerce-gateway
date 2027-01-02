# Stores

The gateway knows some stores by name. They are in one file, [`catalog.json`](../internal/stores/catalog.json), which the gateway has inside and the [NixOS module](REMOTE-MCP.md) reads too.

Three things about a store are kept apart, because each has another answer and another person who gives it:

| Question            | Where                    | Who says it                                                                                                  |
| ------------------- | ------------------------ | ------------------------------------------------------------------------------------------------------------ |
| Can it be read?     | `status` in the catalog  | The gateway, by reading real pages                                                                           |
| May it be used?     | `advice` in the catalog  | A review of its documents, with the evidence in [Store terms](research/STORE-TERMS.md). It is not permission |
| Is it on, **here**? | `OCG_STORES`             | You, who run this gateway                                                                                    |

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

## Live on 2027-01-01

What the offers of a few pages stated, from all over the list of each store. A small sample shows what a store can state, and not how often.

| Store              | Terms       | Offers | Price | Pix | Instalments | Stock | GTIN | Part number | Condition |
| ------------------ | ----------- | ------ | ----- | --- | ----------- | ----- | ---- | ----------- | --------- |
| `bringit`          | `silent`    | 10     | 9     | 0   | 0           | 9     | 0    | 0           | 9         |
| `colombo`          | `silent`    | 10     | 10    | 0   | 0           | 9     | 0    | 10          | 10        |
| `guerra-digital`   | `silent`    | 10     | 10    | 0   | 10          | 10    | 0    | 0           | 0         |
| `havan`            | `silent`    | 10     | 8     | 0   | 8           | 8     | 0    | 0           | 0         |
| `ibyte`            | `not-found` | 10     | 10    | 4   | 0           | 10    | 0    | 10          | 10        |
| `kabum`            | `silent`    | 10     | 10    | 10  | 10          | 10    | 0    | 0           | 0         |
| `oficina-dos-bits` | `not-found` | 10     | 10    | 3   | 0           | 10    | 9    | 0           | 10        |
| `patoloco`         | `silent`    | 9      | 9     | 9   | 0           | 9     | 0    | 0           | 0         |

Delivery was stated by none of them.

`guerra-digital` is on the platform Nuvemshop, whose stores answer searches from agents. The gateway asks that endpoint instead of reading pages: one request gives up to 20 offers with price and stock, and no instalments. Why, and what it never does there, is in [ADR 0029](adr/0029-search-of-the-store.md). To read its sitemap instead, name its host in `OCG_DISCOVERY_STORES`.

## Groceries

No grocery is `live` yet. Two were read with success on 2027-01-01, and neither is ready:

- `sams-club` found milk, condensed milk and cream with price and stock, and then answered 429 in the middle of a list of eight things. The gateway stopped, and said that the list is incomplete.
- `savegnago` states price and stock on its pages. Its terms are on a host that does not let robots in, so [a person has to read them first](research/STORE-TERMS.md#savegnago).

## Look at a store

Read its terms of use first. Then:

```sh
gateway stores check -dir data/discovery kabum          # one of the catalog
gateway stores check -dir data/discovery www.store.example  # or any other, by its host
```

It reads robots.txt and the sitemap, and then up to 20 product pages, one at a time. It ends at the first refusal. The answer says how many pages had an offer and what they stated. The list of a large store takes minutes.

To add a store, put its entry in the catalog with that answer under `shows`, where its terms are and the day. The tests refuse a store that is `live` with terms that forbid it, or that nobody read. Without an `advice` it cannot be turned on by name.
