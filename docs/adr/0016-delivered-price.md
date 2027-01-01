# ADR 0016: Prices delivered to a CEP

Status: Accepted (V1C-142). Amends ADR 0012 (what a budget is compared with)
and ADR 0013 (alerts and what identifies a watch).

## Context

People compare what they pay at the door. An item of R$ 270 with R$ 40 of
delivery is worse than one of R$ 290 delivered for free, and the gateway
preferred the first. Most Brazilian stores do not publish the delivery cost on
the page: it appears after the CEP is typed in a form.

## Decision

- **`price_basis: delivered` with a `cep`** ranks, limits and watches the item
  plus its delivery. `item` stays the default, so existing clients and watches
  do not change.
- **Only a cost that the store states counts.** It is read from schema.org
  `OfferShippingDetails` when it is valid in all of Brazil. A cost for a state
  or for postal codes is left out, because it may not be for this person. Text
  such as "frete grátis acima de R$ 199" is not a cost. Collecting the item in
  the shop is not a delivery. A cost whose name or fields have anything that
  the gateway does not know is left out: it may be a condition or a region.
- **An estimate is shown and never added up as a fact.** Offers with an
  estimated or a missing cost are listed under `to_check` with the code
  `delivery`.
- **Two alerts, so that silence does not hide an offer.**
  - `below_target`: the total is confirmed and within the target.
  - `item_below_target`: the item alone is within the target, and the store
    does not state the delivery. The person has to check it. It is raised
    again only after a check confirmed a price and found no such offer. An
    item that is still within the target, and whose delivery turned out to
    take it over, is such an offer: nothing got cheaper.
- **A watch is identified by kind, target, basis, CEP, part number and
  condition.** The same product for two addresses is two watches.
- **A source that fails is not a price that rose.** While the shop of the
  last price cannot be read, a dearer offer elsewhere changes nothing in the
  watch, so the same price does not alert again when the shop is back. After
  48 hours without that shop, or two checks when they are further apart, the
  watch goes on with the others.
- **The item of `item_below_target` has a time of last sight of its own.** The
  rule above counts from the last confirmed price, and another shop may confirm
  one every day. So the watch stores when a check last found that item. When
  that is 48 hours ago, another item within the target is news, also if it was
  there all along. Each outage longer than that may tell the other item once
  more.
- **A budget is compared with the lower of the list and the Pix price.** ADR
  0012 used the list price. In Brazil the advertised price is mostly the Pix
  one, and `price_kind` says which it is.
- **A price past its `priceValidUntil` is `stale`.**
- **The CEP is personal.** It is stored with the watch and nowhere else.
  Watches show it as `13560-***`. The answer to a search repeats it in
  `destination_cep` to the client that has just sent it, and it is removed
  before offers are recorded. Benchmark results keep it masked.
- **The history of deliveries knows the area, not the CEP.** What a shop
  states goes to a table of its own with the destination as `13560-***`, and
  the database refuses a whole one. `price_history` lists each destination
  apart. A hash was not used: there are few enough CEPs to try them all. Two
  CEPs of one area share a history, which is right only while the costs that
  count are valid in all of Brazil. A source that states them by CEP needs
  another answer first.
- **A cost that is not stated is unknown, never zero.** It is kept only after
  the shop has stated one to that destination, as the moment when it stopped.

## Alternatives considered

- **Adding the carrier's estimate (Melhor Envio):** it needs the origin,
  weight and size of the parcel, which stores do not publish. Inventing them
  would invent the price.
- **Typing the CEP in the store's form:** it means calling internal endpoints
  of the store, which none offers to robots.
- **Raising `below_target` for the item alone:** it would promise a total that
  nobody confirmed.

## Consequences

- With most stores today the answer is "the item costs this, check the
  delivery". That is a limit of the sources, and the answer says so.
- Going back to the old schema stops the watches that it cannot represent.
