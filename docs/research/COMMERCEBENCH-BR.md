# CommerceBench-BR

Research question: does a regionalized multi-provider, evidence-grounded pipeline improve useful commercial search precision over generalist systems in Brazil?

It is not answered yet. There is one case, no comparison with other systems and no human review. What exists shows that the path works from a person's words to an alert, and measures it. Why it is built like this: [ADR 0017](../adr/0017-commercebench.md).

## The first case: OCB-BR-HW-001

A person wants a Razer DeathAdder V3, the wired one, black, new, part number `RZ01-04640100`, delivered to São Carlos, SP, for less than R$ 300 in total. The case is [a JSON file](../../benchmarks/commercebench-br/cases/OCB-BR-HW-001.json), and uses a public CEP of the city, not anybody's address. It has:

- three ways to ask: with the part number and the delivered price, with the part number and the item's price, and with words only;
- 19 scenarios (22 days) of invented stores with a known answer: totals just under, at and over the target; other models, an accessory, a used one; sold out, expired and contradictory prices; delivery not stated, or stated for another place; a coupon, instalments, a duplicate; a price that rises and falls again; a store that is down; a page that gives orders;
- one page that was pointed to. Reading it says nothing about discovery, and it is reported apart.

## Run it

```sh
nix develop

# Invented stores, offline. Exits with an error when a scenario fails.
go run ./cmd/commercebench run

# Real stores: read their terms first. Pages are kept in the folder.
export OCG_BENCH_CEP=...   # optional: a real CEP, never written to the repository
D=data/commercebench/OCB-BR-HW-001/$(date +%F)
go run ./cmd/commercebench run -mode live -dir "$D" -max-requests 100 \
  -stores www.kabum.com.br,patoloco.com.br

# The same pages again, offline, for example after changing the extraction.
go run ./cmd/commercebench run -mode replay -dir "$D"

# A blind sheet for a person, and what the person said.
go run ./cmd/commercebench review -dir "$D"
go run ./cmd/commercebench score -dir "$D"
```

The scenarios also run through the whole process, with MCP, the scheduler, PostgreSQL, REST and restarts: `TestReferenceCaseEndToEnd` in `cmd/gateway`, part of the integration tests.

## What a live run keeps

The folder is private to its owner and never goes to Git.

| File                       | Content                                                                              |
| -------------------------- | ------------------------------------------------------------------------------------ |
| `manifest.jsonl`, `pages/` | Every answer of every store: address, status, time, SHA-256 and the body as received |
| `pages.json`               | Metadata of each page: title, canonical address, OpenGraph, JSON-LD, microdata       |
| `lists/`                   | The stores' lists of pages                                                           |
| `result-*.json`            | Offers with evidence for each field, extractor version, code revision and metrics    |
| `truth.json`               | Optional. What is known about pages, and whether an assistant or a person judged it  |
| `review.csv`               | The blind sheet                                                                      |
| `review-key.json`          | Who said what. Not to be opened before the sheet is filled in                        |

## Metrics

- **Automatic, with a known truth:** P@1, P@5, recall@5 and nDCG@5 over questions that have an answer; abstention over those that have none; entity precision, recall and F1; accuracy of price, stock, delivery, delivered total and instalments; alerts right, false, missed and repeated.
- **Automatic, always:** sources that answered, time per query (p50, p95), time to the first useful answer, requests, paid requests, memory and CPU. In a live run the time includes the pauses between requests.
- **Human:** whether it is the exact product, the price, stock and delivery are right, the seller can be trusted, it is useful, they would buy it, a better option was missed and time was saved. They are never mixed with the automatic ones.

RVP@K, the count of the first K results with a relevant, verified offer and verified delivery, is a proposal and is not computed yet.

## Known limits

- Words alone recommend a used item when the person does not ask for a new one, and cannot tell a page whose title names one model and whose part number is of another.
- A title that leaves out a word of the question, such as "mouse", is not matched.
- One case and few stores allow no conclusion about quality in general.

## Next

About 30 queries, then 200: exact products, several constraints, delivery, compatibility, ambiguity and hostile input, with other categories. Then the same questions to other systems, close in time, with versions, costs and failures recorded, and blind human judgment.

References to verify before use:

- <https://github.com/wbsg-uni-mannheim/WebMall>
- <https://github.com/wbsg-uni-mannheim/WebMall-Interfaces>
- <https://github.com/amazon-science/esci-data>
- <https://github.com/princeton-nlp/webshop>
