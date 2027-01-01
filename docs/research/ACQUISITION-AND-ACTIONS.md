# Where more offers could come from, and what could be done with them

Read on 2026-12-31, from public documentation, terms, robots.txt files and source code. Nothing was installed or run, no account was used, and no store, freight or iFood service was called. It is not legal advice. Re-check a row before building on it.

The decisions below are proposals until the maintainer accepts the records they point to: [ADR 0022](../adr/0022-browser-for-pages-that-need-it.md), [ADR 0023](../adr/0023-notification-outbox.md) and [ADR 0024](../adr/0024-cart-needs-a-person.md). The order of work is in the [roadmap](../ROADMAP.md).

## In short

| Topic               | Proposed decision                                                     | Waits for                                     |
| ------------------- | --------------------------------------------------------------------- | --------------------------------------------- |
| iFood               | Only its official MCP, and no code before written answers             | Answers of iFood, and a CNPJ for production   |
| Community iFood MCP | Not used, ported or copied                                            | -                                             |
| Supermarkets        | Open Food Facts for sizes, then Economiza Alagoas, then one store     | A token, and reading the terms of one store   |
| Freight             | Stay with estimates that say so; ask one store for its own price      | The permission of a store                     |
| Playwright          | Only after a report shows pages that need it                          | That report                                   |
| Browser Use         | Last, as an experiment of the benchmark                               | Playwright, a budget and an explicit go-ahead |
| More stores         | A feed of Awin, or hosts from Common Crawl. No web search API         | An Awin account                               |
| ntfy                | First to be built, on a server of the operator                        | The choice of phone and server                |
| Webhooks            | Second, signed as Standard Webhooks says                              | The outbox that ntfy needs too                |
| GLANCE              | An example for its `custom-api` widget, if it is the one that we mean | The maintainer saying which project it is     |

## iFood

[What we found before](IFOOD.md) still holds: there is an official MCP for agents that act for consumers, a personal account reaches the sandbox only, and production needs a CNPJ. New since then:

- **What it allows.** [`browseOffers` accepts `GROCERIES`, and `searchOffers` filters by price and distance](https://mcp-developer.ifood.com.br/pt-BR/docs/guides/mcps/discovery/tools). `getMerchant` gives the delivery fee, the time and the minimum order, which is what `MarketTerms` asks for ([ADR 0021](../adr/0021-baskets.md)). `listVouchers` gives coupons, but needs a cart.
- **Terms.** As we read [them](https://mcp-developer.ifood.com.br/pt-BR/docs/terms-of-use), clause 2 makes the results of the service confidential, clause 11 asks for approval before the relationship is made public, and clause 17 lets the programme end at any time without notice. The first does not fit a public benchmark.
- **Cost.** We found no price.
- **Decision.** No code before iFood answers in writing.
- **To ask iFood.** May its prices be compared with those of others? May results be kept, and may totals be published? May each person register an agent of their own for a program whose source is public?
- **To ask the maintainer.** Is there a CNPJ to register with?

### Community projects

All three are MIT, and none uses access that iFood offers.

| Project                                                                                         | Access                                                                                             | Worth learning from                                                                                     |
| ----------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| [davidmosiah/ifood-mcp](https://github.com/davidmosiah/ifood-mcp)                               | Undocumented endpoints, with the name of a browser. Its README tells of blocks by iFood's firewall | Changes are off by default and need a stated intent; personal data is redacted; a list of allowed paths |
| [arioliv/ifood-mcp](https://github.com/arioliv/ifood-mcp)                                       | The same kind. Its HTTP mode also holds the sessions of other people                               | -                                                                                                       |
| [fabianocruz/assistente-compras-ifood](https://github.com/fabianocruz/assistente-compras-ifood) | A model drives the person's logged-in browser. "Never pay" is a sentence in the prompt             | Rules for substitutes that the person writes down                                                       |

The ideas in the last column are used in [ADR 0024](../adr/0024-cart-needs-a-person.md). The access is not.

## Supermarkets

| Source                                                                                                    | What it allows                                                                  | Terms and limits                                                                                                              | Cost | Decision                               |
| --------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- | ---- | -------------------------------------- |
| [Open Food Facts](https://openfoodfacts.github.io/openfoodfacts-server/api)                               | Barcode, name and size of packs. No prices                                      | ODbL, which has share-alike. 15 reads a minute for each address. Its robots.txt leaves `/api` out, and it advises its exports | Free | First: from an export, not the API     |
| [Economiza Alagoas](https://economizaalagoas.sefaz.al.gov.br/desenvolvedor.htm)                           | Official API of the state: what was last paid in a shop, often with the barcode | Token by e-mail, with name and CPF. Only Alagoas                                                                              | Free | Second: as "last sale", never an offer |
| [Savegnago](https://www.savegnago.com.br/robots.txt), [Tenda](https://www.tendaatacado.com.br/robots.txt) | Both publish lists of product pages for robots, and close their search to them  | Terms not read yet                                                                                                            | Free | Third: one of them, after its terms    |
| [Preço da Hora Bahia](https://precodahora.ba.gov.br/termos/termosecondicoes.pdf)                          | Prices of invoices                                                              | Personal use only, without copying                                                                                            | -    | Not used                               |
| [Menor Preço Paraná](https://menorpreco.notaparana.pr.gov.br/), Menor Preço Brasil                        | No API found                                                                    | None found                                                                                                                    | -    | Ask first                              |
| [Open Prices](https://huggingface.co/datasets/openfoodfacts/open-prices)                                  | Prices sent by people                                                           | ODbL. We counted 97 rows in reais                                                                                             | Free | Too few                                |
| [VTEX search](https://developers.vtex.com/docs/api-reference/intelligent-search-api-v1)                   | Search of each store that runs on VTEX, without a key                           | VTEX documents it. That is not the permission of a store                                                                      | -    | Only where a store agrees              |
| [Extra](https://www.extramercado.com.br/robots.txt)                                                       | -                                                                               | 403                                                                                                                           | -    | Out                                    |

- **A last sale is not an offer.** It says what somebody paid, not what is on sale now. It may tell whether a price is usual. It cannot be recommended.
- **To ask the maintainer.** The token of Alagoas needs a CPF, so only the maintainer can ask for it. Somebody has to read the share-alike of ODbL before its data is kept next to ours, and the terms of one store.

## Freight

A service for shippers tells what a parcel would cost the store, and not what the store charges. Only the store knows that.

| Service                                                                                   | Needs                                | Limits and cost                                                                                                                     | Decision                                        |
| ----------------------------------------------------------------------------------------- | ------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| [Melhor Envio](https://docs.melhorenvio.com.br/reference/faq.md)                          | Both CEPs, weight and size; OAuth    | 250 requests a minute. Its [official MCP](https://docs.melhorenvio.com.br/docs/mcp-server-melhor-envio.md) also buys labels         | Stay with our REST client, which can only quote |
| [SuperFrete](https://superfrete.readme.io/reference/cotacao-de-frete.md)                  | The same; a token                    | Free, with a sandbox                                                                                                                | Not needed: it would say the same kind of thing |
| [Frenet](https://docs.frenet.com.br/reference/calculateshippingquote.md)                  | The same, and the value of the order | For platforms; starts with an e-mail about a partnership                                                                            | Not needed                                      |
| [Correios](https://www.correios.com.br/atendimento/developers/manuais/manual-api-preco-1) | A contract                           | For clients with a contract                                                                                                         | Not possible                                    |
| [VTEX checkout simulation](https://developers.vtex.com/docs/api-reference/checkout-api)   | Product, seller, quantity and CEP    | Documented without a key. Some stores close the path to robots, as [Super Muffato](https://www.supermuffato.com.br/robots.txt) does | Not permitted until a store agrees              |

- The weight and size of a parcel are not invented. Where a store does not publish them, there is no estimate.
- **To ask a store.** May a program that acts for a person ask what the delivery to a CEP costs?
- **To ask the maintainer.** An app in the sandbox of Melhor Envio. Issue #11, whether a person may state the size of a parcel, was left for later and stays so.

## A real browser

### Playwright

- **What it allows.** Reading what a page shows only after its scripts ran.
- **Which one.** [Playwright for Python](https://github.com/microsoft/playwright/releases/tag/v1.66.1), with Chromium only and in an image of ours. The Go port [was behind](https://github.com/playwright-community/playwright-go/releases): Chromium 156 against 161, which matters on pages that we do not trust. [chromedp](https://github.com/chromedp/chromedp) is the next choice, and has no driver to install.
- **What to know.** Its own image [is not meant for pages that are not trusted](https://github.com/microsoft/playwright/blob/main/docs/src/docker.md). Its interception [sees only the first address of a redirect](https://github.com/microsoft/playwright/blob/main/docs/src/api/class-page.md), and service workers go around it unless they are blocked.
- **Cost.** Free. Memory and time were not measured.
- **Decision.** [ADR 0022](../adr/0022-browser-for-pages-that-need-it.md): first a report on what is missing, then one store.

### Browser Use

- **What it allows.** A model finds its way in a page that nobody wrote a script for. Read in version 1.0.12, MIT, as in [ADR 0019](../adr/0019-browser-worker.md).
- **What to know.** It limits [steps and time](https://github.com/browser-use/browser-use/blob/1.0.12/browser_use/agent/service.py), not money, and tells the cost when the run is over. Its list of domains [is not a sandbox](https://github.com/browser-use/browser-use/blob/1.0.12/browser_use/domains.py). Telemetry is on [by default](https://github.com/browser-use/browser-use/blob/1.0.12/.env.example). Versions before 1.0.0 have [a hole in that list](https://github.com/advisories/GHSA-4vv7-w5fq-6r65) (CVE-2026-136453).
- **Cost.** The tokens of the model, and each step is at least one request.
- **Decision.** The last thing to try, as strategy C, first against a fake model and local pages.
- **To ask the maintainer.** A personal key with a spending limit in its own workspace, and an explicit go-ahead for each paid run.

## More stores

| Source                                                                                                  | What it allows                                 | Terms and cost                                                                                                                               | Decision                                                       |
| ------------------------------------------------------------------------------------------------------- | ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| [Awin](https://help.awin.com/apidocs/retail-publisher-productapidocumentation-1)                        | Product feeds with barcodes, for a local index | An account, the approval of each store, 5 requests a minute                                                                                  | First, for one store                                           |
| [Common Crawl](https://commoncrawl.org/terms-of-use)                                                    | Addresses of stores that we do not know        | Free. Pages may carry the terms of their owners                                                                                              | Hosts only, never prices                                       |
| [Google search API](https://developers.google.com/custom-search/v1/overview)                            | -                                              | Closed to new customers                                                                                                                      | Not possible                                                   |
| [Bing search API](https://learn.microsoft.com/en-us/lifecycle/announcements/bing-search-api-retirement) | -                                              | Retired in 2025                                                                                                                              | Not possible                                                   |
| [Brave search API](https://api-dashboard.search.brave.com/terms-of-service)                             | Web search                                     | [US$ 5 for 1,000](https://api-dashboard.search.brave.com/documentation/pricing). Its terms do not let results be stored or used to benchmark | No, unless Brave agrees in writing                             |
| [SerpApi](https://serpapi.com/pricing)                                                                  | Results of Google                              | [Google closes `/search` to robots](https://www.google.com/robots.txt)                                                                       | Rejected, as in [ADR 0009](../adr/0009-federated-discovery.md) |

A host that is found is not a store that may be read. Its robots.txt and its terms come first, and a person adds it.

**To ask the maintainer.** An Awin account; whether it is worth asking Brave.

## Notifications

### ntfy

- **What it allows.** A message on a phone, from a server of one's own or from ntfy.sh.
- **What to know.** On ntfy.sh [the name of the topic is the password](https://github.com/binwiederhier/ntfy/blob/main/docs/faq.md), there are 250 messages a day and no promise of service. A server of one's own is [open to everybody until `auth-default-access` is `deny-all`](https://github.com/binwiederhier/ntfy/blob/main/docs/config.md), and has to be 2.22.0 or later ([advisory](https://github.com/advisories/GHSA-pqhx-w72w-m393)). For instant messages on an iPhone it tells ntfy.sh the number of the message and a hash of the address of the topic.
- **Cost.** Free.
- **Decision.** [ADR 0023](../adr/0023-notification-outbox.md): first, and on a server of the operator.
- **To ask the maintainer.** Android or iPhone, and where the server runs.

### Webhooks

- **What it allows.** Any program of the operator may act on an alert.
- **What to know.** [Standard Webhooks](https://github.com/standard-webhooks/standard-webhooks/blob/main/spec/standard-webhooks.md) signs the number, the time and the body with HMAC-SHA256, keeps the number when it sends again, takes a redirect as a failure, and asks for internal networks to be blocked.
- **Cost.** Free.
- **Decision.** After ntfy, with the same outbox.

### GLANCE

- **What it may be.** We take it for [glanceapp/glance](https://github.com/glanceapp/glance), a start page for one's own server: version 0.8.9, AGPL-3.0. Nobody confirmed that.
- **What it allows.** Its [`custom-api` widget](https://github.com/glanceapp/glance/blob/main/docs/configuration.md) reads an address with headers and shows it through a template. Its extensions are unfinished.
- **Cost.** Free. It would run next to the gateway, and none of its code would be here.
- **Decision.** An example of configuration, if it is the right project. The gateway has to list the newest alerts first, which it does not do yet.
- **To ask the maintainer.** Which project GLANCE is.

## Not checked

- iFood: its terms for consumers, whether its MCP works as documented, how many markets it covers.
- Economiza Alagoas: its manual needs JavaScript, so its limits, and whether its data may be shown to others, are not known.
- The terms of every supermarket here; whether these run on VTEX; whether their pages state prices for machines.
- The memory and time of a browser; whether the telemetry of Browser Use is silent when it is turned off.
- Brave: its terms were read in a summary, not word by word.
- Awin: which stores of Brazil are there, and its terms for publishers.
