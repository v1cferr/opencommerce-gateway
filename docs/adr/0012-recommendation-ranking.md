# ADR 0012: Recommendation ranking

Status: Accepted (V1C-143)

## Context

People want to type a product and get the best option plus a short list
of alternatives. "Best value" across different items needs judgment on
specifications, condition, warranty and seller reputation. The gateway
has no data on most of those, and inference is not enabled (V1C-141).
A recommendation must never rest on a value the gateway cannot confirm.

## Decision

`recommend_products` (MCP) and `GET /v1/recommend` (REST) rank with
deterministic rules, named `confirmed_price_v1`:

1. **Eligibility.** An offer can be recommended only when its price
   (Pix or list) and its stock (`in_stock` or `limited`) are both
   `verified` or `corroborated`. With a budget or GTIN, it must also
   satisfy every constraint for certain.
   A budget is compared with the list price, because the Pix price needs a
   payment method the person may not use.
   An offer that does not state the requested GTIN is matched by title:
   - it must have every word of the query, except filler such as "melhor";
   - no accessory word may come before them: "Capa para iPhone 15" is not
     an iPhone 15;
   - no version word may follow the model: a Galaxy S24 FE is not a Galaxy
     S24;
   - a part or a game that names a device or a console is not that device;
   - an offer without a title is only to check.
2. **Grouping.** Offers of the same item, the same GTIN, form one choice.
   The choice is represented by its cheapest merchant and reports how many
   other merchants confirm it and the next price. Offers without a GTIN
   are choices of their own: the gateway does not guess that two listings
   are the same item.
3. **Ranking.** Choices are ordered by confirmed price. Ties go to a
   price confirmed by more sources, then the fresher observation, then
   the id, so the same offers always give the same order.
4. **Output.**
   - The first choice is the `pick`, and the next ones (5 by default, up
     to 20) are `alternatives`.
   - Offers that may be cheaper than the pick but lack confirmation are
     listed under `to_check`, cheapest first, each with the reason. They
     are never recommended.
   - Offers confirmed as out of stock (`unavailable`) and offers of
     something else (`other_products`) are only counted, so they do not
     crowd out the ones worth checking.
5. **Caveats travel with every answer.**
   - The ranking weighs confirmed price only.
   - Shipping is not included.
   - The product was matched by title words, unless a GTIN was given.
   - The answer may be partial, or there may be no source at all.

## Alternatives considered

- **Weighted score (price, stock, seller, freshness):** the weights would
  be arbitrary, and no benchmark exists yet to tune them (V1C-142).
- **LLM judgment of value:** this can weigh specifications, but it costs
  money, is not reproducible and needs the budget guard (V1C-141). It
  stays a future, opt-in layer on top of these rules.
- **Recommending unconfirmed cheaper offers:** this would sometimes be
  right, but it breaks the rule that nothing unconfirmed is presented as
  fact.

## Consequences

- Matching words is not understanding: a title that omits a word of the
  query leaves a good offer out, and an accessory named in an unusual way
  can still pass. The first is preferred to the second, the count shows
  it, and a GTIN avoids both.
- With few confirmed offers, the answer is often "nothing to recommend,
  check these". That is the honest result until more official sources
  are configured.
- Comparing different specifications, such as 8 GB against 16 GB, is
  left to the person or their agent. The caveats say so explicitly.
- `method` versions the rules, so later rankings can be compared against
  this one.
