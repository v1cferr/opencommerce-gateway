# ADR 0033: each source says what may be kept, and for how long

Status: proposed (2027-01-01, V1C-139)

## Context

The gateway treats every source the same. Terms do not. Shopify lets prices and stock be used for 10 minutes and forbids a standing database. Amazon asks for one hour for offers. Without a rule for each source, adding one of them would break its terms on the first search.

What the gateway keeps today:

| Where                            | What                                                                | For how long                                                                          |
| -------------------------------- | ------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `commerce.offer_observations`    | Each offer that a search or a page returned, whole, when it changed | 180 days (`OCG_OBSERVATION_RETENTION`), and **the latest one of each offer for ever** |
| `commerce.delivery_observations` | The delivery cost to a part of a CEP                                | 180 days                                                                              |
| `commerce.watches`               | The last price and the offer behind it                              | For ever                                                                              |
| `commerce.alerts`                | Prices, before and after                                            | For ever                                                                              |
| Memory                           | Pages of stores, for searches that follow each other                | 10 minutes                                                                            |
| Disk                             | Lists of addresses from sitemaps. No prices                         | Until the next list                                                                   |

A price counts as current for 24 hours, stock for 6 and delivery for 24. After that they are shown as `stale`.

What the sources say. The evidence is in the [integration matrix](../research/INTEGRATION-MATRIX.md), the [platform audit](../research/PLATFORM-AUDIT.md) and [Sources and reach](../research/SOURCES-AND-REACH.md):

| Source                                | May it be kept                                               | How old may it be                                        | Link and attribution                | Rule proposed                                       |
| ------------------------------------- | ------------------------------------------------------------ | -------------------------------------------------------- | ----------------------------------- | --------------------------------------------------- |
| Shopify                               | No standing database, no systematic collection, no benchmark | 10 minutes for price and stock, 24 hours for the rest    | Links as they came                  | `NoStore`, 10 minutes                               |
| Amazon                                | As a cache only                                              | 1 hour for offers in its guide, 24 hours in its policies | Its links                           | `NoStore`, 1 hour                                   |
| Mercado Livre                         | Not to compete with it (7.4). Seen in excerpts only          | 24 hours (5.3)                                           | Not read                            | `NoStore`, 24 hours, until somebody reads the terms |
| Magalu                                | Not said                                                     | Not said: "may change until the order"                   | Not said                            | `NoStore` until it answers                          |
| Awin                                  | For the purposes of the contract. Removed on request         | Not found                                                | Material without changes, its links | Decide with the account                             |
| Brave                                 | No                                                           | -                                                        | -                                   | Not built                                           |
| Lomadee                               | Yes, implied by "sync once a day"                            | One day                                                  | Its links                           | None: as today                                      |
| Nuvemshop and Tray, search for agents | Not said. Copies of the site of Nuvemshop need consent       | Not said                                                 | Not said                            | `NoStore`, until they answer. Already applied       |
| Pages of stores                       | By the terms of each store                                   | Not said                                                 | The address is always shown         | None: as today                                      |
| Melhor Envio                          | Quotes are not stored by the gateway                         | -                                                        | -                                   | None                                                |
| Busca Preço AM                        | Yes, and not for commercial use (CC BY-NC)                   | -                                                        | Attribution                         | Not built                                           |
| Open Food Facts                       | Yes, a database made from it stays open (ODbL)               | -                                                        | Attribution                         | Not built                                           |

## Decision

- **A provider states its rule** in `provider.Info`, next to the address of its terms: `NoStore` and `MaxAge`. Without a rule, everything is as before.
- **The rule is found by the evidence.** Each value already says which provider it came from, so the rule follows the data and not the code that handles it.
- **An offer made from several sources follows the strictest of them,** because parts of all of them are in it.
- **One place writes offers and one decides what is stale,** so the rules are applied there, in the service, and not in each provider or in the database.
- **`NoStore` means that the offer is shown and not written**: no observation, no delivery, no history. `get_offer` does not find it later.
- **A watch does not ask a source that may not be kept,** because it and its alerts keep prices. A watch of a page with such a rule fails and says why.
- **`MaxAge` can only shorten the limits of the gateway.** What is older is shown as `stale`, with its time. It is not hidden.
- **A new source is not turned on before its rule is written,** with the date on which the terms were read.

The code is in `internal/service/rules.go`. The stores that answer agents, on Nuvemshop and Tray, have `NoStore`: [what their platforms say](../research/STORE-TERMS.md) invites agents to search, and does not say if the answers may be kept. So these stores have no price history and no watches. The other sources have no rule, and nothing changed for them.

## Alternatives considered

- **One strict rule for all:** 10 minutes and no database would end the price history and the watches, which most sources do not forbid.
- **Rules in the settings:** an operator could loosen what the terms forbid without reading them. They are facts about a source, and change with a review.
- **Rules in the database, by row:** data that may not be kept would be written first and deleted later.
- **Keeping the part of a merged offer that may be kept:** possible, and it needs the offers from before the merge. Not worth it before there is a source with a rule.

## Not done yet

1. **CommerceBench** has to refuse a source that forbids benchmarks, before one like Shopify is turned on. Nuvemshop and Tray do not speak of them.
2. **Offers that are already stored** stay when a source gets a rule later. They need to be deleted once. No gateway of ours that stores offers had a store of Nuvemshop on.
3. **Links and attribution** are not checked by code. The address and the source go with each offer, and an agent may leave them out.
4. **The latest observation, the watches and the alerts never expire.** See the question below.
5. **A rule for a platform, when one of its pages is read by address.** That page has the provider of pages, and not of the platform, so it is kept as any page.

What an assistant keeps of an answer is out of the gateway's hands. Its clients are told the source and the time of each value.

## Consequences

- Offers of some sources will have no history, and the answer to "was it cheaper before?" will not include them.
- The same offer may be kept today and not tomorrow, when a source with a rule also has it.
- Somebody has to read the terms again from time to time. The code cannot notice that they changed.

## Questions for the maintainer

1. **Nuvemshop and Tray: not kept until they answer.** This is the careful way, and it is what the code does now. It costs the history and the watches of those stores. Going back is one line.
2. **Should the latest observation expire too?** Proposed: yes, after the same 180 days, so that nothing stays for ever because nobody searched for it again. An old offer would then not be found by its id.
3. **Should alerts expire?** Proposed: after the same time.
