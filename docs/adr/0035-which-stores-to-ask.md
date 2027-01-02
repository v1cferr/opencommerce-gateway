# ADR 0035: ask the stores that may have it first, and the others if that is too little

Status: proposed (2027-01-02, V1C-161)

## Context

Each search asked every store that was on. With [23 stores](../research/COMMERCEBENCH-BR.md#measured-on-2027-01-01), most of what came did not fit, and the eight stores on Tray, which share one limit, often did not answer in full.

What it costs to ask a store is not the same for all:

- **A store whose sitemap is read costs nothing when it has nothing.** The gateway looks through the list on disk, and asks for a page only when an address fits.
- **A store that answers searches costs a request each time**, and on Tray one of a limit that all of its stores share. Lomadee costs one of ten a minute. Only here is there something to win.

The catalog says what each store sells, in words such as `hardware`. We compared these labels with the real lists of 14 stores, for 26 questions whose labels one person wrote. Of 82 pairs of a question and a store that had an address for it, **a choice by label misses 32**, and it asks 48 times a store that has nothing. KaBuM is `hardware`, and lists over a thousand office chairs.

The limits that [the review of terms](../research/STORE-TERMS.md) gave for the stores on Tray and Nuvemshop are "only a search that somebody asked for". So their sitemaps are not read, and what they sell is not known in advance.

## Decision

**Evidence decides, and never a label.** `sells` stays what it was: for people who choose stores.

1. **Everybody is asked, unless something says that it is of no use.** Not to know is no reason to leave a store out. Up to three stores are always all asked, and so are those whose search costs nothing.
2. **What a store did not have is remembered, for the same question only.** When nothing in a whole answer may be of the product, the store is not asked first for the very same words, GTIN and part number for 24 hours. Another question is always asked, also one with more words: who has no "redmi 13" may have a "redmi note 13", and a strict search may say no because of one word too many. The words count as the store gets them, so "mouse wireless" and "mouse sem fio" are two questions. With a GTIN or a part number only an empty answer says that the store has nothing, since many do not state these. Who gave something else may have the product in a longer answer, and is asked for that. The gateway keeps the question and the time, in memory only, and nothing of the answer. **The profile for remote agents remembers nothing**, so that one client does not learn what another asked for.
3. **A list is used where a review allows it.** With `"list_too": true` in the catalog, the gateway reads the sitemap of a store that answers searches as well, once a day, and no page. The store is left out when no address has the words. Sizes do not count, since addresses leave them out. A list that is missing, too old or without names says nothing. **No store has this yet.**
4. **A shared limit goes to those who can use it.** A store on Tray takes a search and up to three confirmations. Only as many as the limit can finish are asked first: those whose list has more that fits, and then those that more often had something good.
5. **The others are asked when that is too little.** A merchant counts when it has an offer that could be recommended: the right words, a confirmed price within the limit, and confirmed stock. An offer that is too old to be a pick does not count.
   - **With fewer than two merchants** everybody else is asked, also those that seem to have nothing: what said so may be wrong. Only a store that said no to the same question in the last hour stays out.
   - **With two or more, but fewer than wanted,** only those are asked that may have it, which are the ones that wait for a shared limit. To ask who has nothing in its list, only to reach a number, costs requests and brings nothing.
   - How many are wanted is for [the strategy](#how-far-a-search-goes) to say. For one thing of a shopping list, one merchant is enough.
6. **A list that was wrong is not believed again** until there is a new one: when the second round finds the words in a title of a store whose list did not have them.
7. **The answer says who was not asked, why, and since when that is known**, in `not_asked`, next to `sources`. A recommendation has a caveat too. A watch does not take a store that was left out for one that has nothing: what it has not seen is no news. These are new optional fields, so the MCP contract goes from 1.2 to 1.3, and the strategy to 1.4.

### How far a search goes

Two merchants are the least that can be compared, and no reason to stop. Who asks can choose a `strategy`:

| Strategy             | Merchants wanted | Time of the whole search | Second round    | For                                      |
| -------------------- | ---------------- | ------------------------ | --------------- | ---------------------------------------- |
| `fast`               | 2                | 6 seconds                | At most 3 s     | An answer soon, for few requests         |
| `balanced` (default) | 5                | About 20 seconds         | At most 5 s     | Enough merchants to compare              |
| `comprehensive`      | No end           | About 27 seconds         | 10 s, everybody | Nobody left out, if the limits allow it  |

- **Five is a goal and not a promise.** Merchants are counted by their domain, so two shops of one company are two.
- **`fast` also ends the first round.** What a slow store has read until then counts, its answer is partial, and the store gets no pause for it.
- **No strategy goes over a limit** of a store, a platform or robots.txt. `comprehensive` only waits longer for it, and also asks again who just said no.
- All of it stays below the 30 seconds that the API gives a request.

A store with an open circuit, or whose platform asked for a pause, is handled as before: it is in `sources` with its outcome. It brings nothing, so the second round comes sooner.

The code is in `internal/federation/choose.go` and `past.go`, and what is good for a question in `internal/service/chosen.go`.

## Alternatives considered

- **Take a question with more words as a narrower one,** and leave out who had nothing for the shorter one. This was the first version, and it asked for less. Two rounds of an independent review found ways in which it lost offers that were there. They are tests now.
- **Choose by the labels of the catalog:** see above. Finer labels need more care by hand, for each store, for ever.
- **Classify the question** with a list of words, a model or vectors: it needs a list of products in the code, or costs money, and still has to be compared with labels.
- **Read the sitemaps of the stores on Tray now:** the strongest evidence, and the tests show that it works. It is traffic that nobody asked for, which the limits of the review exclude. It is a decision for the maintainer, for each store.
- **Keep what stores answered,** to learn all that they sell: their platforms do not say if that is allowed ([ADR 0033](0033-a-rule-for-each-source.md)).
- **Leave out stores that do not deliver to the CEP:** no store in the catalog states where it delivers. What is known is where some chains have shops, which is not the same.
- **Stop as soon as there is enough:** faster, and the answer would depend on which store is fast today.

## Measured

See [the measurement](../research/COMMERCEBENCH-BR.md#measured-on-2027-01-02).

## Consequences

- **The first question about something still asks everybody.** What is saved comes when it is asked again, as an agent does that searches and then asks for a recommendation. Until lists may be read, a new question costs as much as before.
- After a restart nothing is remembered.
- With as many merchants as wanted, a store that was left out may have had it cheaper. `not_asked` says so, and nothing else does.
- A question that few stores can answer takes up to 5 seconds more, for the second round.
- All stores are asked in measurements that wait for every store (`Patient`), and with `commercebench coverage -everyone`.

## Questions for the maintainer

1. **May the sitemaps of the eight stores on Tray and of Guerra Digital be read, once a day?** Their robots.txt decides file by file, as always. If yes, somebody adds `list_too` and says so under `why`, for each.
2. **Is `balanced`, with five merchants, the right default?** See [what each strategy brings](../research/COMMERCEBENCH-BR.md#what-each-strategy-brings).
