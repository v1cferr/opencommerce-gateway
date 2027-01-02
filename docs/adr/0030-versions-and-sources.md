# ADR 0030: An unknown name leaves the product open, and a page is one offer

Status: Proposed (V1C-149)

## Context

[ADR 0012](0012-recommendation-ranking.md) tells a model from its versions by
common words, such as "Pro" or "XT". Makers also give versions names of their
own, and those passed for the model itself. No list can have them.

[ADR 0010](0010-entity-resolution.md) merges two sources by GTIN, or by page and
provider variant. An affiliate network gives its own variant to a page that the
gateway also reads, so one offer counted as two whenever a source left out the
GTIN. And two sources that disagreed were a conflict at any distance in time.

## Decision

Versions:

- **The place of a word is the evidence.** An unknown word, or the number of a
  generation, right after the model leaves it open which product it is.
  Colours, connections, units, words that describe products in general, brands
  that the offers state and words of the question are not unknown.
- **Open is an answer.** Such an offer is never recommended. It is in `to_check`
  with the reason, and a caveat says so. The full name, a part number or a GTIN
  settles it.
- **The other offers of the answer are evidence too.** A name that follows the
  model in one title counts wherever another title has it. A number after a name
  without one counts when a plain offer is there as well. An offer with the GTIN
  or the part number of a plain one is the same product. What several brands
  sell under one name is a class, where the rule does not apply.
- **The list in the code is of general words only.** It has no brand, product or
  name of a version. A word that is missing costs a question to the person; a
  wrong one in it would cost a wrong product.

Sources:

- **One page of a store is one offer**, whatever source points to it. The
  address is compared without what only tracks visits. When a source has several
  items on the page, the store's code (`sku`) says which one it is, or they stay
  apart. Different GTINs, codes, sellers and conditions stay apart too.
- **The newer value wins after one hour.** The older one is in `overruled`, with
  its source and time, and a recommendation says that it exists. Within the hour
  they are a conflict, as before.
- **The prices of a source go together.** When its list price is outdated, its
  Pix price and instalments are not current either, unless a newer source
  confirms them.

This changes two points of ADR 0010: the identity of a page, and that no
candidate is picked.

## Alternatives considered

- **A list of versions for each maker:** never complete, and it fits the
  products somebody thought of.
- **Refusing every offer with an unknown word:** it loses the right product
  without a word about it.
- **Asking a model:** it costs money, and the same offers may get two answers.
- **The store's code alone, across pages:** in some platforms the code of a
  product and the code of an option are different numbers that may coincide.
- **The newest value, always:** two reads some minutes apart do not show which
  one is right.

## Consequences

- A right product with a rare adjective after the model waits in `to_check`.
- A version whose title hides its name passes, as does one that a store names
  only after a comma, when no other title shows the name.
- Graphics cards, processors and consoles are as before: what follows their
  model is the name that each card maker gives.
- The hour has no measurement behind it yet.
- The ID of an offer is another one when only one of its sources answers, so its
  history is in two parts. This was already so for offers merged by GTIN.
