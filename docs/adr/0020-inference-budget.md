# ADR 0020: Inference is an experiment behind a budget

Status: Accepted (V1C-141)

## Context

Words do not always say whether an offer is the product somebody wants:
"creme de leite em lata" is not "creme de leite em caixinha", and an
accessory often names the product. A model may do better. It also costs money
for each question, can be wrong with confidence, and reads text that stores
wrote. The research has US$ 300 in total, and the maintainer's subscription
for writing code must never pay for it, nor the other way around.

## Decision

- **One narrow port.** `internal/inference` asks for one JSON value with a
  schema, a named model and a limit of tokens. The first provider is the
  Anthropic API, through its official Go SDK.
- **The first use is meaning.** A model reads the titles that a search found
  and answers `same`, `different` or `unclear`. It decides nothing else:
  prices, stock, delivery and identifiers come from evidence as before, and a
  GTIN that was asked for is not put to it. The recommendation says when only
  a model matched an offer.
- **Off in the gateway.** `OCG_INFERENCE_MODE` still accepts only `mock`. Only
  `commercebench` can use a model, as strategy D.
- **Budget before the call.** For each call the guard writes the most it can
  cost into a ledger: every byte as a token written to the cache, and an
  answer as long as allowed. If that does not fit in what is left of the total,
  the day, the run or the number of calls, nothing is sent. After the call the
  real cost replaces it.
  - The total is US$ 300, in the source code. No setting raises it.
  - A ledger is started with a total and a day limit of its own, such as US$
    10 and US$ 3 for a pilot. They are in its first line, so a later command
    cannot forget them. What a command says can only lower them.
  - A call that ended without a known cost, and one that a crash cut, count
    in full.
  - A ledger that cannot be read, or is not where it was, stops everything.
    A new one is started on purpose, with `commercebench ledger -new`.
  - Setting the clock back does not give another day.
  - A lock on the file makes it safe for several programs.
  - A model without a known price cannot be used.
- **Paying is a decision made each time.** It needs an amount in the command
  (`-spend-up-to-usd`), a key file and a ledger. Without the amount only kept
  answers are used, and a question without one is an error.
- **A key of its own.** It comes from the file in
  `OCG_ANTHROPIC_API_KEY_FILE`. `ANTHROPIC_API_KEY`, sign-ins and addresses
  that other tools left in the environment are ignored, and a file with
  something other than an API key, such as the sign-in of a coding tool, is
  refused.
- **Nothing is repeated or replaced on its own.** No retries, since each would
  be a new charge, and no other model when one fails or refuses.
- **Answers are kept by the hash of the whole question,** so a run can be
  repeated offline and free. The question itself is not kept. The
  cost and the time of the model are kept with the answer, and count again.
  They are kept in the data folder of the user, not in the repository: git
  removes the ignored files of a worktree with it.
- **A measurement without the model is not one of the model.** The gateway
  goes on with words when the model does not answer. The benchmark stops at
  the first question without an answer, and asks nothing more.
- **A model alone does not hide an offer.** When the words of a title fit and
  the model says it is another product, a person is asked to check it, also
  when it costs more than the one recommended.

## Alternatives considered

- **Counting tokens with the provider before each call:** exact, but one more
  request, and text would leave the machine before the budget is checked.
- **The limit of the provider's console only:** worth setting too, but it does
  not know our tasks, and is not in the tests.
- **A table in PostgreSQL:** the benchmark runs without a database.
- **Falling back to another model after a refusal,** which the provider
  offers: it would pay for something nobody chose.
- **Letting the model read whole pages:** more to pay for, and more room for
  hostile text. Not before titles are shown to be too little.

## Consequences

- The reservation is far above the real cost, so a run stops before it has
  spent its limit. With the default model a question reserves about US$ 0.20.
- The prices are in the source code, with the date they were read. When the
  provider changes them, the ledger is wrong until they are updated.
- The ledger is right only if every run uses the same file. That is why its
  path has to be given in full.
- A model sees only offers that the search found. Discovery still chooses
  pages by the words in their addresses.
- What a person typed, but never the CEP, and titles of stores are sent to the
  provider. The default model, Claude Opus 5.6, requires 30 days of retention
  there.
- All titles of a search are in one question, so a hostile one could get
  itself called `same`, and the others `different`. The others then need to be
  checked by a person instead of being recommended, and are still shown.
  Nothing else can be gained: there are no tools, the answer is one of three
  words, and price and stock still need evidence. Asking about each title
  alone would close this, for many times the cost.

## Not checked

No paid call was made. The adapter was tested against a local server that
imitates the API, and the live test is skipped unless asked for. That errors
400, 401, 402, 403, 404, 413 and 429 are free is an assumption. How well a model
resists hostile titles was not measured.
