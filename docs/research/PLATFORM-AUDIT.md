# Platform audit: store platforms, groceries and freight

Read on 2027-01-01, from the owners' documentation, help, terms and robots.txt pages. No search, product, cart, checkout, MCP or UCP endpoint of a store was called. No account was made and no terms were accepted. Nothing here was tried in practice, and it is not legal advice.

It adds to the [provider audit](PROVIDER-AUDIT.md) and to [Where more offers could come from](ACQUISITION-AND-ACTIONS.md). Marketplaces, affiliate networks and search engines are not here.

How sure each claim is:

- **Confirmed**: read on the owner's own page, which is linked.
- **Partly**: a part was read there, and the text says which part was not.
- **Not verified**: seen only in a search result, or not found.
- **Not viable**: the rules, or the access, do not fit this project today.

## What to build, and why

### 1. One client for the MCP of stores, with Nuvemshop first and Tray second

Until 2026 a store's search was closed to us: robots.txt closes `/search` or `/busca` almost everywhere. Three platforms now publish a door made for programs that act for a shopper, on the domain of each store, without a key. That is a better basis than reading pages, because the owner offers it.

- **Nuvemshop** and **Tray** together have about 37% of the active stores in Brazil ([third-party count](#how-many-stores-each-platform-has)). Both answer a public MCP over HTTP, and both say in writing that no credential is needed.
- The transport is the same: one MCP client and one small mapping of fields for each platform. Stores are configuration, not code.
- Two stores that the project already reads show the signs of these platforms: Guerra Digital (Nuvemshop) and Brasiltronic (Tray). Their robots.txt does not close the path of the MCP. They are the natural first tests.
- Tray documents the EAN, the SKU and the stock state. Nuvemshop's page does not list the fields of its answers, so the first thing to learn from a live call is whether the GTIN is there.

What this means for the code:

1. Keep a fixed list of tools that may be called. `update_cart` (Nuvemshop) and `add-to-cart` (Tray) change something and must be impossible to call, not only unused.
2. Check robots.txt for the path of the MCP, as for any other path ([ADR 0009](../adr/0009-federated-discovery.md)).
3. Ask few stores per search. **One call reaches one store**, so 50 stores are 50 calls. Tray counts 60 requests a minute for each IP address, over all its stores together.
4. Keep the Pix price as unknown when it is not stated. Only Nuvemshop documents a way to get it. The JSON-LD verifier of the page stays.

### 2. Then a client for UCP catalogs

[UCP](https://ucp.dev/2026-08-25/specification/overview/) is an open standard. The store publishes `/.well-known/ucp`, and the same three read tools work on Shopify, Tray and WooCommerce. This is the one adapter that would serve the most platforms. It comes second for three reasons: the agent needs a public profile on a domain of its own, WooCommerce stores have to turn it on, and Shopify's rules do not fit our storage (next point).

### 3. Shopify only after a decision about storage

Shopify has the only search that reaches all its stores with one call. But [its usage rules](https://shopify.dev/docs/agents/catalog#usage-guidelines) limit prices and stock to 10 minutes of cache. They forbid a standing product database, and [its API terms](https://www.shopify.com/legal/api-terms) forbid benchmarking. The gateway stores price history and watches, and the project has CommerceBench. So each provider first needs a rule of its own for how long data may be kept. Shopify offers would stay out of history, watches and CommerceBench.

### 4. First grocery source: two different answers

- **First real offers: Savegnago, by its public product pages.** It needs no approval and almost no new code: the sitemap provider and the JSON-LD verifier exist. Its robots.txt lists sitemaps of products and names assistants of people as allowed. Still open: its terms were not found, and a price may depend on the region. Nobody has checked if its pages have JSON-LD.
- **First real data for baskets: the open data of Amazonas.** [Busca Preço AM](https://buscapreco.sefaz.am.gov.br/dados-abertos) publishes one CSV a week with about 4 million prices from receipts, with GTIN, market and place. There is no account. The license is CC BY-NC, so **no commercial use**. They are past sales in one state, not offers. It is good to test matching by GTIN and basket arithmetic with real numbers, and it must not be shown as a price to buy at.

iFood stays as it is: wait for the written answers ([iFood](IFOOD.md)).

### 5. What not to build now

- A VTEX adapter without the permission of each store. The interface is good, but the documented host closes everything in robots.txt, and several stores close `/api`.
- More freight brokers. They answer what a shipper would pay. What the buyer pays is now available from some stores (see [Freight](#freight)).

## Summary

"Needs" means what the gateway's operator would need. GTIN, Pix, stock and freight say what the owner documents, not what a live call answered.

### Platforms at a glance

| Platform                 | Door for shoppers                       | Needs                                | Limits                                      | GTIN         | MPN                  | Pix price             | Stock        | Freight                     | Status       | Verdict                    |
| ------------------------ | --------------------------------------- | ------------------------------------ | ------------------------------------------- | ------------ | -------------------- | --------------------- | ------------ | --------------------------- | ------------ | -------------------------- |
| Nuvemshop MCP            | Search, every store                     | Nothing                              | 200 calls a minute per store, shared by all | Not listed   | Not listed           | Payment methods only  | Not listed   | With a cart only            | Confirmed    | **P0**, first              |
| Nuvemshop Storefront API | Catalog and freight                     | Store enabled by Nuvemshop           | 120 a minute per store and IP               | Yes          | Yes                  | Yes, unstable version | Yes          | Yes, by CEP, without a cart | Confirmed    | P2, with a willing store   |
| Tray MCP                 | Search, every store with its own domain | Nothing                              | 60 a minute per IP, all stores together     | Yes          | No, only a reference | Not found             | Yes          | No                          | Confirmed    | **P0**, second             |
| UCP catalog              | Search, per store                       | Agent profile on own domain          | Of each platform                            | Optional     | No field             | No field              | Yes          | Depends                     | Confirmed    | P1                         |
| Shopify Global Catalog   | Search over all stores                  | Agent profile; free key for real use | 5 a second with a key                       | Partly       | No field             | Not found             | Yes          | Estimate, not a quote       | Confirmed    | P1, after the storage rule |
| WooCommerce Store API    | Search, every store                     | Nothing                              | Off by default                              | Yes          | Not found            | Depends on plugins    | Yes          | Needs a cart                | Confirmed    | P1                         |
| Wake MCP                 | Search, Storefront 2.0 only             | Not stated                           | Not stated                                  | Not stated   | Not stated           | Not stated            | Not stated   | Not stated                  | Partly       | P2, ask Wake               |
| VTEX                     | Search and simulation                   | Permission of the store              | No number found                             | Yes          | Reference            | In payment options    | Yes          | Yes, by CEP                 | Confirmed    | P2, with permission        |
| Magento, Adobe Commerce  | GraphQL, per store                      | Permission, in practice              | Query complexity 300                        | Not standard | Not standard         | Not verified          | Yes          | Needs a cart                | Partly       | P3                         |
| Loja Integrada           | Not found                               | Keys of the store                    | Not verified                                | Not verified | Not verified         | Not verified          | Not verified | Not verified                | Not verified | Not viable now             |
| Linx Commerce            | Not found                               | Keys of the store                    | Not verified                                | Not verified | Not verified         | Not verified          | Not verified | Not verified                | Not verified | Not viable now             |
| SAP Commerce             | OCC, per store                          | Permission of the store              | Not found                                   | Not verified | Not verified         | Not verified          | Not verified | Not verified                | Partly       | P3                         |

### Groceries at a glance

| Source                         | What it gives                   | Needs                           | Cost                 | GTIN        | Status    | Verdict                      |
| ------------------------------ | ------------------------------- | ------------------------------- | -------------------- | ----------- | --------- | ---------------------------- |
| Savegnago                      | Product pages from a sitemap    | Terms to be found               | Free                 | Not checked | Partly    | **P0**, first offers         |
| Covabra                        | Product pages from a sitemap    | Terms to be found               | Free                 | Not checked | Partly    | P1                           |
| Sonda Delivery                 | Product pages from a sitemap    | Nothing more found in its terms | Free                 | Not checked | Partly    | P1                           |
| Tenda                          | Product pages from a sitemap    | Terms to be found               | Free                 | Not checked | Partly    | P1, price by region          |
| Good Bom, Sam's Club, Atacadão | Product pages from a sitemap    | Terms to be read                | Free                 | Not checked | Partly    | P2                           |
| Enxuto, Carrefour, Extra       | Refused our reading             | Permission                      | -                    | -           | Confirmed | Not viable                   |
| Pão de Açúcar, Assaí           | No list of products found       | Terms to be read                | -                    | -           | Partly    | P3                           |
| iFood MCP                      | Search and cart                 | Review; CNPJ for production     | Not found            | Not found   | Confirmed | Wait for the answers         |
| Rappi, 99Food                  | For partners only               | Partnership                     | Not found            | -           | Partly    | Not viable                   |
| Busca Preço AM                 | Weekly CSV of sales in Amazonas | Nothing                         | Free, non-commercial | Yes         | Confirmed | **P0**, for tests of baskets |
| Economiza Alagoas              | API of sales in Alagoas         | E-mail with full name and CPF   | Free                 | Yes         | Confirmed | P2                           |
| Open Food Facts                | Names and GTINs, no prices      | Nothing                         | Free, ODbL           | Yes         | Confirmed | P1, for equivalence          |
| Open Prices                    | Daily file of shared prices     | Nothing                         | Free, ODbL           | Yes         | Confirmed | P3, almost no Brazil         |

### Freight at a glance

| Service          | Answers a buyer's question | Needs                             | Limits                | Sandbox                  | Status    | Verdict                 |
| ---------------- | -------------------------- | --------------------------------- | --------------------- | ------------------------ | --------- | ----------------------- |
| The store itself | Yes, what the buyer pays   | See the platform                  | See the platform      | -                        | Confirmed | **P1**, the real answer |
| Melhor Envio     | No, what a shipper pays    | Account                           | 250 a minute per user | Yes                      | Confirmed | Built; finish the login |
| SuperFrete       | No, what a shipper pays    | Account and token                 | Not found             | Yes                      | Confirmed | P3, a second opinion    |
| Frenet           | No, what a shipper pays    | Account and partnership by e-mail | Not found             | Tests in production      | Confirmed | P3                      |
| Loggi            | No, price of a partner     | Company id and token              | Not found             | A `stg` server is listed | Partly    | Not viable now          |
| Correios         | No, tariff of a sender     | Contract for private APIs         | Not found             | Not found                | Partly    | Not viable now          |
| Kangu            | -                          | -                                 | -                     | -                        | Partly    | Closed                  |

## Store platforms

### How many stores each platform has

The platforms do not publish this for Brazil. The only count found is from a company that sells lists of stores, [ecommercebase, October 2026](https://ecommercebase.com.br/blog/market-share-plataformas-ecommerce-brasil-2026): 197,622 active stores.

| Platform       | Stores | Share |
| -------------- | ------ | ----- |
| Nuvemshop      | 52,236 | 26.4% |
| Own system     | 38,033 | 19.2% |
| WooCommerce    | 30,386 | 15.4% |
| Tray           | 21,399 | 10.8% |
| Loja Integrada | 17,255 | 8.7%  |
| Shopify        | 14,148 | 7.2%  |
| VTEX           | 2,589  | 1.3%  |

Use it for the order, not for the exact numbers. We did not find how it counts, and it has at least one doubtful label: it lists Tauste as Loja Integrada, and the robots.txt of Tauste looks like Magento. It counts stores, not sales: VTEX has few stores, and many are large. Nuvemshop itself says [more than 180,000 active stores](https://nuvemshop.dev/) in Latin America.

### Nuvemshop

- **MCP** ([documentation](https://nuvemshop.dev/en-US/ai-agents/storefront-mcp), updated 2026-10-09). `POST https://<store-domain>/api/mcp`. Confirmed: "a public endpoint for shopper actions", with no login, no OAuth token and no API key. Read tools: `search_products` (text, brand, category, price range; 10 to 20 results), `get_promotions`, `get_free_shipping_promotions`, `get_shipping_methods`, `get_payment_methods`, `get_cart`, `order_tracking`.
- **What changes something:** `update_cart` creates a real cart. A freight price needs a cart and a CEP, so it is out until a person approves it ([ADR 0024](../adr/0024-cart-needs-a-person.md)).
- **Limit:** 200 tool calls in 60 seconds for each store, shared by every client. Ours has to stay far below it.
- **Storefront API** ([documentation](https://nuvemshop.dev/en-US/storefront-api/getting-started), [OpenAPI](https://storefront-api.tiendanube.com/openapi.json)). Much better fields: `barcode`, `mpn`, `sku`, `stock`, `price`, `promotional_price`. `shipping-options` quotes by CEP without a cart, and `payment-options`, still in the unstable version, gives prices such as Pix. But Nuvemshop has to enable each store. Without that the answer is `403 store_not_enabled`.
- **UCP:** [the help page](https://atendimento.nuvemshop.com.br/pt_BR/canais-de-venda/como-vender-por-assistentes-de-ia-na-minha-loja-nuvemshop-com-o-comercio-agentico-ucp) says it is active in all stores. It also says that buying this way is not available in Brazil yet. The endpoint was not found in the developer pages.
- **robots.txt** is [made by the platform, and the store cannot edit it](https://atendimento.nuvemshop.com.br/pt_BR/ferramentas-do-google/como-funciona-o-arquivo-robotstxt-na-nuvemshop). In [the one read](https://www.guerradigital.com.br/robots.txt), `/search/`, `/frete/`, cart and checkout are closed. `/api/` is not. So one rule should hold for all stores, and the client still checks each one.
- **Not verified:** the fields of the MCP's answers, limits on storage and comparison, and [the terms](https://www.nuvemshop.com.br/termos-de-uso), whose text did not load.

### Tray

- **MCP** ([documentation](https://developers.tray.com.br/ia/mcp-storefront)). `https://<store-domain>/mcp-app/storefront`. Confirmed: a public server that every store with its own domain has, "sem chave, token ou cadastro", open to third-party agents without a credential.
- **Tools:** store information, categories, product properties, `product-search` (up to 100 results, no pages), products and variants. `add-to-cart` is the only one that writes.
- **Fields:** variants have `ean`, `sku`, `price`, `promotional_price` and availability. For a product with variants the page says to use `price_summary.display_price`. No Pix price and no freight are documented.
- **UCP** is also there, at `/mcp-app/ucp`, for the catalog only. Its prices are in cents.
- **Limit:** 60 requests a minute for each IP address, over **all stores and both servers**, with the first handshake counted. This is the number that limits how many Tray stores one search may ask. A gateway shared by many people would hit it soon.
- **robots.txt:** [Brasiltronic](https://www.brasiltronic.com.br/robots.txt) closes cart, checkout and the old freight simulator, and not `/mcp-app`. It allows assistants that act for a person. Another store with the same signs, [Futfanatics](https://www.futfanatics.com.br/robots.txt), does not close it either. That this is the platform's default is not confirmed.
- **Not verified:** the platform's terms (the address tried answered 404), and limits on storage and comparison.

### UCP, the standard

- [The specification](https://ucp.dev/2026-08-25/specification/overview/) has `search_catalog`, `lookup_catalog` and `get_product`, over MCP or REST. Cart and checkout are separate capabilities that we would not use.
- [A variant](https://ucp.dev/2026-08-25/schemas/shopping/types/variant.json) has a price in the smallest unit of the currency, and may have `sku`, `barcodes`, `list_price`, `availability` and `seller`. **There is no field for the Pix price or for the MPN.** So the price of a UCP offer must not be shown as the Pix price.
- The agent sends the address of a public JSON profile with each call. For Tray it must be HTTPS, on the agent's own domain, without redirects and up to 256 KB. Each operator of the gateway would need one, or the project would publish one for all. That is a decision for the maintainer.
- [The list of supporters](https://ucp.dev/) includes VTEX, Carrefour, Shopee and SAP. That is a statement of support. It is not proof of an endpoint in Brazil.

### Shopify

- **Global Catalog** ([documentation](https://shopify.dev/docs/agents/catalog/global-catalog)). `https://catalog.shopify.com/api/ucp/mcp`. One search over all stores that take part, with filters for the country of delivery, price, stock and up to 50 store domains.
- **Each store** also answers at `https://<store-domain>/api/ucp/mcp` ([documentation](https://shopify.dev/docs/agents/catalog/storefront-catalog)). The older catalog tools at `/api/mcp` [were removed](https://shopify.dev/docs/apps/build/storefront-mcp): guides that cite them are out of date.
- **Access** ([documentation](https://shopify.dev/docs/agents/profiles/auth-and-rate-limiting)). It works without a key for trying. Those calls share one pool, and Shopify says not to use them in production. A free key needs an account and its terms. Keyed calls to a single store also need the buyer's IP address, which a scheduled job does not have and which is personal data. The Global Catalog does not need it.
- **Freight** is an estimate. Shopify says it is not a quote, and that a missing value does not mean free. We would keep it as `inferred` ([ADR 0016](../adr/0016-delivered-price.md)).
- **Rules** ([usage](https://shopify.dev/docs/agents/catalog#usage-guidelines), [API terms](https://www.shopify.com/legal/api-terms) of 2026-10-07). Confirmed: only for the experience of a shopper; price and stock for up to 10 minutes, other data for up to 24 hours; no bulk collection, no standing product database, no redistribution; no benchmarking; links stay as they came.
- **Some fields are written by a model:** description, options and condition may be marked as inferred. They are not evidence.
- **Coverage:** stores on the Starter plan or higher [take part automatically](https://help.shopify.com/en/manual/shopify-catalog/requirements). How many are Brazilian is not stated.
- **Storefront API without a token** is [documented](https://shopify.dev/docs/api/storefront) and has the barcode and SKU. The API terms still ask for the merchant's permission, except where Shopify authorizes it. `/products.json` was not found in the documentation: do not build on it.
- **robots.txt** of new stores, such as [Shopinfo](https://www.shopinfo.com.br/robots.txt), names UCP as the way for agents. Cart and checkout are closed.

### WooCommerce

- **Store API** ([documentation](https://developer.woocommerce.com/docs/apis/store-api/)). `GET /wp-json/wc/store/v1/products`. Confirmed: public, without authentication, made for customers. It has the SKU, the price and the stock. The GTIN is in `global_unique_id`, when the store fills it.
- **No Pix price:** in Brazil the Pix discount comes from plugins. Freight needs a cart, which is a write.
- **UCP** ([documentation](https://developer.woocommerce.com/docs/apis/store-api/ucp/)) exists since version 11.3. The store has to turn on "Allow AI assistants to shop your store". That is a clear permission, and the best signal for us.
- **robots.txt:** WordPress closes only `/wp-admin/` by default, and WooCommerce adds the cart links. Each store can change it.
- **For one adapter:** good, but each store is its own server, with its own version, plugins and terms. Prefer UCP where it is on. Use the Store API only for stores whose terms were read.

### Wake Commerce

- [Wake's MCP](https://wakecommerce.readme.io/docs/wake-storefront-mcp.md) (updated 2026-09-10) answers at `https://<store>/api/mcp`, only for stores on Storefront 2.0. It has `search_products`. The page says it is for partners of Wake, and does not say if a credential is needed.
- The GraphQL Storefront API needs the store's token.
- **Next step:** ask Wake if a third party may call it. Nothing to build before.

### VTEX

- **Intelligent Search v1** ([documentation](https://developers.vtex.com/docs/api-reference/intelligent-search-api-v1), July 2026) has the richest public search read here: EAN, reference, price, cash price (`spotPrice`), quantity, payment options and a CEP. The older `/api/catalog_system/pub/products/search` is now called the legacy search.
- **Checkout simulation** (`POST /api/checkout/pub/orderForms/simulation`) gives price, payment and freight by CEP. Its documentation says it needs no authentication.
- **Who it is for:** the documentation speaks to those who build the storefront of a store. We found no sentence that allows or forbids other programs. VTEX's terms were not found at the addresses tried.
- **robots.txt is the blocker.** The documented host, `{account}.vtexcommercestable.com.br`, closes everything in the three accounts that answered ([example](https://epocacosmeticos.vtexcommercestable.com.br/robots.txt)). On the domains of the stores it varies: [Bemol](https://www.bemol.com.br/robots.txt) closes `/api/`, and [Savegnago](https://www.savegnago.com.br/robots.txt) does not mention it. Checkout is closed almost everywhere, so the simulation is mostly out.
- **Limits:** no number was found, only [advice about answer 429](https://developers.vtex.com/docs/guides/best-practices-for-avoiding-rate-limit-errors).
- **UCP:** [VTEX announced it with Google for the United States](https://www.vtex.com/pt-br/press/vtex-vision-ai-native-commerce-suite-2026). Nothing was found for Brazil. Look again in some months: it would change this verdict.

### Magento and Adobe Commerce

[The GraphQL query for products](https://developer.adobe.com/commerce/webapi/graphql/schema/products/queries/products/) is documented and works for guests. Each store hosts, changes and protects its own, and there is no standard field for GTIN or Pix. Little is gained from one adapter. The pages with JSON-LD are the better way.

### Loja Integrada, Linx and SAP

- **Loja Integrada:** [the API reference](https://api-docs.lojaintegrada.com.br/) needs JavaScript, so only its title was read. Third parties describe keys of the merchant. No door for shoppers was found.
- **Linx Commerce:** the documentation did not open (`docs.linxcommerce.com.br` closed the connection). Not verified.
- **SAP Commerce:** [the OCC API](https://help.sap.com/doc/f3e9cc09ef5747adb4f70d9bf63fa726/2302/en-US/index.html) knows an `anonymous` user. Whether a store opens it is up to each store.

## Groceries and delivery

### Supermarkets with their own store

Only robots.txt and pages of terms were read. No product page was opened, so **JSON-LD, GTIN, Pix price and stock are not checked for any of them**.

| Store                                                         | Product list in robots.txt    | Closed to us                              | Terms                                                               |
| ------------------------------------------------------------- | ----------------------------- | ----------------------------------------- | ------------------------------------------------------------------- |
| [Savegnago](https://www.savegnago.com.br/robots.txt)          | Yes                           | Search, filters, login, checkout          | Not found: the address opens an empty page                          |
| [Covabra](https://www.covabra.com.br/robots.txt)              | Sitemap                       | Search, pages of results, login, checkout | Not found: the address opens an empty page                          |
| [Sonda Delivery](https://www.sondadelivery.com.br/robots.txt) | Sitemap                       | System paths only                         | [Read](https://www.sondadelivery.com.br/delivery/pagina/TermosUsuo) |
| [Tenda](https://www.tendaatacado.com.br/robots.txt)           | Yes                           | Search, `region_id`, login, cart          | Not found: 404                                                      |
| [Good Bom](https://www.goodbom.com.br/robots.txt)             | Sitemap                       | Search                                    | Not found: 404                                                      |
| [Atacadão](https://www.atacadao.com.br/robots.txt)            | Sitemap                       | Search, checkout                          | Not read                                                            |
| [Sam's Club](https://www.samsclub.com.br/robots.txt)          | Sitemap                       | Login, cart, checkout                     | Not read                                                            |
| [Pão de Açúcar](https://www.paodeacucar.com/robots.txt)       | Not noted                     | Search, checkout, user pages              | Not read                                                            |
| [Assaí](https://www.assai.com.br/robots.txt)                  | Site of the company, no store | 10 seconds between requests               | Not read                                                            |

- **Why Savegnago first.** Its robots.txt allows by name the assistants that visit for a person, and lists its products in twelve sitemaps. That is the clearest welcome we found in a supermarket. `/api` is not mentioned, but we would use the pages.
- **What can stop it.** If the page shows a price only after a region is chosen, the price is unknown, and we do not work around it. The region would have to be stated next to the price.
- **Sonda's terms** were read and have no rule about programs that read the site. They do say that its prices hold only on its own site, and that it does not answer for prices shown by comparison sites. So each offer needs the link and the time of reading.
- **Refused:** the terms of Enxuto and of Carrefour answered 403, and so did the robots.txt of Extra. We stopped there.

### iFood, Rappi and 99Food

- **iFood:** still the best long-term source. Nothing new against [what was already read](IFOOD.md): a security review, a CNPJ for production, and open questions about comparison and storage.
- **Rappi:** [the developer portal](https://dev-portal.rappi.com/en/) is for partners that manage menus, orders and stores. It has nothing for a buyer. [robots.txt](https://www.rappi.com.br/robots.txt) closes `/api`, search and basket. Not viable.
- **99Food:** no portal for developers was found, and [robots.txt](https://99app.com/robots.txt) closes the Brazilian pages. Not viable.

### Prices from receipts, published by states

These are prices of **past sales**, not offers. Nobody has to sell at them. In the gateway they would be a reference next to an offer, never an offer.

- **[Busca Preço AM](https://buscapreco.sefaz.am.gov.br/dados-abertos) (Amazonas).** Confirmed. It is a page of open data with one ZIP a week. The newest is of 2026-12-28, has 216 MB and 4,142,785 rows, and covers 2026-12-21 to 2026-12-27. Five weeks were online. Fields: description, GTIN when given, last price, date, number of sales, name of the market, city, address and position. License: CC BY-NC 4.0, with credit to the author. There is no robots.txt (404). The files were not downloaded.
  - **Care:** the non-commercial license does not fit a paid service, so the data stays out of the repository and out of the default setup. The name of a small business may be the name of a person: drop it in tests, or keep only an internal id.
- **[Economiza Alagoas](https://economizaalagoas.sefaz.al.gov.br/desenvolvedor.htm) (Alagoas).** Confirmed. It is a free official API of sales. The token is asked by e-mail with the full name, the CPF and the name of the project. [Prices are without discounts](https://economizaalagoas.sefaz.al.gov.br/ajudaEconomizaAlagoas.htm), from the last 10 days. Its manual answered 403, so limits and fields were not read.
- **[Preço da Hora Bahia](https://precodahora.ba.gov.br/termos/termosecondicoes.pdf).** Not viable. The terms allow personal use only, and forbid copying.
- **Preço da Hora Paraíba.** Not viable. It shows a CAPTCHA to programs.
- **[Menor Preço, Paraná](https://menorpreco.notaparana.pr.gov.br/) and Menor Preço Brasil.** No documented API and no file to download were found.
- **São Paulo.** No public source of prices by product was found. [Its receipt services](https://portal.fazenda.sp.gov.br/servicos/nfce) serve whoever has the receipt, and the company that issued it. Looked at again on 2027-01-02: [groceries](GROCERIES.md#receipts).

### Open Food Facts and Open Prices

- **[Open Food Facts](https://openfoodfacts.github.io/openfoodfacts-server/api/):** 15 product reads and 10 searches a minute for each IP address, and daily files. License ODbL. It has no prices. It can say which brand, size and unit a GTIN has, and that is what comparing baskets needs.
- **[Open Prices](https://huggingface.co/datasets/openfoodfacts/open-prices):** [its guide](https://github.com/openfoodfacts/open-prices/blob/main/API.md) allows 120 requests a minute, but its robots.txt closes `/api/`. By our rules, only the daily file is left. An earlier count found 97 prices in reais. Too few to use.

## Freight

**A broker answers another question.** Melhor Envio, SuperFrete and Frenet say what a sender would pay a carrier for a box. The buyer pays what the store decides. So their numbers stay `inferred` and are never added to a price ([ADR 0016](../adr/0016-delivered-price.md)).

**What the store itself says** is the real answer, and some platforms now document it:

| Platform                 | How                                 | Can we use it now                          |
| ------------------------ | ----------------------------------- | ------------------------------------------ |
| Nuvemshop Storefront API | `shipping-options`, by CEP, no cart | Only for stores that Nuvemshop enabled     |
| Nuvemshop MCP            | `get_shipping_methods`, with a cart | Names of the methods only, without a cart  |
| Shopify Global Catalog   | Estimate in the answer of a search  | As an estimate, after the storage rule     |
| WooCommerce              | Cart with an address                | No, it writes a cart                       |
| VTEX                     | Checkout simulation, by CEP         | No, closed in robots.txt almost everywhere |
| Tray                     | Not documented                      | No                                         |

A CEP is personal data. Sending it to a store is a new kind of sharing, so the person has to choose it.

- **Melhor Envio:** already built, and waits for an account. [250 requests a minute for each user](https://docs.melhorenvio.com.br/reference/faq.md), a token of 30 days and a sandbox. There is also [an official MCP](https://docs.melhorenvio.com.br/docs/mcp-server-melhor-envio.md), which we do not need: it can also buy labels.
- **SuperFrete:** [free, without a monthly fee](https://superfrete.readme.io/reference/primeiros-passos.md), with a sandbox and a token from the account's page. [One quote](https://superfrete.readme.io/reference/cotacao-de-frete.md) covers Correios, Jadlog, Loggi and J&T. It asks for a contact e-mail in the User-Agent. The simplest second broker, if one is ever needed.
- **Frenet:** [free for partners](https://docs.frenet.com.br/docs/getting-started.md), and it asks for [an e-mail to the partnership team](https://docs.frenet.com.br/docs/pr%C3%A9-requisitos-checklist-para-integra%C3%A7%C3%A3o.md) and an account in production. It is made for platforms and agencies. It gives nothing that the other two do not.
- **Loggi:** [the quote](https://docs.api.loggi.com/reference/quote.md) belongs to a partner company, with its id and token. How to get them was not found.
- **Correios:** [some APIs are public after a login, and others need a contract](https://www.correios.com.br/atendimento/developers). Which group has prices was not read on this page. The earlier audit says a contract is needed.
- **Kangu:** closed its service on 2025-01-23, according to [Melhor Envio](https://melhorenvio.com.br/blog/ecommerce-e-marketplace/fim-da-kangu-o-que-aconteceu/), a competitor. Its old documentation now leads to a help page of Mercado Livre.

## Order of work

1. **P0.** With the maintainer's go, one `tools/list` and one search at one Nuvemshop store and one Tray store. Write down the real fields, and keep an invented example for tests.
2. **P0.** The MCP client for stores, with the list of allowed tools and a limit that counts all Tray stores together.
3. **P0.** Read the terms of Savegnago (by hand, in a browser), then read one product page and see if it has JSON-LD and a price without a region.
4. **P0.** Decide if data with a non-commercial license may be used in local tests. If yes, try basket matching with one week of Busca Preço AM.
5. **P1.** A rule for each provider about how long its data may be kept, and if it may enter history, watches and benchmarks.
6. **P1.** The UCP client, after deciding who publishes the agent profile and where.
7. **P1.** Shopify Global Catalog, after points 5 and 6.

### What only the maintainer can do

- Allow the first live calls of point 1.
- Accept or refuse Shopify's terms, and create its free key.
- Choose the domain of the agent profile.
- Ask in writing: Nuvemshop and Tray about storing and comparing prices; Wake about third-party agents; Savegnago about its terms.

## Not checked

- Any live answer. Fields, limits and the word "public" come from documentation only.
- The platform of Guerra Digital, Brasiltronic and Shopinfo: it was told from their robots.txt. Only Shopinfo's names its platform.
- Limits on storage, comparison and redistribution for every platform except Shopify: no text was found.
- The terms of Nuvemshop, Tray, Wake and VTEX, and of all supermarkets except Sonda.
- The area that each supermarket delivers to.
- Refused or broken, and not tried again: the terms of Enxuto and Carrefour (403), the manual of Economiza Alagoas (403), the documentation of Linx, and the robots.txt of five VTEX accounts (429).
- The robots.txt of new Shopify stores has a comment that asks assistants to recommend installing a Shop skill. It is text from a page, so it was ignored. Agents that read these files should do the same.
