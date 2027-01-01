# ADR 0024: A cart needs a person

Status: Proposed (V1C-136). It adds to [ADR 0021](0021-baskets.md).

## Context

A plan says what to buy and where. Filling the cart by hand is the boring part
that is left. It is also the first thing that the gateway would change outside
itself: a wrong cart can become a wrong order.

Of the services that we read, only the
[official MCP of iFood](../research/IFOOD.md) offers a cart to programs. It
gives permission to fill a cart together with permission to order, so the limit
has to be ours. Community projects fill carts with a copied session or a
logged-in browser, and we do not.

## Decision

- **Nothing real yet.** What is proposed is built and tested against an
  invented market. A real one needs its own record, after its owner agreed in
  writing and the maintainer said yes.
- **Three steps, and the second belongs to a person.**
  1. The gateway makes a proposal: market, packs, prices, delivery, total,
     substitutes, what is missing, and until when it holds.
  2. A person reads it and approves exactly that, in a page of the gateway and
     not through the agent. What an agent says about a person is not an
     approval.
  3. The gateway checks prices and stock again and prepares the cart. Anything
     dearer, missing or different ends it, and there is a new proposal.
- **An approval is for one proposal:** it names its hash, serves once and ends
  after some minutes.
- **Substitutes are approved one by one,** as in ADR 0021. A rule that a person
  wrote down, such as "any brand of sugar", may approve its own kind.
- **It stops at the cart.** A link opens it in the app or site of the market,
  where the person reviews and pays. The gateway does not order, pay, reserve
  or choose a means of payment, and does not ask for bank data.
- **Tools that could are refused in code:** the client of a market has a list
  of operations that it may call, and ordering and paying are not on it. A
  sentence in a prompt is not a limit.
- **Only access that the owner offers.** No session of a person, copied token,
  internal address or browser that fills a cart.
- **Off by default,** and apart from the tools that only read, so that a client
  can be given those alone. Each proposal, approval and change is written down,
  without personal data.

## Alternatives considered

- **Approval in the chat:** an agent that misunderstood, or that a page fooled,
  could write it.
- **Only a list to copy:** safe, and it stays as the answer for every market
  without an official cart.
- **Asking again for each item:** people stop reading.

## Consequences

- With the access we have today, there is no market for it. The list to copy is
  what a person gets.
- The approval page is the first page of the gateway that changes something. It
  needs its own row in the [threat model](../THREAT_MODEL.md) before it is
  built.
- Payments stay out. V1C-147 studies them, without code.
