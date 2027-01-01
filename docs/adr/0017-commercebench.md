# ADR 0017: CommerceBench-BR runs the gateway itself

Status: Accepted (V1C-142)

## Context

A benchmark with its own copy of the wiring measures the copy. Real stores
change every hour, and their pages are not ours to publish. CI must not depend
on them.

## Decision

- **One wiring.** `internal/app` builds the use cases from the configuration
  for the gateway, for its end-to-end tests and for the benchmark. Only the
  network and the clock can be replaced.
- **Three modes over the same code:**

  | Mode          | Stores                        | Network | Where it runs       |
  | ------------- | ----------------------------- | ------- | ------------------- |
  | deterministic | Invented, with a known answer | None    | CI, on every change |
  | live          | Real, chosen by the operator  | Yes     | By hand, on purpose |
  | replay        | Pages kept by a live run      | None    | By hand, repeatable |

- **Live has a price.** It does not start without a list of stores and a
  request budget, waits at least 5 s between any two requests to one store, and
  keeps every page with its hash and time. It never uses a paid service.
- **Kept pages stay private.** The folder is readable by its owner only and
  carries its own `.gitignore`. Public tests use invented stores.
- **Finding and being told are counted apart.** Pages given in the case are
  read, and reported as pointed to.
- **People judge blindly.** The review sheet has each page once, in random
  order, without the engine, query or rank. Which answer came from where is in
  another file. The tool fills no answer in.
- **Metrics are counts, not percentages, where the totals are small.**

## Consequences

- One case and a handful of stores show that the path works. They say nothing
  about how good the gateway is in general, and no such claim is made.
- A new product needs a file, not code. Its format is in [ADR 0018](0018-benchmark-cases.md).
