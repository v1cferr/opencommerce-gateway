# ADR 0025: Agents can ask for the plan of a list

Status: Proposed (V1C-148). It replaces one point of
[ADR 0021](0021-baskets.md): "Only the benchmark uses it".

## Context

The plan of a shopping list was kept out of REST and MCP because no real market
tells us its fees, so every real plan would be without a total. That is still
so. But a plan without a total already says what to buy, how many packs, which
market has the most of the list and what is missing. Without it an agent
searches item by item and does this arithmetic itself.

A list also asks for much more than one search. The API gives a request 30
seconds, and a store is asked for one page a second.

## Decision

- **`plan_basket` over MCP, and `POST /v1/baskets/plan`.** Both are read-only
  and always there, like search. It is a `POST` because a list does not fit in
  an address, and because the CEP stays out of it.
- **No fee, no total, and the answer says why.** `best` is absent, each market
  has its `problems`, and a caveat repeats it. Markets are then listed by what
  they have of the list and by the price of the items, which is described as not
  being the total.
- **A substitute needs the person.** The answer has it under `to_approve`. The
  agent asks, and calls again with `approved`. The gateway cannot know whether
  an agent really asked. What limits the damage is that nothing can be bought.
- **A list has 25 seconds.** Three quarters are for searching. What was not, or
  not fully, searched for by then is named in `incomplete`, and the rest is
  planned. Pages of stores are kept for ten minutes, so the same list asked
  again soon gets further, and a caveat says so. It does not say so when a
  source refused: asking again would not help. A plan that is still not ready is refused with 422,
  which says to ask for less. Measurements have no such limit.
- **The whole list is checked before any store is asked.** It has up to 14
  needs, each with up to 5 substitutes and 30 excluded words, and every text has
  a limit. An answer shows up to 10 markets, and for each need 5 offers to
  check, besides those that only a model rejects.
- **Searches in a row are not refused for stores with a list of pages.** A
  search looks through a file that the gateway has. What costs the store
  something are the pages, and these stay at one a second. Up to four searches
  may want a page of a store at the same time, and one more is refused at once.
  The rule of [ADR 0009](0009-federated-discovery.md), to refuse and not to
  queue, so has a short queue as its exception: an ordinary search may wait for
  a few pages of others.

## Alternatives considered

- **Waiting until a market tells its fees:** an agent would go on without the
  part that already works, and nobody would learn what is missing.
- **Adding up the items as if it were a total:** it would be taken for what is
  paid.
- **A job that is asked for later:** complete answers for long lists, but it
  needs state, and `gateway mcp` has no database. Reconsider if most lists end
  incomplete.
- **Searching for several things at the same time:** a store is still asked for
  one page a second, so every need would end half searched, and not some of
  them whole.

## Consequences

- Until a market tells its fees, real answers have no `best`, and no
  `if_approved` either. The person sees what to agree to, but not for how much.
- A store that needs four pages for each thing gets through about four things
  in one call. Longer lists take several.
- Lomadee allows 10 requests a minute, and the gateway never queues at that
  limit. For a list it answers for the first thing, and the others are
  `incomplete`.
- It was tested with invented markets. No real grocery store is connected, so
  how well it works with real titles is not known.
