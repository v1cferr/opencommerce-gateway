# ADR 0021: A list is planned exactly, and a person buys it

Status: Accepted (V1C-142). [ADR 0025](0025-plan-basket-for-agents.md) replaces
"Only the benchmark uses it".

## Context

"Buy what this recipe needs" is not a search for one product. Packs have
sizes, so some must be bought more than once. Delivery, minimum orders and
coupons depend on the whole order. The same thing is sold under many names,
and something close to it may do. Some day the markets may come from a
service such as iFood ([what we found](../research/IFOOD.md)), but none has
given us access yet.

## Decision

- **The plan is arithmetic.** `internal/basket` gets needs, packs with sizes
  and prices, and the terms of each market. It finds the cheapest way to cover
  the list exactly, dividing the needs over up to three markets. A dearer pack
  is taken when it makes the whole order cheaper, because it reaches free
  delivery, a minimum order or a coupon. A test compares it with brute force.
- **Nothing is bought only to spend more.** No pack in a plan can be left out.
  An extra item that would reach free delivery is not proposed, also when it
  would cost less than the delivery: the person did not ask for it.
- **Meaning is separate.** `internal/service` decides which offers fill a
  need, by the words of the title: the name of the product comes first, no
  word that was excluded is there, and the packaging is the one asked for. A
  model can give its opinion instead of the words, as in
  [ADR 0020](0020-inference-budget.md). It never says how much is in a pack.
- **What a title does not say is not assumed.** Without a size, or without the
  packaging that was asked for, the offer is one to check, not one in the plan.
  Prices and stock have to be confirmed, as for one product.
- **Terms of a market come through a port,** `MarketTerms`. A market whose
  delivery or service fee is not known has no total and is not compared.
  Unknown is never zero: a market without fees has to say so.
- **Substitutes are declared by the person,** with what is different. They are
  in no plan until the person agrees (`approved`). When the list cannot be
  filled without them, `if_approved` has the plan that could, and
  `to_approve` what to ask.
- **Recipe, list and packs are three amounts.** A recipe may use 720 ml of a
  litre that the list says to buy, and the market may sell it in packs of
  200 ml. The answer has all three, and what is left. Without an amount to
  buy, the most that the recipe uses is bought.
- **A spoon has no weight of its own.** It depends on the food, so a recipe in
  household measures says what one holds and who says so. Without that it is
  refused. For Brazil, IBGE has
  [a table](https://biblioteca.ibge.gov.br/visualizacao/livros/liv50000.pdf).
- **A person approves.** Each answer says that nothing was bought, reserved or
  put in a cart. There is no code that could do it.
- **Only the benchmark uses it.** It is not in REST or MCP: no real market
  gives us its terms, so every real plan would be without a total.

## How a market such as iFood would fit

Its search is one more provider of offers, and its fees one more
`MarketTerms`. After a person approves, a link would open the cart in its own
app. Nothing in the plan knows which service it is.

## Alternatives considered

- **A solver for integer programs:** a dependency for lists that are small
  enough to try every division.
- **Taking the cheapest offer of each item:** ignores delivery and minimum
  orders, which often decide.
- **Letting a model make the plan:** it would have to be checked by the same
  arithmetic.
- **Choosing substitutes by likeness:** the person would find out at the
  stove.

## Consequences

- A list has up to 14 needs and is split over up to three markets. The longest
  one, with 20 offers of each thing, takes one or two seconds for three markets
  and about nine for 20 markets. It can be cancelled.
- When there are too many packs to try every combination, the plan is still one
  that the markets accept, and the answer says that there may be a better one.
- A market whose minimum order the list does not reach is not used, and the
  answer says why.
- The words of a query may be apart in a title, because brands and "UHT" stand
  between them. So "Leite em Pó Integral 1L" is taken for "leite integral",
  unless the list says that it does not want "pó".
- Stores say that an item is available, not how many there are. The plan says
  so.
- Offers sold by weight at the counter, and "take 3, pay 2", are not
  understood. They are left to check.
- One coupon is used for each order. Rules that a coupon has in small print
  are not known.
- The words that were tried come from two invented lists. How often they are
  right about titles of real markets was not measured.
