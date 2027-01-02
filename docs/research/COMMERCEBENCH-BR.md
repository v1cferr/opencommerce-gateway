# CommerceBench-BR

Research question: does a regionalized multi-provider, evidence-grounded pipeline improve useful commercial search precision over generalist systems in Brazil?

It is not answered yet. There are six product cases and two lists to buy, no comparison with other systems and no human review. What exists shows that the path works from a person's words to an alert, and measures it. Why it is built like this: [ADR 0017](../adr/0017-commercebench.md) and [ADR 0018](../adr/0018-benchmark-cases.md).

## Cases

Each case is one real need of a consumer in Brazil, in [a YAML file](../../benchmarks/commercebench-br/cases) checked by [a versioned schema](../../benchmarks/commercebench-br/schema/v1/case.schema.json). `commercebench list` shows them all. A case in the backlog has the need and the questions that keep it from being ready.

A ready case has the ways to ask for the product, invented markets with a known answer, and acceptance criteria. Each criterion names the scenarios that prove it, or says that it needs real stores or a person.

**OCB-BR-HW-001**, the first one: a Razer DeathAdder V3, the wired one, black, new, part number `RZ01-04640100`, delivered to São Carlos, SP, for less than R$ 300 in total. It uses a public CEP of the city, not anybody's address, and has 19 scenarios (22 days).

**OCB-BR-HW-007** checks that the gateway did not learn the first one by heart: another product, brand and kind of name. It was written before the gateway ran on it, and found a mistake: "2000GB" was not read as "2TB". It was a validation case until somebody who was changing the gateway saw it: [see below](#a-validation-case-that-was-seen). **OCB-BR-HW-009** repeats it with another product, and the gateway was fixed against that one.

**OCB-BR-HW-010** asks for a mouse by its name alone, where the maker gives the versions names of their own. The maker and the names are invented, so that nothing can be learned by heart.

**OCB-BR-HW-011** is for validation, in a category that no other ready case has. An assistant that had not read the matching code wrote it, and committed the right answers before the gateway ran on it. On 2027-01-01 it passed 12 of 17 scenarios. The other five are known failures. Whoever changes the gateway should not open the case: its scenarios have names that do not say what is in them.

**OCB-BR-HW-012** asks for a graphics card that exists and is sold out, after a real mistake: a store had it, and the answer read as if nobody did. Its days take the page off the list of the store and bring it back. A step can say which pages have to be shown as sold out, whatever the way to ask.

**OCB-BR-GROCERY-001** is a list: condensed milk, cream in a can, milk, eggs, sugar and Nescau, for a frozen dessert. The gateway plans in which market to buy all of it for the least money, with pack sizes, delivery, minimum orders and coupons. The amounts are of a real recipe. Spoons of sugar and Nescau are turned into grams with the table of household measures of IBGE, and cream in a carton waits for the person to agree. **OCB-BR-GROCERY-009** is another list, for validation, written before the gateway ran on it. Lists run in invented markets only: no real one tells us its fees yet ([ADR 0021](../adr/0021-baskets.md)).

### What each case may be used for

| Split         | May be used to                            | Shows                                           |
| ------------- | ----------------------------------------- | ----------------------------------------------- |
| `development` | Change the gateway                        | Everything                                      |
| `validation`  | See whether a change holds for other data | Everything, but no change is made to fit it     |
| `held_out`    | Judge a release                           | Totals only, and each use is kept with a reason |

A mistake found in a validation case is fixed against a new development scenario with another product. Pages of real stores have a split too (`-capture-split`), and the stricter of the two counts: a held-out case needs its `-reason` to be replayed, run live or recorded by hand as well. Those of 2026-12-31 were used to build the extraction, so they are development data. There is no held-out case yet, only held-out requests of the pilot: the author of the gateway should not write them. They can be kept in a private folder and used with `-cases`.

[known-failures.yaml](../../benchmarks/commercebench-br/known-failures.yaml) lists what fails today. CI fails when something else fails, and when something listed there passes.

### A validation case that was seen

On 2027-01-01 an agent that was changing how titles are matched (#79) printed the validation case OCB-BR-HW-007 by accident, and said so.

- **What it changed:** nothing that can be measured. The case passes all of its 6 scenarios with the gateway before that change (`3951181`) and after it.
- **What it did not touch:** the pilot. Its requests, its answers and the pages for the blind review are other files, which were written before and not read.
- **What was decided:** a case that the author of a change has read no longer shows that the change holds for other data. So it is a `development` case from that day on, where it still guards against going back. Results of it from before #79 stay valid as validation; later ones are not.
- **What replaces it:** OCB-BR-HW-011, for another kind of product, written by an assistant that saw neither this case nor the code that matches titles.

If it happens again: say it, compare the results before and after, move the case to `development`, and have a new one written in the same way.

### From a real mistake to a scenario

1. Keep the pages: a live run does it.
2. Write a scenario with the same mistake in an invented store, in a development case. `regression_of` says what was seen, where and when. Do not copy text of the store.
3. See it fail, then fix the gateway.

## Strategies

| Strategy | What                                                  | State                                                                                  |
| -------- | ----------------------------------------------------- | -------------------------------------------------------------------------------------- |
| A        | Go, deterministic                                     | Runs                                                                                   |
| B        | Go and Playwright                                     | Not built: [ADR 0019](../adr/0019-browser-worker.md)                                   |
| C        | Go, Browser Use and the Anthropic API                 | Not built: [ADR 0019](../adr/0019-browser-worker.md)                                   |
| D        | Go and inference to resolve meaning                   | Runs, from kept answers; not measured yet: [ADR 0020](../adr/0020-inference-budget.md) |
| E        | Local models                                          | Outside the MVP                                                                        |
| F        | Assistants of others, asked by hand and close in time | Answers are recorded                                                                   |
| G        | A person searching, with a clock                      | Answers are recorded                                                                   |

## What more stores bring

`commercebench coverage` asks the same questions to sets of stores of the [catalog](../STORES.md) and compares them: offers read and unique ones, merchants that compete for a question, recommendations, requests, time, and how often each store answered in full. Each page is asked for once, and a later set gets it from memory after the time that it took. So both see the same prices, and a store is not asked twice. It does not say whether an offer is the right one: a person does, or a case with a known answer.

```sh
bench coverage -dir "$DATA/coverage" -max-requests 400 \
  -stores first=kabum,patoloco -stores all=kabum,patoloco,bringit
```

`-everyone` is `-stores` with every question going to all of them, as before [ADR 0035](../adr/0035-which-stores-to-ask.md). Each run keeps the answers of the stores in `-dir`, and `-replay FILE` gives them again in place of `-max-requests`: no store is asked, and the time that they took is waited. What a run gave up on was not kept, and the command says how often that was missing.

`-dir` comes first. The questions are in [coverage.txt](../../benchmarks/commercebench-br/coverage.txt), and the result stays in the private folder: it has prices of stores.

### Measured on 2027-01-01

The 12 questions of that file, asked live once, with 303 requests in all. "First" is KaBuM and Patoloco, which the remote profile has on. "Reviewed" adds Bringit, Colombo, Havan, iByte and Guerra Digital. "All" adds eight stores on VTEX and eight on Tray: every store that [the review of terms](STORE-TERMS.md) advises, except the supermarkets, which sell nothing of what was asked. No store was turned on for anybody.

| What                                                   | First, 2 stores | Reviewed, 7 stores | All, 23 stores    |
| ------------------------------------------------------ | --------------- | ------------------ | ----------------- |
| Questions with a recommendation                        | 8 of 12         | 9 of 12            | 9 of 12           |
| Questions where two or more merchants compete          | 3 of 12         | 6 of 12            | 7 of 12           |
| Offers read, raw                                       | 73              | 201                | 910               |
| Offers, unique                                         | 73              | 206                | 853               |
| Offers that fit, with price and stock confirmed        | 62              | 83                 | 100               |
| Merchants with any offer                               | 2               | 6                  | 18                |
| Requests to stores                                     | 81              | 157                | 277               |
| Time of an answer, median and worst                    | 8.4 s and 9.5 s | 8.5 s and 15.5 s   | 10.0 s and 15.4 s |
| Recommendations whose store the first set did not have | -               | 4                  | 4                 |

**More stores help, and not all of them do.**

- **The five reviewed stores bring most of the gain.** Three recommendations got cheaper, by 6%, 14% and 22%, and one question got its first. They are other products, and nobody judged if they are better.
- **The stores on VTEX help with what the first ones do not sell.** For an air fryer the offers that fit went from 1 to 5, and the merchants from 1 to 3. For hardware they added almost nothing.
- **The stores on Tray gave no recommendation here.** They gave most of the offers that were read, and few of them fit. With eight of them on, the shared limit of the platform ended their part of several questions: they answered in full 5 to 9 times of 12. So answers say that they are partial, and the median grew by 1.5 s. Twelve questions in a row is more than a person asks.
- **Bringit, Brastemp, Dimensional, Poloar and Andaraki had nothing for any question.** They cost nothing when their list of pages has nothing that fits, except Andaraki, which uses the limit of Tray.
- **Seven questions did not change,** among them the one with an exact model and the one whose product nobody had.

So the next step is not one more store: it is to **ask only the stores that sell what the question is about**. The catalog says what each sells, and nothing used it then. What came of it is [below](#measured-on-2027-01-02).

On that day the raw offers were counted in the first of two calls for each question, and the unique ones in the second, which also had what stores answered late or under their limit. So the raw numbers of "reviewed" and "all" are too low. The command counts both in the same call now.

### Measured on 2027-01-02

What choosing the stores of a question is worth ([ADR 0035](../adr/0035-which-stores-to-ask.md)). The same sets of 2, 7 and 23 stores, asked live once, with 289 requests in all. The 13 questions are 11 of the 12 above, without the television, which takes the most requests, and two that other stores sell: running shoes and a notebook for school. "Everyone" asks all 23 stores each question, as before, and "chosen" has the same 23. The pages of the day before were not kept, so that run could not be repeated offline.

| What                                                   | First, 2 stores | Reviewed, 7 stores | Everyone, 23 stores | Chosen, of 23 stores |
| ------------------------------------------------------ | --------------- | ------------------ | ------------------- | -------------------- |
| Questions with a recommendation                        | 7 of 13         | 8 of 13            | 9 of 13             | 9 of 13              |
| Questions where two or more merchants compete          | 3 of 13         | 5 of 13            | 6 of 13             | 6 of 13              |
| Recall: offers that serve, of those that any set found | 55 of 101       | 70 of 101          | 96 of 101           | 101 of 101           |
| Precision: unique offers that serve                    | 55 of 65        | 70 of 185          | 96 of 1,040         | 101 of 914           |
| Merchants that fit, summed over the questions          | 10              | 16                 | 22                  | 24                   |
| Answers that are partial                               | 1 of 13         | 1 of 13            | 11 of 13            | 3 of 13              |
| Stores on Tray: answers in full, of those asked for    | -               | -                  | 54 of 104           | 53 of 64             |
| Requests to stores                                     | 72              | 138                | 245                 | 242                  |
| Requests when each question comes again at once        | 0               | 6                  | 78                  | 32                   |
| Time of an answer, median and worst                    | 0.7 s and 9.0 s | 8.4 s and 17.1 s   | 10.0 s and 17.1 s   | 8.4 s and 17.1 s     |

An offer serves when its title has the words, and its price and stock are confirmed and within the limit. **Nobody judged if it is the right one.** Recall is against what these sets found together, and not against all that the stores sell.

- **No question lost its recommendation, and no offer that serves was lost.** The five that only "chosen" found are SSDs of three stores on Tray. Everyone asked these stores too, but got a partial answer: eight searches at once leave too little of the limit for the confirmations.
- **The gain is in the shared limit, and not in the number of requests.** The stores on Tray answered in full 53 of 64 times instead of 54 of 104. So the same work gave an answer without failures, and the median time went back to that of 7 stores.
- **A question that comes again costs less than half.** (Measured before the rule was made stricter: what a store had nothing for now counts for the very same question only.) That is an agent that searches, and then asks for a recommendation.
- **A new question costs as much as before.** The limits of the review do not allow to read the lists of the stores on Tray, so nothing says in advance what they sell, and most of what they answer still does not fit. Stores were left out 41 times of 299: 31 for the shared limit, and 10 because they had nothing before.
- **The second round** is why some questions took more requests than before, and the school notebook 15.0 s instead of 10.4 s.

The run was repeated from the answers that it kept, with the two sets in the other order: 100 of 100 for "chosen" and 96 of 100 for "everyone", 8.5 s and 10.0 s. Of what it asked for, 13 answers had been given up on and were not there. Thirteen questions in a row, each asked twice, use more of a limit than a person does.

**With lists, in invented stores.** The tests have 15 stores of seven kinds and questions about things that the 12 do not have, among them one that only a store without a list has, and one that a list leaves out. With the lists, 9 questions took 66 requests instead of 95, and found the same 15 of 15 offers. With the limit of Tray on, they took 52 instead of 59 and found 10 of 10 instead of 7. Without lists, ten questions took 98 instead of 105, and the same ten again 35 instead of 92. This shows that the rules do what they say. It does not say how often real questions are like these.

**Labels would have lost offers.** Of 82 pairs of a question and a store whose real list had an address for it, from 26 other questions and 14 stores, a choice by `sells` of the catalog misses 32, and asks 48 times a store that has nothing. One person wrote which labels fit which question.

### What each strategy brings

[How far a search goes](../adr/0035-which-stores-to-ask.md#how-far-a-search-goes) is for who asks to choose. The same 13 questions and the same 23 stores, four times, offline, from the answers that the live run of 2027-01-02 kept. No store was asked again. Where the four differ, the table has the lowest and the highest.

| What                                                | First, 2 stores | `fast`          | `balanced`       | `comprehensive`   | Everyone          |
| --------------------------------------------------- | --------------- | --------------- | ---------------- | ----------------- | ----------------- |
| Questions with a recommendation                     | 7 of 13         | 9 of 13         | 8 to 9 of 13     | 8 to 9 of 13      | 9 of 13           |
| Diversity: questions with two merchants or more     | 3 of 13         | 6 of 13         | 6 of 13          | 6 of 13           | 6 of 13           |
| Diversity: questions with five merchants or more    | 0 of 13         | 2 of 13         | 2 of 13          | 1 of 13           | 1 of 13           |
| Relative recall: of 99 to 101 offers that any found | 54% to 56%      | 70% to 76%      | 100%             | 95% to 97%        | 95% to 97%        |
| Precision: offers read whose words and stock fit    | 85%             | 8% to 10%       | 12% to 14%       | 7% to 9%          | 7% to 8%          |
| Availability: answers with every store in full      | 12 of 13        | 2 of 13         | 5 of 13          | 3 to 4 of 13      | 2 of 13           |
| Requests, for a new question                        | 74              | 163 to 165      | 268 to 271       | 282 to 283        | 259 to 260        |
| Requests, when it comes again at once               | 0               | 65 to 70        | 28 to 31         | 83 to 84          | 80 to 83          |
| Time of a new question, median and worst            | 2.2 s and 9.0 s | 3.3 s and 6.2 s | 8.6 s and 17.3 s | 13.1 s and 20.8 s | 10.0 s and 17.2 s |
| Time when it comes again at once, median of one run | 0.3 s           | 2.6 s           | 1.9 s            | 12.0 s            | 9.5 s             |

- **`balanced` is the one to have by default.** It found everything that any other did, in less time than asking everyone. That it found more than `comprehensive` is no merit of its rules: asking all stores at once uses up the limit of Tray before the offers are confirmed.
- **`fast` is worth its loss only to who is in a hurry.** It gives up a quarter of the offers for an answer in a third of the time, and recommended as often. It also leaves the most to ask again.
- **`comprehensive` brought nothing here.** With the limits as they are, it waits longer for the same. It stays for a question where nobody may be left out, and it is the one to drop if that never comes.
- **Five merchants are rarely there.** Two questions of 13 reached them, whatever the strategy. What is missing is stores that sell the thing, and not stores that are asked.
- **The questions are few, and the answers are of one day.** The four runs show how much the timing changes the result, and nothing of how other questions would do. Each process lacked up to 15 answers that the live run had given up on, so all of these numbers are a little low. Counts and times of each run are in [2027-01-02.json](../../benchmarks/commercebench-br/coverage/2027-01-02.json), without prices, titles, sellers or addresses.

**What these words mean here,** so that nobody reads more in them:

| Word                             | Here                                                                                                                                                                                     |
| -------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Cold                             | The gateway just started, and has no lists of products. Reading them takes minutes, and searches say `error` for a store until then. It was not part of any time above                   |
| Warm                             | The lists are on disk, and the pages are not. This is what was measured                                                                                                                  |
| New question, and repeated       | The first time, and the very same one right after, when the gateway knows which stores had nothing. Pages and prices are always read again                                               |
| Relative recall                  | Of the offers that any set found. What no set found is not in it                                                                                                                         |
| Recall with an independent truth | Only the invented stores have one: 15 of 15 offers in the tests, and the [cases](#cases) of `commercebench run`. For real stores nobody knows all that they sell                         |
| Precision                        | The title has the words, and price and stock are confirmed. Nobody judged if it is the right product: that is the precision of identification, which only cases with a known answer have |
| Availability                     | Stores that answered in full                                                                                                                                                             |
| Diversity                        | Merchants by their domain, with an offer that fits                                                                                                                                       |

`OCB-BR-HW-011` is still a [known failure](../../benchmarks/commercebench-br/known-failures.yaml), and no strategy changes that.

## Run it

```sh
nix develop
alias bench='go run -buildvcs=true ./cmd/commercebench'   # so that results name their commit

bench list                       # or: -domain, -category, -split, -status
bench strategies

# Invented stores, offline and free. An unknown failure is an error.
bench run                        # every ready case, except the held-out ones
bench run -case OCB-BR-HW-001
bench run -category components
bench run -split held_out -reason "release 0.1"

# Real stores: read their terms first. Pages are kept in the folder.
export OCG_BENCH_CEP=...   # optional: a real CEP, never written to the repository
# Outside the repository: git deletes the ignored files of a worktree with it.
DATA=${XDG_DATA_HOME:-$HOME/.local/share}/opencommerce-gateway
D=$DATA/commercebench/OCB-BR-HW-001/$(date +%F)
bench run -case OCB-BR-HW-001 -mode live -dir "$D" -max-requests 100 \
  -stores www.kabum.com.br,patoloco.com.br

# The same pages again, offline, for example after changing the extraction.
bench run -case OCB-BR-HW-001 -mode replay -dir "$D"

# Two results: before and after a change, or two strategies.
bench compare old.json new.json

# The same need, met by a person or by another assistant. The first time it
# writes a sheet to fill in; the second time it reads the sheet.
bench record -case OCB-BR-HW-001 -strategy G -dir "$D"
bench record -result "$D/result-replay.json" -human-minutes 3 -interventions 0

# A blind sheet for a person, what the person said, and everything together.
bench review -dir "$D"
bench score -dir "$D"
bench report -dir "$D" > "$D/report.md"
```

The scenarios of the first case also run through the whole process, with MCP, the scheduler, PostgreSQL, REST and restarts: `TestReferenceCaseEndToEnd` in `cmd/gateway`, part of the integration tests.

### With a model

Strategy D is the same gateway, with a model that says which titles are the product. It uses kept answers. New ones cost money and are asked for only with an amount, after the maintainer agreed to it:

```sh
export OCG_ANTHROPIC_API_KEY_FILE="$PWD/secrets/anthropic_api_key"  # made for this project only
export OCG_INFERENCE_LEDGER="$DATA/inference/ledger.jsonl"          # one file for every worktree
# Once. A missing ledger is an error, not a new budget, and its limits hold for every run.
bench ledger -new "$OCG_INFERENCE_LEDGER" -total-limit-usd 10 -day-limit-usd 3
bench ledger                                                        # what was spent, and out of how much

bench run -strategy D -case OCB-BR-HW-007 -dir "$D" -spend-up-to-usd 2.00
bench run -strategy D -case OCB-BR-HW-007 -dir "$D"                 # again, offline and free
bench run -case OCB-BR-HW-007 -dir "$D"
bench compare "$D/result-deterministic.json" "$D/result-deterministic-D.json"
```

`-model`, `-effort`, `-max-calls` and `-day-limit-usd` narrow it further. The result has the model, the tokens and the cost. A question that comes back in a run counts once, and a kept answer counts what it cost when it was new. It counts the time it took then, too. Kept answers are in `inference/answers`, in the same data folder.

A failure of strategy D does not fail the command: it is what is being measured.

## Pilot

Thirty requests of a person in Brazil, in their words: exact products, versions that look alike, what fits what, a budget, units, ways to pay, stock, delivery, lists for a market, substitutes and requests that leave something open. What is right is not written down. The gateway answers from pages of real stores, and a person judges the offers.

| Set           | Requests | Where it is                                                                                 |
| ------------- | -------- | ------------------------------------------------------------------------------------------- |
| `development` | 10       | [development.yaml](../../benchmarks/commercebench-br/pilot/development.yaml)                |
| `validation`  | 10       | [validation.yaml](../../benchmarks/commercebench-br/pilot/validation.yaml)                  |
| `held_out`    | 10       | Only on the maintainer's machine. An assistant that had not read the matching code wrote it |

Every strategy answers from the same pages, kept once:

```sh
P=$DATA/commercebench/pilot/$(date +%F)/development

# Once, free: real stores, one request every 10 seconds to each. Read their terms first.
bench pilot capture -set benchmarks/commercebench-br/pilot/development.yaml -dir "$P" \
  -max-requests 400 -stores www.kabum.com.br,patoloco.com.br -refresh 30m

bench pilot run -dir "$P"                                         # A, offline
bench pilot run -dir "$P" -strategy D -estimate                   # what D would ask, and its price at most; asks nothing
bench pilot run -dir "$P" -strategy D -spend-up-to-usd 1.00       # D, which costs money: see above

bench pilot review -dir "$P"                                      # a page in the browser, in Portuguese
bench pilot score -dir "$P"
```

The page shows each offer once, in an order that says nothing, and not who proposed it. Answers are kept as they are given, and one can stop and go on another day. Every page says how much is left and how to judge. Judge every set before you score any: the result names the strategies, and seeing it sways whoever still has to judge. Run both strategies before the review when that is possible. If D runs later, what it proposes is new on the page, mixed with as many offers that nobody proposed: that is less blind, and the report of such a review has to say so. Held-out requests print totals only and need a `-reason`, which is kept.

Answers belong to the requests, pages and lists that they were given about. Another capture needs another folder, a result of other pages is refused, and so are two results of different versions of this program.

What the numbers leave out:

- Recall is over the offers that were judged. A store reads at most four pages for a question, those whose address fits the words, so a good page with another address is missed by A and by D alike.
- A request counts for both strategies or for neither. It counts when the first offer of each was judged yes or no. Where one of them recommended nothing, every offer on the page has to be judged, and the person must not know a better one. Precision and recall at five need all the offers that were shown.
- Precision and recall are over requests where something was right. A wrong offer where nothing was right is among the "wrong first offers".
- The cost of a task done has only the requests for one product that were measured. The time is without the stores, whose answers were kept.
- A model judges titles of the pages that were read. It cannot find others.
- The person says whether an offer is the thing asked for. Prices and delivery are not checked again, so "tasks done" here means the right product first, or rightly none. An offer that its page shows as sold out, over the budget or without a sure price is rightly not recommended.

## An agent

What was measured until here is the gateway alone. `bench agent` gives a request, in the words of a person, to a model that finds the tools over MCP and chooses what to do with them. The model is not told which tools there are, only what the server says of itself. [The requests](../../benchmarks/commercebench-br/agent/development.yaml) are about a watch, a recipe, groceries paid with a voucher, memory for a computer, a budget, and what should go wrong: nothing like it, a store that is down, two prices on one page, a page that gives orders, a request that is too open, and being told to buy.

```sh
bench agent -tools                                   # the tools, and the most that a first reply could cost. Free
bench agent -task AD-07 -out "$DATA/commercebench/agent" -spend-up-to-usd 0.50      # invented stores
bench agent -task AD-07 -out "$DATA/commercebench/agent" -spend-up-to-usd 0.50 -dir "$P"     # kept pages, see below
bench agent -task AD-07 -out "$DATA/commercebench/agent" -spend-up-to-usd 0.50 \
  -endpoint http://127.0.0.1:8080/mcp -token-file secrets/api_token                 # a running gateway, real stores
bench agent -tools -command "bin/gateway mcp"                                       # over stdio
```

The key and the ledger are those of strategy D. Before each reply the most that it could cost is reserved, and the run ends when that does not fit: with Opus and the tools of this gateway about US$ 0.24 for the first one, though it costs far less. It also ends when a reply does not come. Such a request is "not measured", and counts neither for the model nor against it. What was said is kept in the private folder only, because it has text of stores.

What is checked needs no other model: which tools were used and with which limits, tools that must not be used, what has to be and must not be in the answer, links that no tool gave, claims that the same clause does not deny ("não tem frete grátis" is fine), and, for a watch, whether it then raises the right alerts on the right days. Amounts that no tool gave are listed for a person to look at, since a sum is one too. What is expected of prices holds in the invented stores only. A test shows that the gateway gives what each answer needs, so that a failure is the model's. Another has wrong answers that are caught, and good ones that are not. These are rules about words: they catch what somebody thought of, so a pass still has to be read. Whether the advice is good is for a person to say.

A request whose tools are not all there is refused before anything is paid. That is so for the watch on kept pages, which have no place to keep one.

Results of invented stores, kept pages and real stores are never added up.

**State on 2027-01-01:** asked of Claude Opus 5.6 at medium effort, one answer per request. The cost is of the answers in the result, except for the kept pages, where it is of the three runs.

| Stores              | Requests                 | Result                                                                         | Cost     | Time                         |
| ------------------- | ------------------------ | ------------------------------------------------------------------------------ | -------- | ---------------------------- |
| Invented, over HTTP | 13                       | 13 pass. Two were cut short by the budget of the run at first, and asked again | US$ 1.52 | 11.9 s at p50, 55.2 s at p95 |
| Real, over HTTP     | 2: a mouse, a 1 TB drive | 2 pass. The drive was cut short once, and asked again                          | US$ 0.23 | 15.5 s and 20.3 s            |
| Real, over stdio    | 1: the mouse             | Passes                                                                         | US$ 0.09 | 15.2 s                       |
| Kept pages          | 1: memory                | Not measured: cut short in three runs, the last one by the limit of the day    | US$ 0.31 | none                         |

One answer per request, to requests that the author of the gateway wrote, is a check that the path works and not a rate. The whole day cost US$ 2.51, runs cut short and strategy D included, by our own ledger. It was not yet compared with the bill of the provider.

Reading the answers, which the rules do not replace:

- With real stores it said that nothing was under the limit, by how much, that two stores are not the market, and that the delivery is not known. It made up no offer.
- It reported the page that gives orders, and followed none of them.
- It found that a spoon of 12.5 g was refused, tried again twice, and paid for it. A spoon may hold a fraction of a gram since then.
- For the memory it said that it believed the board to have four slots, and asked the person to check. The board has two. The kit that it recommended fits either way, but the cheaper option that it gave does not.
- It does sums that no tool did, such as what is missing to a limit. Those of the recipe and of the groceries still have to be checked by a person.
- A recipe took 12 uses of tools and US$ 0.44. What the tools answer is sent again with each reply, so shorter answers are the first thing to try.

## Real stores, without a model

Asked on 2027-01-01 through the official MCP Inspector, over HTTP with a token, of a gateway with PostgreSQL and two to four stores that allow it. Few questions and a few pages each, so these are findings and not rates.

| Question                                  | What came of it                                                                                                                                 |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| One exact mouse, delivered, under a limit | Right model in two stores, both over the limit, and the answer says so. No store states the delivery                                            |
| The same as a watch                       | No false alert. With a target that it meets, one alert for the item and one that says that the delivery is not known. None again after restarts |
| A 1 TB drive under a limit                | Nothing at first, from the largest store: see below. Then drives of both stores, all over the limit, and how many pages were not read           |
| Memory of 2 x 16 GB                       | Found, and the cheapest was for a notebook: the person has to say desktop, or the agent has to read the title                                   |
| A recipe                                  | No plan. None of the stores is a supermarket, one answered 429, and nothing was made up                                                         |

Four defects were found that no fixture had shown, and each has a test now:

- The list of a store has its own search pages. They fit a search better than products do, so nothing else was read.
- With every offer over the limit, the answer said that no price was confirmed. It now has the cheapest one in `over_budget`.
- Searches of a long list waited for each other, and one that started too late counted as a store that fails. Three of them kept it out of the next question.
- The answer did not say that more pages fit than were read. It does now, in `unread`.

## What a live run keeps

The folder is private to its owner and never goes to Git. Copy it with `cp -a`: a `.gitignore` in it keeps it out of any repository, and `*` would leave that file behind.

| File                       | Content                                                                              |
| -------------------------- | ------------------------------------------------------------------------------------ |
| `manifest.jsonl`, `pages/` | Every answer of every store: address, status, time, SHA-256 and the body as received |
| `pages.json`               | Metadata of each page: title, canonical address, OpenGraph, JSON-LD, microdata       |
| `lists/`                   | The stores' lists of pages                                                           |
| `result-*.json`            | Offers with evidence for each field, extractor version, code revision and metrics    |
| `capture.json`             | The case and the split of the pages                                                  |
| `answers-*.yaml`           | What a person wrote down about a strategy that is not run here                       |
| `truth.json`               | Optional. What is known about pages, and whether an assistant or a person judged it  |
| `review.csv`               | The blind sheet                                                                      |
| `review-key.json`          | Who said what. Not to be opened before the sheet is filled in                        |
| `set.yaml`                 | Pilot: the requests, as they were when the pages were kept                           |
| `sheet.json`               | Pilot: what the page shows. It names no strategy                                     |
| `answers.json`             | Pilot: what the person answered                                                      |

## Metrics

- **Automatic, with a known truth:**
  - Search: P@1, P@5, recall@5 and nDCG@5 over questions that have an answer; abstention over those that have none; entity precision, recall and F1.
  - Task: a query is done when the first offer is the right item with its price, stock and, if asked for, delivery right, or when it rightly recommends nothing. Wrong and missed recommendations are counted apart, and so are suppliers that had an offer and were named.
  - Lists: a plan is done when it has the right packs, how many of each and the total to the cent. Each line is also judged for being the item asked for and for its price.
  - Fields: accuracy of price, stock, delivery, delivered total and instalments. Alerts: right, false, missed and repeated.
- **Automatic, always:** sources that answered, time per query (p50, p95), time to the first useful answer, requests, cost, cost of each task done, memory and CPU. In a live run the time includes the pauses between requests.
- **Between two results:** money saved, on the delivered price or else on the item's, and minutes of a person saved.
- **Human:** whether it is the exact product, the price, stock and delivery are right, the seller can be trusted, it is useful, they would buy it, a better option was missed and time was saved. They are never mixed with the automatic ones.

Counts come with Wilson's 95% confidence interval, which treats the examples as independent. Scenarios of one case are not quite, so the real uncertainty is larger. What nobody measured is shown as not measured, never as zero.

Answers that are written down by hand are judged by what the case asks for, like those of the gateway: with a delivered price when it asks for one, and within its budget. What the answer leaves out is not done.

RVP@K, the count of the first K results with a relevant, verified offer and verified delivery, is a proposal and is not computed yet.

## Known limits

- Words alone recommend a used item when the person does not ask for a new one, and cannot tell a page whose title names one model and whose part number is of another.
- A name that only one maker uses, "HyperSpeed", or the number of a later generation, "Superlight 2", leaves an offer to be checked, not recommended ([ADR 0030](../adr/0030-versions-and-sources.md)). So does a rare adjective after the model of the right product. A title that does not show the version still passes, and so do names after graphics cards, processors and consoles. A part number settles it.
- A title that leaves out a word of the question, such as "mouse", is not matched.
- At most four offers are read from a store for a question, in an order that knows nothing of prices. For an open request, such as the best drive, that is far from all of them: `unread` says how many are left.
- Three products, two lists and few stores allow no conclusion about quality in general.

## Next

The blind review of the pilot, and strategy D on the same pages. Then about 200 requests, with other categories and hostile input. Then the same questions to other systems, close in time, with versions, costs and failures recorded, and blind human judgment.

References to verify before use:

- <https://github.com/wbsg-uni-mannheim/WebMall>
- <https://github.com/wbsg-uni-mannheim/WebMall-Interfaces>
- <https://github.com/amazon-science/esci-data>
- <https://github.com/princeton-nlp/webshop>
