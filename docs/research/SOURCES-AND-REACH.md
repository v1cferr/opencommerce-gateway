# Sources and reach: where one adapter brings the most merchants

Read on 2027-01-01, for V1C-139. The parts on sold-out products, on catalogs and on questions are of 2027-01-02. It extends the [integration matrix](INTEGRATION-MATRIX.md) and the [platform audit](PLATFORM-AUDIT.md), and does not repeat what they prove. How long data may be kept is in [ADR 0033](../adr/0033-a-rule-for-each-source.md). It is not legal advice.

**Everything here is research.** No account was made, no terms were accepted and no endpoint for agents was called. An estimate says where it comes from. "Unknown" means that we found no basis for a number.

## What to do with this

1. **Nuvemshop and Tray first.** They have about 73,600 stores in Brazil, both document a search for agents without a key, and a new store costs one line in the catalog and a review of its terms. The adapters for both exist.
2. **The review of a store is the cost that grows.** The code for 1 store or for 1,000 is the same. Reading terms and checking who the seller is takes a person each time. Settling the terms of the **platform** once is worth more than any new adapter.
3. **Most of these stores are small.** In our sample of Nuvemshop, half had fewer than about 80 products. Merchants on the list are not the same as offers in an answer: choose the stores with a large and relevant list.
4. **A store for each call does not scale to thousands.** One search can ask some dozens of stores. Only sources that search many merchants with one call go beyond it: Lomadee (have it), Magalu, Mercado Livre and Shopify. Each needs a decision of the maintainer.

## Reach of each platform

Stores in Brazil are from [ecommercebase, October 2026](https://ecommercebase.com.br/blog/market-share-plataformas-ecommerce-brasil-2026), which counts 197,622 active stores and does not say what "active" means. Use the order, not the exact numbers. [Store Leads](https://storeleads.app/reports) counts more stores for most platforms, by a method of its own. Its terms do not allow its numbers to be published, so they are not here.

"Could be used" is what the platform offers to a program, before the terms of each store. The shares with a valid UCP profile are of **all countries**, from [UCP Checker, December 2026](https://ucpchecker.com/platforms).

| Platform                | Stores in Brazil                      | Could be used, and how we know                                                                                                             | Without a sign-up                                 | One more merchant costs                                  | Freshness                | Main gaps                                                           |
| ----------------------- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------- | -------------------------------------------------------- | ------------------------ | ------------------------------------------------------------------- |
| Nuvemshop               | 52,236 (26.4%)                        | Nearly all: 98.3% of 47,000 live stores have a valid UCP profile, and the MCP is documented for every store                                | MCP and UCP                                       | One line, and a review of its terms                      | Live                     | No GTIN, Pix price or instalments in the MCP                        |
| Tray                    | 21,399 (10.8%)                        | Nearly all with a domain of their own: 99.2% of 11,000 live stores have a valid UCP profile                                                | MCP and UCP                                       | One line, and a review of its terms                      | Live                     | No freight, and 60 calls a minute for all stores together           |
| WooCommerce             | 30,386 (15.4%)                        | Few by UCP: about 100 valid profiles in 850,000 stores. The Store API is open by default, and its use by others is for each store to allow | Store API                                         | One line, a review, and plugins that differ              | Live                     | Pix depends on plugins                                              |
| Loja Integrada          | 17,255 (8.7%)                         | By pages only. No door for shoppers found                                                                                                  | Pages in a sitemap                                | A review, and a trial of its pages                       | When a page is read      | No search                                                           |
| Shopify                 | 14,148 (7.2%)                         | Nearly all, in one search for all of them. How many Brazilian stores answer is unknown                                                     | Trials only                                       | Nothing for the store: the terms of Shopify hold for all | Live, 10 minutes at most | No database, no watches, no benchmark                               |
| Wix                     | 6,134 (3.1%)                          | Partly: 31.1% of 380,000 live stores have a valid UCP profile. The share in Brazil is unknown                                              | UCP                                               | One line, and a review                                   | Live                     | Not studied yet                                                     |
| Bagy                    | 2,829 (1.4%)                          | Unknown. No door for shoppers found                                                                                                        | Pages in a sitemap                                | A review, and a trial of its pages                       | When a page is read      | No search                                                           |
| OpenCart                | 2,669 (1.4%)                          | Unknown                                                                                                                                    | Pages in a sitemap                                | A review, and a trial of its pages                       | When a page is read      | No search                                                           |
| VTEX                    | 2,589 (1.3%), a quarter of them large | By pages where the store allows it. None of 3,200 live stores has a valid UCP profile                                                      | Pages; the search is closed by robots.txt in many | Permission of each store for the API                     | When a page is read      | Permission                                                          |
| Magento, Adobe Commerce | Unknown                               | 0.6% have a valid UCP profile                                                                                                              | Pages in a sitemap                                | A review, and a trial of its pages                       | When a page is read      | Each store is different                                             |
| Wake                    | Unknown                               | An MCP for its newer stores, documented for partners                                                                                       | Pages in a sitemap                                | An answer from Wake, then one line                       | Unknown                  | Who may call it                                                     |
| Linx                    | Unknown                               | Nothing found                                                                                                                              | Pages in a sitemap                                | A review, and a trial of its pages                       | When a page is read      | No documentation opened                                             |

The stores on a system of their own (38,033, 19.2%) include the largest ones. They have no common adapter. The [sitemap provider](../adr/0015-sitemap-discovery.md) is what reaches them.

## Reach of aggregators and marketplaces

Here one sign-up brings many merchants, and a new merchant usually costs nothing.

| Source                              | Merchants in Brazil                                               | One more merchant costs | What comes                                                   | Freshness                                                     | State                       |
| ----------------------------------- | ----------------------------------------------------------------- | ----------------------- | ------------------------------------------------------------ | ------------------------------------------------------------- | --------------------------- |
| Lomadee                             | More than 300 brands, [it says](https://www.lomadee.com/llms.txt) | Nothing                 | Price, stock, EAN. No Pix price                              | Whole catalogue once a day; prices were weeks old in our test | Built                       |
| Magalu, MCP for buyers              | Magalu and its marketplace. Number of sellers in it: unknown      | Nothing                 | Pix price, seller, availability, freight by CEP              | Live                                                          | Needs an account            |
| Mercado Livre                       | Unknown for the catalogue, which does not have every listing      | Nothing                 | Catalogue product and the winning offer; search by barcode   | Live, at most 24 hours old                                    | Needs an account and a test |
| Shopify Global Catalog              | See above                                                         | Nothing                 | Price, availability, estimate of freight                     | Live, 10 minutes at most                                      | Needs the terms accepted    |
| Awin                                | 12 programmes seen for Brazil. With a product feed: unknown       | Approval by each store  | Price, availability, GTIN and MPN, when the store fills them | When the store makes its file                                 | Needs an account            |
| Amazon                              | One store and its marketplace                                     | Nothing                 | Price, availability, seller, barcodes                        | Live, 1 hour for offers                                       | Closed: 10 sales in 30 days |
| Shopee                              | Unknown                                                           | Nothing                 | Unknown: no public documentation for affiliates              | Unknown                                                       | Needs approval              |
| Rakuten, Admitad, Impact, CJ        | Unknown                                                           | Approval by each store  | See the [matrix](INTEGRATION-MATRIX.md)                      | When the store makes its file                                 | Not now                     |
| Google Merchant and Google Shopping | -                                                                 | -                       | Nothing for somebody else's products                         | -                                                             | Closed                      |

## Ranking

By merchants gained for each unit of work. "Work" is ours; "decision" is the maintainer's. The order is a judgement from the two tables, not a measurement.

| Order | Investment                                      | Could reach                                                             | Work                                                      | Decision                                           |
| ----- | ----------------------------------------------- | ----------------------------------------------------------------------- | --------------------------------------------------------- | -------------------------------------------------- |
| 1     | The terms of Nuvemshop's endpoint, settled once | 52,236 stores                                                           | None: the adapter exists                                  | Accept the analysis of its terms, or write to them |
| 2     | Adapter for Tray, and its terms                 | 21,399 stores                                                           | Built                                                     | The same                                           |
| 3     | Magalu                                          | One large store and its marketplace                                     | Medium: login with OAuth, three tools that read           | Account and terms                                  |
| 4     | Daily copy of Lomadee                           | The 300 brands that we already have, found better                       | Medium                                                    | None                                               |
| 5     | One client for UCP                              | Shopify, Wix, WooCommerce where it is on, and a second way into 1 and 2 | Medium, and one public page with the profile of the agent | The page; Shopify's terms                          |
| 6     | Mercado Livre                                   | Unknown until three calls are made                                      | Small for the test                                        | Account, and clause 7.4                            |
| 7     | More stores by sitemap                          | One at a time, and the largest ones are here                            | None in code, one review each                             | One for each store                                 |
| 8     | VTEX by API                                     | A few hundred large stores                                              | Medium                                                    | Permission of each store                           |
| 9     | Awin                                            | Unknown                                                                 | Medium: a local index of files                            | Account, then each store                           |
| 10    | Shopee, Amazon                                  | -                                                                       | -                                                         | Not now                                            |

## Candidates on Nuvemshop

How they were found: search engines limited to the platform's default domain, its own showcases, and the first line of robots.txt, where the platform names itself. Then robots.txt, the home page, the terms linked from it, and the sitemap to count products. 54 stores had a count: the median is 83 products, 30 had fewer than 100, and 8 more than 700. This is a sample from search results and **not** a random one.

In all of them robots.txt is the platform's default. It closes search, freight, cart and checkout, and does not close `/api/`. No endpoint for agents was called, so **nobody knows yet if these stores answer**.

"None found" means that the home page linked no terms of use. It is not permission.

| Host                                            | Sells                 | Products | Terms of use                                             |
| ----------------------------------------------- | --------------------- | -------- | -------------------------------------------------------- |
| `lojaespacoinfo.com.br`                         | Computers and parts   | 2,141    | None found                                               |
| `infosysteminformatica.lojavirtualnuvem.com.br` | Computers             | 602      | None found                                               |
| `diegoinformaticamg.lojavirtualnuvem.com.br`    | Computers             | 217      | None found                                               |
| `asysinformatica.lojavirtualnuvem.com.br`       | Computers             | 3        | Template: content belongs to the store; silent on robots |
| `eletroyou.lojavirtualnuvem.com.br`             | Peripherals           | 54       | None found                                               |
| `vegait.lojavirtualnuvem.com.br`                | Peripherals           | 37       | None found                                               |
| `natalmakers.lojavirtualnuvem.com.br`           | Electronic components | 1,291    | Sales policy; silent on robots                           |
| `bestlayer3d.com.br`                            | 3D printing           | 710      | No reproduction of content without authorization         |
| `ipcabos.lojavirtualnuvem.com.br`               | Network and cables    | 533      | Delivery only                                            |
| `www.lustresgenesis.com.br`                     | Lighting              | 3,778    | None found                                               |
| `www.outletdosquadros.com.br`                   | Home decoration       | 1,220    | None found                                               |
| `muskinha.com.br`                               | Home                  | 732      | None found                                               |
| `homestoremg.lojavirtualnuvem.com.br`           | Home                  | 252      | None found                                               |
| `www.h2opurificadores.com.br`                   | Water purifiers       | 151      | No copying, reproduction or distribution                 |
| `www.razeramaquinas.com.br`                     | Tools and machines    | 277      | Privacy only                                             |
| `fabianoparafusos.lojavirtualnuvem.com.br`      | Hardware              | 253      | None found                                               |
| `www.sohopapelaria.com.br`                      | Stationery            | 3,395    | None found                                               |
| `www.superadega.com.br`                         | Drinks                | 5,268    | Delivery and privacy only                                |
| `emporiomaissaude.lojavirtualnuvem.com.br`      | Natural food          | 646      | None found                                               |
| `www.emporiodaroca.com.br`                      | Food                  | 358      | Template, as above                                       |
| `bemnutri.com.br`                               | Natural food          | 345      | None found                                               |
| `ceasadelivery.lojavirtualnuvem.com.br`         | Fresh produce         | 215      | None found                                               |
| `bourbondistribuidora2.lojavirtualnuvem.com.br` | Wholesale food        | 200      | None found                                               |

- **Start with the largest lists:** Espaço Info, Natal Makers and Infosystem for computers and electronics. The two stores whose terms forbid copying need an answer from them first.
- **No supermarket.** None of the food stores has what a whole basket needs.
- **Nuvemshop speaks of [more than 1,200 stores](https://www.nuvemshop.com.br/vender/notebook) of computers and electronics in Brazil.** That is the size of what matters for the first use of the gateway, and not the 52,236.
- **Some shops on the default domain use names that look like known brands.** The review of a store has to check its CNPJ, its address and if the domain is its own, before a person is sent there to pay.

## What is new since the matrix

| What                                           | What was found                                                                                                                                                                                                                                                               | Status                                      |
| ---------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| Mercado Livre, freshness                       | Its developer terms ask for content to be refreshed at least every 24 hours (5.3). What left the site may not be shown after 6 hours                                                                                                                                         | Partly: excerpts; the site refuses our tool |
| Mercado Livre, comparing                       | A [page on advanced queries](https://developers.mercadolivre.com.br/pt_br/servico-consultas-avancadas) describes systems that compare prices of listings. Clause 7.4 still forbids services that compete with it                                                             | Partly: excerpts                            |
| Mercado Livre, 403 answers                     | The documentation names permissions of the app and policies as causes, so a 403 may be a setting and not a closed door                                                                                                                                                       | Partly: excerpts                            |
| Magalu, terms                                  | Read in full (version of 2026-11-25). They speak of an assistant "chosen by you", for an individual with an account. Silent on storing, comparing and use without a person. They forbid giving the access to others (11), and give no right beyond use within the terms (15) | Confirmed                                   |
| Lomadee                                        | Keys that expire, an endpoint of brands, and an MCP with brands and questions, without products                                                                                                                                                                              | Confirmed                                   |
| VTEX                                           | It speaks of UCP with Google since April 2026. Nothing found that says that it is on for stores in Brazil                                                                                                                                                                    | Partly                                      |
| Brazilian Commerce Protocol                    | [Sebrae and a federal university](https://diariodocomercio.com.br/negocios/protocolo-ia-pequenos-negocios/) are building an open catalogue for small businesses, compatible with UCP. Pilots were expected for the end of 2026. No specification found                       | Partly                                      |
| OLX                                            | The press reports an app inside ChatGPT since May 2026. No documentation for others found                                                                                                                                                                                    | Not verified                                |
| Casas Bahia, Netshoes, KaBuM, Carrefour, Rappi | No official MCP or app for assistants found                                                                                                                                                                                                                                  | Not found                                   |

### Directories of MCP servers

We searched the [official registry](https://registry.modelcontextprotocol.io) for 26 words, among them the names of the platforms and marketplaces here. Anybody can publish there: a name in the registry does not show that a brand stands behind it.

- **No marketplace, platform or network of this document is there by itself.** The entries with their names come from third parties. Many say that they collect pages without a login. They are out, as in [ADR 0009](../adr/0009-federated-discovery.md).
- **Small stores publish their own.** Examples: `br.com.casadoartesao/loja` (crafts), `br.com.centralwine/loja` (drinks), `br.com.drogstar/loja` (pharmacy), `br.com.ihelpu.seminovos/marketplace` (used phones), `br.com.blucher/catalogo` (books). Each has tools of its own, so each would be an adapter for one store. Not worth it now.
- **Aggregators that compare Brazilian stores** are there too, such as `br.com.buscazap/busca-produtos` and `com.joinvilleboasofertas/ofertas` (supermarkets of one city). Where their prices come from, and whether they may be passed on, is not known. They are leads to ask, and not sources.

None of these servers was called. Only the text of the registry was read.

## One decision each

What the maintainer would have to do, and what it gives. The sources are in the matrix, unless linked here.

### Magalu: yes or no to a personal account for the gateway

- **Do:** sign in with a personal Magalu account that has a saved address, and accept the [terms](https://developers.magalu.com/docs/legal/mcp-compras-termos-de-uso). No CNPJ and no approval found.
- **Gives:** search, Pix price, seller, and freight by CEP.
- **Limits:** one for each account, without a published number.
- **Forbids:** giving the access to other people, going around limits, resale at scale.
- **Not said:** storing, comparing, and use without a person. Ask before watches use it.
- **Risk:** the login asks for permission to place orders as well. Our code would allow only the three tools that read.
- **Recommendation:** yes, for the gateway that only the maintainer uses. Not stored at first.

### Mercado Livre: yes or no to an app, for a test of three calls

- **Do:** read the [terms](https://developers.mercadolivre.com.br/pt_br/termos-e-condicoes) in a browser, above all 5.3 and 7.4. Then make an app with an account whose data was validated (up to 72 hours), an HTTPS address and a purpose.
- **Gives:** perhaps a search by words and by barcode in the catalogue. Only the calls will tell.
- **Forbids:** storing or copying content to compete with it. Content older than 24 hours.
- **Recommendation:** yes to the test. No code before its answer.

### Awin: yes or no to a publisher account

- **Do:** sign up in the form for Brazil, as an adult or a company, with a site or app to show. There may be a small deposit, which is returned. Awin approves, then each store.
- **Gives:** files of products for a local index. **We still have no proof that a Brazilian store publishes one.** The list of feeds, which members see, answers it.
- **Limits:** 5 files a minute.
- **Forbids:** use beyond the purposes of the contract (10.7), changes to the material (10.1), keeping it after a request to remove it (4.6). Use with an assistant is not mentioned.
- **Recommendation:** later, after Magalu and Mercado Livre. KaBuM, the best reason for it, can already be read.

### Shopee: yes or no to the affiliate programme

- **Do:** a Shopee account, 18 years or more, CPF or CNPJ, a PIS, NIS, NIT or PASEP number, and [public channels](https://shopee.com.br/blog/programa-de-afiliados-shopee/) where links are shown. Shopee decides.
- **Gives:** links. An API is described by third parties only, who speak of a second approval of 5 to 15 days.
- **Forbids:** automatic extraction from the platform.
- **Recommendation:** no, until Shopee publishes documentation of that API or confirms it in writing.

### Amazon: nothing to decide now

- **Needs:** a public site or channel, being accepted as an associate, and [10 qualified sales in the last 30 days](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/onboarding/register-for-creators-api). The access ends without them.
- **Gives:** search, price, availability, seller and barcodes, at 1 call a second.
- **Forbids:** offers older than its limits, data mining, and use to develop language models.
- **Recommendation:** no. A personal tool does not make these sales.

### Shopify: yes or no to its rules

- **Do:** accept the [API terms](https://www.shopify.com/legal/api-terms), publish one page with the profile of the agent, and ask for a free key.
- **Gives:** one search over the stores that take part. How many are Brazilian is unknown.
- **Forbids:** a standing database, systematic collection, redistribution and benchmarks. So no history, no watches, no CommerceBench.
- **Recommendation:** yes to a trial of five products by hand. The [rule for each source](../adr/0033-a-rule-for-each-source.md) is ready for it.

## Sold-out products

Read on 2027-01-02. A search that leaves out what is sold out, and a search that finds nothing, give the same answer. So the gateway has to know which sources leave it out.

| Source                    | Does a search return sold-out products?                                                                                                                                                                               | Another way to see them                                                                                                                                        | Status                            |
| ------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------- |
| Lists of pages (sitemap)  | The standard does not say. Each platform and store decides                                                                                                                                                            | The page itself, when its address is known                                                                                                                     | -                                 |
| Nuvemshop, MCP            | Not stated. [The merchant chooses](https://atendimento.nuvemshop.com.br/pt_BR/12347-ordem-dos-produtos/como-alterar-a-ordem-de-visualizacao-dos-produtos-sem-estoque) to show them, to put them last, or to hide them | None known. A hidden product leaves the store                                                                                                                  | Partly                            |
| Nuvemshop, Storefront API | Not stated for the search                                                                                                                                                                                             | [`max_stock=0`](https://storefront-api.tiendanube.com/openapi.json) in the list of products. Products without stock control are left out of that filter        | Confirmed, not tried              |
| Tray, MCP                 | Yes, as it seems: no filter by stock, and [the guide](https://developers.tray.com.br/ia/mcp-storefront) says to check `availability` in each result                                                                   | `products` has a filter `available`, 0 or 1                                                                                                                    | Confirmed, not tried              |
| VTEX, search              | By a setting: [`hideUnavailableItems`](https://github.com/vtex/openapi-schemas) is false unless asked, and VTEX recommends true                                                                                       | A store may also [show them in its lists](https://help.vtex.com/en/faq/why-is-the-product-not-visible-on-the-website). What its sitemap does is not documented | Confirmed. Needs permission       |
| Magalu, MCP               | **No.** [`search_catalog`](https://developers.magalu.com/docs/mcp/commerce/tools/) searches what is available                                                                                                         | `get_product` states availability, for a product whose id is known                                                                                             | Confirmed, not tried              |
| Mercado Livre, listings   | No: [active listings only](https://developers.mercadolivre.com.br/pt_br/itens-e-buscas). One without stock is paused, and only its seller can list it                                                                 | Not found                                                                                                                                                      | Partly: excerpts                  |
| Mercado Livre, catalogue  | [`/products/search`](https://developers.mercadolivre.com.br/pt_br/buscador-de-produtos) finds the **product**, active or not, also when nobody sells it                                                               | An empty `buy_box_winner` means that nobody competes for it now                                                                                                | Partly: excerpts                  |
| Awin, feeds               | The store decides what its file has. [The format](https://help.awin.com/apidocs/retail-publisher-productapidocumentation-1) has in stock, out of stock, preorder and backorder                                        | -                                                                                                                                                              | Confirmed. No Brazilian file seen |

What follows:

- **An empty answer of a search never proves that a store does not list a product.** For Magalu, Mercado Livre and part of Nuvemshop, it proves only that nothing was on sale.
- **The address of a page that was read once is worth keeping**, because the page still answers when the lists no longer have it. This holds for stores whose rule allows storing.
- **Existence is another question than an offer.** It needs another kind of source, below.

## Catalogs that say that a product exists

| Source                                                          | What it says                                                                                                                                                                                                                      | Terms                                                                                                                                                                                       | For this project                                                         |
| --------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| The page of the maker                                           | That the model exists, and its specification. ASRock has [one for each B580 model](https://www.asrock.com/Graphics-Card/Intel/Intel%20Arc%20B580%20Steel%20Legend%2012GB%20OC/). By excerpts, and the part number was not in them | Of each maker, not read                                                                                                                                                                     | A link for the person. Nothing to store                                  |
| Mercado Livre, catalogue                                        | Product, brand, model, and GTIN when it has one                                                                                                                                                                                   | An account, 24 hours at most, no storing to compete                                                                                                                                         | The best by words, if the test of three calls passes                     |
| [GS1 Brasil](https://www.gs1br.org/consultar-dados-de-produtos) | Name, brand, description, category and image, by GTIN. Not by MPN, and no search by words                                                                                                                                         | Free by hand, some 30 a day by excerpts of [its questions](https://verifiedbygs1.gs1br.org/faq), for internal use. Programs need a contract                                                 | To check one GTIN by hand. Ask for the price of the API                  |
| [Open Icecat](https://iceclog.com/open-icecat-fair-use-policy/) | Sheets of products, with GTIN and MPN, of the brands that sponsor it                                                                                                                                                              | A free account, fair use, and no training of AI without a license                                                                                                                           | Worth a look only if ASRock or others like it are sponsors: not verified |
| SEFAZ, consultation of GTIN                                     | If a GTIN is registered, and its description                                                                                                                                                                                      | Needs a digital certificate of a company that issues receipts ([technical note 2022.001](https://inventti.com.br/wp-content/uploads/2022/05/NT2022.001_v1.00-WS-Consulta-GTIN.pdf), a copy) | No                                                                       |

No open catalog was found that answers by MPN for Brazil, without an account.

## Freight and availability by region

What can say, for a CEP, what the buyer pays or whether the product is delivered there. Unknown stays unknown: an estimate of a carrier is never shown as the price of the store ([ADR 0016](../adr/0016-delivered-price.md)).

| Source                           | Freight to a CEP                                                            | Availability by region      | What it needs                                                          |
| -------------------------------- | --------------------------------------------------------------------------- | --------------------------- | ---------------------------------------------------------------------- |
| The page of the store (JSON-LD)  | When it is stated. None of the 8 live stores did                            | Not found                   | Nothing: built                                                         |
| Nuvemshop, MCP                   | Names of the methods, and promotions of free delivery. A price needs a cart | Not found                   | A cart needs a person ([ADR 0024](../adr/0024-cart-needs-a-person.md)) |
| Nuvemshop, Storefront API        | Yes, without a cart                                                         | By the answer for that CEP  | Nuvemshop enables each store that wants it                             |
| Tray, MCP                        | No                                                                          | No                          | -                                                                      |
| VTEX, simulation                 | Yes                                                                         | By the answer for that CEP  | Permission: robots.txt closes checkout almost everywhere               |
| WooCommerce, Store API           | With a cart                                                                 | With a cart                 | A cart needs a person                                                  |
| Magalu, MCP                      | Yes, with each option and its time                                          | By the answer for that CEP  | The account above                                                      |
| Mercado Livre                    | Partly, in the offer                                                        | Not verified                | The account above                                                      |
| Shopify                          | An estimate, not a quote                                                    | A filter by country         | The terms above                                                        |
| Awin, feeds                      | A place for it in the format                                                | No                          | The account above                                                      |
| Melhor Envio, SuperFrete, Frenet | What a **sender** pays, not the buyer                                       | If a carrier serves the CEP | An account, and the size of the parcel                                 |
| Correios                         | The tariff of a sender                                                      | The same                    | A contract                                                             |

- **The shortest way to a real delivered price is Magalu,** because it is one decision and covers a marketplace.
- **The second is one or two Nuvemshop stores that agree** to have the Storefront API enabled. It also gives GTIN, MPN, stock and Pix price.
- **For groceries the price itself may depend on the region.** No source here states that without the permission of the store.

## Questions to send

Read on 2027-01-02. Only what the documents leave open. Nothing was sent. The order is the order in which to act.

1. **Shopper**, after a person tried its app ([groceries](GROCERIES.md#shopper-the-one-to-try-first)).
   - May an open source MCP client, used by one customer with that customer's login, connect to the same server as ChatGPT and Claude, to read only?
   - May it keep price, stock and fee, and for how long? May it show them next to those of other shops?
   - Which postal codes are served? Can the fixed amount of the region be read before the checkout?
2. **Magalu.** No approval is asked, so the sign-in comes first and the questions after.
   - May the answers be kept, and for how long? May they be compared with other shops?
   - May a program ask without the person present, to watch a price?
   - Does `get_product` still answer for a product that is sold out? What is the limit for each account?
3. **Mercado Livre.** The app and its three calls come first. If they answer 403:
   - Which permission gives a new app `/products/search` and `/products/{id}/items`, and by what rule?
   - Is a personal tool that compares shops, and keeps nothing for more than 24 hours, a competitor by clause 7.4?
   - Is there any way to see a listing that is paused for lack of stock?
4. **Nuvemshop.** One answer serves thousands of stores.
   - May a third party that is not the buyer's assistant call the MCP of stores, and show price and stock next to other stores?
   - For how long may results be kept?
   - Does `search_products` leave out what is sold out, when the merchant hides it, and can the answer say so?
   - Can the Storefront API be enabled for a store that asks for it, to read only?
5. **Tray.** The same first two questions, and whether `product-search` returns products without stock.
6. **Awin**, before the sign-up. Which Brazilian stores publish a file of products? May an assistant show it, and may it be indexed on one machine?
7. **VTEX.** Nothing for the platform: each store decides. To each store: may the public search be read, at which pace, and may unavailable items be included?
8. **Melhor Envio.** Only when a store agrees to share the size of its parcels. May a quote be shown to somebody who is not the sender, as an estimate? The API is free, at [250 requests a minute](https://docs.melhorenvio.com.br/reference/faq) for each user, and there is an [MCP server](https://docs.melhorenvio.com.br/docs/mcp-server-melhor-envio) for it. Its terms of use were not read.
9. **GS1 Brasil.** What does the API cost for a project without revenue, and may the name and brand of a product be shown to others?

## Limits of this reading

- Most counts come from one company that sells lists. Its method is not published.
- UCP Checker counts profiles, in all countries. A valid profile does not prove that the search answers, or that it may be used.
- Terms change. Each store and platform has to be read again on the day it is turned on.
- Pages that refused our tool were not read in another way: the developer site of Mercado Livre, and the terms of Lomadee.
