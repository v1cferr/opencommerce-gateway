# ADR 0018: Benchmark cases are declarative files with a versioned schema

Status: Accepted (V1C-142)

## Context

The first case was a JSON file that only Go code could check. More needs are
coming, from people who should not have to read Go: other products, and
baskets of groceries. The same cases will judge changes to the gateway, so
they can also be fitted to, without meaning to.

## Options

| Option                      | For                                                        | Against                                                      |
| --------------------------- | ---------------------------------------------------------- | ------------------------------------------------------------ |
| JSON                        | No dependency                                              | No comments, and every offer is written out in full          |
| **YAML with a JSON Schema** | Comments, shared offers, editors check it while one writes | One dependency; numbers and dates can change type on the way |
| CUE                         | Types and constraints in one language                      | A new language for contributors, for a small gain            |
| Go tables                   | Checked by the compiler                                    | Only programmers can add a need                              |

## Decision

- **YAML, checked by JSON Schema 2020-12**, `commercebench/v1`. The parser is
  `go.yaml.in/yaml/v3`, kept by the YAML organization and already among our
  indirect dependencies. The schema demands text for amounts, so an unquoted
  `279.00` is refused instead of losing its cents. Unknown fields, repeated
  keys and second documents are errors.
- **What a schema cannot say, the loader checks:** the pick is on sale, alerts
  exist, every criterion names scenarios that exist, and every scenario is
  needed by a criterion.
- **A case has a version**, which goes up when its right answers change.
  Results of different versions are not compared.
- **Backlog cases state the need and the open questions.** They hold no
  invented requirement, and cannot be run.
- **Three splits:** development, validation and held-out. Only totals of a
  held-out case are shown and kept, and each use is recorded with a reason.
- **Known failures are a list in the repository.** Tests fail on a new
  failure, and on a listed one that passes.
- **Reserved, and refused by the schema:** real estate, travel, mobility and
  services. Each needs its own domain model, and nobody asked for one yet.

## Consequences

- A wrong expectation fails when it is loaded, not silently.
- Nothing stops a determined person from fitting to held-out cases in a public
  repository. Real ones belong in a private folder, written by somebody else.
- A breaking change of the format needs `v2` next to `v1`.
