# Integration matrix: marketplaces, affiliates and discovery

Read on 2027-01-01, for V1C-139. It settles the rows that the [provider audit](PROVIDER-AUDIT.md) and [the research on acquisition](ACQUISITION-AND-ACTIONS.md) left open. Store platforms, groceries and freight are in another document. It is not legal advice.

No account was created, no terms were accepted, no credential was used, and no search endpoint was called. So **nothing here was tried with real products**. What a page says and what a service does can differ, as [Lomadee showed](PROVIDER-AUDIT.md#lomadee-live).

| Status           | What it means here                                                                                        |
| ---------------- | --------------------------------------------------------------------------------------------------------- |
| Confirmed        | Read on the owner's own page, which is linked                                                             |
| Partly confirmed | Seen only as an excerpt of the owner's page in a search engine, or the page leaves out part of the answer |
| Not verified     | Only third parties say it, or nobody does                                                                 |

"Not found" means that we looked and the owner's pages do not say it. It does not mean "no".

## What to do with this

### Worth a sign-up, in this order

1. **Magalu MCP for buyers.** The only official product search of a large Brazilian retailer, made for buyers, that we found. It gives the Pix price, the seller, availability and the delivery cost to a CEP.
   - *It asks for:* a personal Magalu customer account with at least one saved address, a login in the browser, and accepting the [terms of the shopping MCP](https://developers.magalu.com/docs/legal/mcp-compras-termos-de-uso) (version of 2026-11-25). No CNPJ.
   - *Before accepting:* the login asks for six permissions, and two of them change carts and place orders. Whether fewer can be granted is not documented. The terms forbid making the access available to other people.
2. **Mercado Livre developer app.** Free to try, and it answers the largest open question with three calls: `/products/search`, then `/products/{id}`, and `/sites/MLB/search` to see it refused.
   - *It asks for:* a real Mercado Livre account whose holder data was validated (which can take up to 72 hours), a name, a description, a purpose, an estimated number of users, an HTTPS redirect address, and a choice of permissions. Somebody has to read the [terms](https://developers.mercadolivre.com.br/pt_br/termos-e-condicoes) in a browser first: see clause 7.4.
3. **Awin Brasil.** KaBuM and Dafiti take individuals. Fast Shop, Carrefour and Mobly do not.
   - *It asks for:* the sign-up form, being an adult, and an advertising space such as a site, an app or an e-mail service. It may ask for a small deposit, which comes back with the first commission. Awin may refuse. Then each store approves.
   - *First step after that:* download the list of feeds and count the rows whose region is Brazil. We found no proof that one Brazilian store publishes a feed.
   - *Before building:* ask Awin in writing if a price comparison that runs on a person's own machine is an accepted use. Clause 10.7 limits the data to the purposes of the contract.
4. **Shopee affiliate programme.** Only if 1 to 3 leave a gap.
   - *It asks for:* a Shopee account, 18 years or more, a CPF or CNPJ, an active Maree account as an individual, a PIS, NIS, NIT or PASEP number, and the channels where links will be shown. Shopee decides. That the API comes with it is said by third parties only.

Not worth a sign-up now: Amazon (10 sales in 30 days), AliExpress, Rakuten, Admitad, Impact and CJ. The reasons are in their sections.

### Worth building without a sign-up

- **A provider for UCP**, the [Universal Commerce Protocol](#ucp-in-the-stores-own-domain). Two of the 25 stores that the gateway may already read publish one, and Nuvemshop says that it is rolling it out to all its stores. One client would serve Magalu too, whose tools follow the same style. It needs a public page with the profile of our agent, and somebody to accept Shopify's terms for the stores that run on Shopify.
- **A daily copy of the Lomadee catalogue.** Lomadee now documents a way to read all of it and says "sync once a day". A local index with barcodes would go around its loose search. The prices stay stale until the page of the store is read.

### Rules that change the design

- **How long a value may be kept depends on the source.** Shopify: 10 minutes for price and stock. Amazon: 1 hour for offers in its guide, 24 hours in its licence. Brave: nothing. The database of the gateway keeps observations and their history, so each provider needs its own retention, and some need "do not store".
- **A watch is not a search.** Shopify forbids "systematic or automated data collection". Magalu does not mention unattended use. Until somebody has an answer, these sources should answer a person who is asking, and not feed watches.
- **Access may be personal.** Magalu's terms bind the access to one person. The gateway for other machines should leave Magalu out unless only that person uses it.

### Corrections to the earlier documents

| What was written                                               | What we read now                                                                                                                                     |
| -------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| Mercado Livre: "a migration deadline (25/10/2026) is reported" | It is for reading many items or users at once (`/items?ids=`, `/users?ids=`), which moved to `/items/bulk` and `/users/bulk`. It is not about search |
| Mercado Livre MCP: "unknown, may be seller-oriented"           | It is for developers: two tools, which search and read the documentation. No products                                                                |
| Amazon: "e.g. 3 in 180 days"                                   | Two different rules: 3 sales in 180 days to stay in the programme, and 10 sales in the last 30 days to use the API                                   |
| Magazine Luiza: "out"                                          | Its pages are still out. Its official MCP is another way in, offered by Magalu itself                                                                |
| Brave: results may not be used "to benchmark"                  | The clause is about improving AI models or services. The ban on storing results is the one that stops us                                             |
| Google search API: "closed to new customers"                   | Also ends for existing customers on 2027-01-01                                                                                                       |

## Summary

"Buyer search" says if it finds products for somebody who wants to buy. An API that manages a seller's own listings does not.

| Integration             | Kind                   | Buyer search             | Needs                           | Status           | Verdict               |
| ----------------------- | ---------------------- | ------------------------ | ------------------------------- | ---------------- | --------------------- |
| Magalu MCP for buyers   | MCP                    | Yes                      | Magalu customer account         | Confirmed        | After sign-up, first  |
| UCP of each store       | MCP and REST           | Yes, one store at a time | Public agent profile            | Confirmed        | Now                   |
| Lomadee                 | Official API           | Yes, loose               | Key (have it)                   | Confirmed        | Now, daily copy       |
| Mercado Livre catalogue | Official API           | Yes, for catalogue pages | App, validated account          | Partly confirmed | After sign-up, second |
| Awin Brasil             | Feed                   | No, local index          | Account, approval of each store | Partly confirmed | After sign-up, third  |
| Shopee Affiliate        | Official API           | Reported                 | CPF, Maree, PIS, approval       | Not verified     | After sign-up, fourth |
| Shopify Global Catalog  | MCP                    | Yes, all Shopify stores  | Public agent profile, or a key  | Confirmed        | Test coverage first   |
| Mercado Livre search    | Official API           | No longer documented     | -                               | Partly confirmed | Not viable            |
| Mercado Livre MCP       | MCP                    | No, documentation only   | App or login                    | Partly confirmed | Not viable            |
| Amazon Creators API     | Official API           | Yes                      | 10 sales in 30 days             | Confirmed        | Not viable now        |
| Shopee Open Platform    | Official API           | No, for sellers          | Seller or partner               | Not verified     | Not viable            |
| AliExpress Affiliate    | Official API           | Reported                 | Affiliate account, app          | Not verified     | Not viable now        |
| Magalu Open API         | Official API, CLI, MCP | No, for sellers          | Seller's consent                | Confirmed        | Not viable            |
| Influenciador Magalu    | Affiliate programme    | No API found             | CPF, approval                   | Partly confirmed | Not viable            |
| Americanas              | -                      | No API found             | -                               | Partly confirmed | Pages only            |
| Casas Bahia             | -                      | No API found             | -                               | Not verified     | Not viable            |
| Rakuten Advertising     | Official API           | Yes, of joined stores    | Publisher account, approval     | Partly confirmed | Not viable now        |
| Admitad                 | Feed                   | No, local index          | Publisher account               | Partly confirmed | Not viable now        |
| Impact                  | Official API           | Yes, of joined stores    | Partner account                 | Confirmed        | Not viable now        |
| CJ                      | Official API           | Yes                      | Publisher account, token        | Partly confirmed | Not viable now        |
| Buscapé and Zoom        | Site                   | No API found             | -                               | Confirmed        | Not viable            |
| Pelando                 | Site                   | No API found             | -                               | Confirmed        | Not viable            |
| Promobit                | Site                   | No API found             | -                               | Partly confirmed | Not viable            |
| Google Shopping         | Site                   | No API found             | -                               | Partly confirmed | Not viable            |
| Google Merchant API     | Official API           | No, for sellers          | Merchant Center account         | Confirmed        | Not viable            |
| Google Custom Search    | Official API           | Web pages                | Closed                          | Confirmed        | Not viable            |
| Brave Search API        | Official API           | Web pages                | Credit card                     | Confirmed        | Not viable            |
| SearXNG                 | Metasearch             | Web pages                | Own server                      | Confirmed        | Not now               |
| Common Crawl            | Dataset                | Addresses of pages       | Nothing                         | Confirmed        | Now, for hosts only   |
| ACP of OpenAI           | Protocol               | No, feeds go to OpenAI   | -                               | Partly confirmed | Not viable            |

What each one says about a product, for those that can find one:

| Integration             | Pix price           | Stock              | Freight              | GTIN or EAN             | MPN          | SKU          |
| ----------------------- | ------------------- | ------------------ | -------------------- | ----------------------- | ------------ | ------------ |
| Magalu MCP              | Yes                 | Yes, availability  | Yes, by CEP          | Not found               | Not found    | Not found    |
| UCP (the standard)      | Not in the standard | Yes, availability  | At checkout          | Optional                | Not found    | Optional     |
| Shopify Global Catalog  | Not found           | Yes, availability  | Estimate             | Not found               | Not found    | Not found    |
| Lomadee                 | No                  | Yes                | No                   | `ean`                   | No           | Not found    |
| Mercado Livre catalogue | Not found           | Not found          | Partly, in the offer | Search accepts it       | Via keywords | Not found    |
| Amazon Creators API     | Not found           | Yes, availability  | Not found            | `eans`, `upcs`, `isbns` | Not checked  | Not checked  |
| Awin                    | No                  | Yes, in the format | Optional             | Yes, in the format      | Yes          | Not found    |
| Impact                  | No                  | Yes                | `ShippingRate`       | Yes                     | Yes          | `ParentSku`  |
| CJ                      | Not found           | Partly             | Not found            | Partly                  | Partly       | Not found    |
| Rakuten Advertising     | Not found           | Not found          | Not found            | Not found               | Not found    | Not found    |
| Shopee, AliExpress      | Not verified        | Not verified       | Not verified         | Not verified            | Not verified | Not verified |

"In the format" means that the feed has a place for it. Whether a store fills it in is another question.

## Marketplaces

### Magalu MCP for buyers

- **Kind:** official MCP, in beta. `https://mcp.magalu.com/commerce`, streamable HTTP. [Overview](https://developers.magalu.com/docs/mcp/overview), [for developers](https://developers.magalu.com/docs/mcp/commerce/developers), [tools](https://developers.magalu.com/docs/mcp/commerce/tools).
- **For a buyer:** yes. `search_catalog` (price range, order, pages), `get_product` (description, availability, prices, seller) and `quote_shipping` (cost and time of each option, by CEP) only read. Others fill a cart and place an order paid with Pix.
- **Fields:** `price` is the price in cash, charged on Pix. `installments` is the best card offer and is valid only on the site or app. `list_price` is a reference and not a sign of a promotion. Values are in cents. No list of response fields is published, so barcode, MPN and SKU were not found.
- **Brazil:** Magalu and the sellers of its marketplace. Whether KaBuM or Netshoes are in it is not said.
- **Account:** individuals with an active ID Magalu and legal capacity to buy. No CNPJ and no approval step found.
- **Authentication:** OAuth 2.1 with dynamic client registration. The client must send `resource=https://mcp.magalu.com/commerce`. Reading products needs only `open:commerce-navigations-buyer:read`, but the page says that the login asks for six permissions.
- **Limits and cost:** a limit for each account, shared with the seller's MCP; the number is not published. No price found.
- **Storing and comparing:** the [terms](https://developers.magalu.com/docs/legal/mcp-compras-termos-de-uso) do not mention either. They allow "another MCP client" besides Claude and ChatGPT. They forbid going around limits, overloading the service, resale at scale, and making the access available to third parties. They ask for an explicit confirmation before an order.
- **Sandbox:** none found for buyers.
- **Evidence:** confirmed, on Magalu's pages and its [public OAuth metadata](https://mcp.magalu.com/.well-known/oauth-protected-resource/commerce). Nobody logged in.
- **Verdict: first, after the sign-up.** Call only the three tools that read, by an allowlist in our code, and ask for only the `commerce:catalog` and `commerce:shipping` groups with `X-MCP-Toolsets`. The other tools stay out until [ADR 0024](../adr/0024-cart-needs-a-person.md) is settled. Keep the token apart from other credentials: it can place orders.

### Mercado Livre: catalogue and buy box

The developer site answered 403 to our tool, and we did not try another way in. Everything here comes from excerpts of its pages in a search engine, so it is **partly confirmed** at best.

- **Kind:** official API. [Product search](https://developers.mercadolivre.com.br/pt_br/buscador-de-produtos), [competition in the catalogue](https://developers.mercadolivre.com.br/pt_br/concorrencia-em-catalogo), [creating an app](https://developers.mercadolivre.com.br/pt_br/crie-uma-aplicacao-no-mercado-livre).
- **For a buyer:** not made for one, and maybe useful. `GET /products/search` takes `site_id` (`MLB`) and either `q` or `product_identifier` (EAN, UPC, ISBN), and finds catalogue pages, so that sellers can list on them. `GET /products/{id}` has `buy_box_winner`, the offer that is winning, with `price`, `currency_id`, `seller_id`, condition, shipping and official store. It is empty when nobody competes. There is also a range of prices.
- **Not covered:** listings outside the catalogue, and every offer of a product. `/products/{id}/items` was not found in the documentation.
- **Is there a working search for an app that is not a seller?** Not verified. The documentation asks for a token and describes the purpose for sellers. No page that we saw says that a buyer's account is refused, or accepted. Only a call with a real token answers it.
- **Account:** see the sign-up list above. Up to five apps for each person. A company account is recommended, not required.
- **Limits and cost:** no general number found; the terms leave it to Mercado Livre. No price found.
- **Storing and comparing:** clause 7.4 forbids selling, distributing, copying or storing the content to harm Mercado Livre or to develop competing services. Whether a personal comparison is one has to be read in full, or asked.
- **Sandbox:** test users exist for sellers. Not checked further.
- **Verdict: second, after the sign-up,** as a test of three calls before any code. If `/products/search` answers, it finds by barcode, which few sources do.

### Mercado Livre: `/sites/MLB/search`

- **What we found:** the [page on items and searches](https://developers.mercadolivre.com.br/pt_br/itens-e-buscas) marks the searches by seller as deprecated, in favour of `/users/{id}/items/search`, which lists the seller's own items. The search by nickname has no replacement. A search by words for the public was not among the excerpts.
- **Reported by third parties:** 403 even with a valid token, and a community MCP [dropped its search](https://cdn.jsdelivr.net/gh/lumile/mercadolibre-mcp@main/README.md) because of it.
- **Evidence:** partly confirmed.
- **Verdict: not viable.** Call it once in the test above, to record the answer.

### Mercado Livre MCP

- **Kind:** official MCP. `https://mcp.mercadolibre.com/mcp`. [Repository](https://github.com/mercadolibre/mercadolibre-mcp-server), [documentation](https://developers.mercadolivre.com.br/pt_br/server-mcp).
- **For a buyer:** no. Two tools are documented, `search_documentation` and `get_documentation_page`. They help somebody who writes an integration.
- **Account and authentication:** the repository asks for an access token of an app; newer pages speak of OAuth by the client.
- **Evidence:** the address is confirmed in the owner's repository. The list of tools is partly confirmed, from excerpts that may be more than a year old.
- **Verdict: not viable** for offers.

### Amazon Creators API and Associates Brasil

- **Kind:** official API. [Introduction](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/introduction), [rates](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/concepts/api-rates), [Brazil](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/locale-reference/brazil). PA-API 5 [answers 403](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/paapiv5-deprecation).
- **For a buyer:** yes. `SearchItems`, `GetItems`, `GetVariations` and `GetBrowseNodes`, in `pt_BR` and BRL. Offers are only those featured on the product page. The [resources](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/api-reference/resources/item-info) include barcodes, price, availability and seller. Delivery cost was not found.
- **Account:** being accepted in Associates, and **10 qualifying sales in the last 30 days**. Access ends after 30 days without sales. To stay in the programme, [3 sales in 180 days](https://associados.amazon.com.br/help/node/topic/G8TW5AE9XL2VX9VM); orders of one's own do not count. It asks for a public site with original content, or a social page with a following of about 500. Whether a CPF is enough was not found.
- **Limits and cost:** 1 request a second and 8,640 a day at first, then by revenue. Ten products in one call count as one. No fee found.
- **Storing and comparing:** the [guide](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/concepts/best-programming-practices) says 1 hour for offers and 1 day for the rest. The [Brazilian policies](https://associados.amazon.com.br/help/operating/policies) say up to 24 hours. They accept a comparison with other stores on the member's own site if it shows the lowest "new" price. They forbid data mining, and use to develop or improve language models.
- **Sandbox:** none found.
- **Evidence:** confirmed.
- **Verdict: not viable now.** A personal tool does not make ten sales a month for other people.

### Shopee Open Platform

- **Kind:** official API, `open.shopee.com`. Our tool could not read the site.
- **For a buyer:** no, according to [third-party guides](https://www.odoo.com/documentation/19.0/applications/sales/sales/shopee_connector/setup.html): it manages a shop's products, orders and deliveries. They mention a partner id and key, a sandbox, and an address for Brazil that may not work for everybody.
- **Limits, cost and terms:** not verified.
- **Verdict: not viable.** It is for sellers.

### Shopee Affiliate API

- **Kind:** affiliate programme ([site](https://affiliate.shopee.com.br/)) with an API that Shopee does not document in public.
- **For a buyer:** [third parties](https://apify.com/viralanalyzer/shopee-affiliate-products) describe a GraphQL API at `open-api.affiliate.shopee.com.br/graphql`, with a product query, an app id and secret, SHA-256 signatures, and a limit that answers with error 10030. **None of it was found on a page of Shopee.**
- **Account:** confirmed in its [requirements](https://help.shopee.com.br/portal/10/article/163025): see the sign-up list above. Companies also need an approved tax registration from 2027-01-01 (excerpt).
- **Storing and comparing:** the [terms](https://help.shopee.com.br/portal/10/article/124094) mention no API, forbid automated extraction from the platform, and let Shopee refuse anybody. Comparing prices is not mentioned.
- **Limits, cost and sandbox:** not verified.
- **Verdict: fourth, after the sign-up.** The first thing to look for in the panel is the official documentation and its terms. No code before that.

### AliExpress Affiliate API

- **Kind:** official API. The [documentation](https://openservice.aliexpress.com/doc/doc.htm) needs JavaScript, and the [help on the API](https://portals.aliexpress.com/help/help_center_API.html) needs a login, so neither was read.
- **For a buyer:** the [portal](https://portals.aliexpress.com/) says that the API queries product details and orders (excerpt). Third parties name `aliexpress.affiliate.product.query`. Some functions need the "Advanced API" permission (excerpt).
- **Brazil:** the programme [AliExpress BR & LATAM](https://ui.awin.com/merchant-profile/18879) is on Awin and pays in BRL. Prices in BRL, delivery to Brazil and import taxes in the API: not verified.
- **Account, limits, cost, storing and sandbox:** not verified.
- **Verdict: not viable now.** The total that a person pays depends on taxes and delivery, and we have no proof that the API states them. Look at it again through Awin.

### Magalu Open API

- **Kind:** official API, with a command line tool to register the app and [an MCP for sellers](https://developers.magalu.com/docs/mcp/). [Documentation](https://developers.magalu.com/docs/).
- **For a buyer:** no. It is for sellers, channels and carriers. OAuth 2.0 through ID Magalu, with the seller's consent for each store. A sandbox exists (excerpt); we did not read its page.
- **Account and limits:** the [guide](https://developers.magalu.com/docs/first-steps/create-an-application/) mentions neither a CNPJ nor an approval of the app. Limits and cost were not found.
- **Evidence:** confirmed.
- **Verdict: not viable.** Use the MCP for buyers.

### Influenciador Magalu, the affiliate programme

- **Kind:** affiliate programme, formerly Parceiro Magalu. [Site](https://www.magazinevoce.com.br/).
- **For a buyer:** no API and no feed found. A member gets a shop page and links.
- **Account:** approval by Magalu, and CPF, PIS and bank data to be paid (excerpt).
- **Evidence:** partly confirmed. The terms answered with a CAPTCHA, and we stopped there.
- **Verdict: not viable.**

### Americanas

- **For a buyer:** no API found. Its [llms.txt](https://americanas.com.br/llms.txt), revised on 2026-12-10, describes the store for assistants and mentions neither an API nor an MCP. It asks them not to assume stock, free delivery or who the seller is.
- **For sellers:** third parties describe keys made in the seller's panel. No public documentation found.
- **Affiliates:** third parties say that it is on Awin. We found no profile there.
- **Evidence:** partly confirmed.
- **Verdict: pages only.** Its robots.txt allowed product pages in December. It had no UCP profile today.

### Casas Bahia

- **For a buyer:** no API found. The store refused its robots.txt in December, so its pages are out.
- **For sellers:** third parties describe a token from the seller's portal.
- **Affiliates:** a profile on Awin (17629) shows up in search engines and answered 404 to us.
- **Evidence:** not verified.
- **Verdict: not viable.** Look for it in Awin's list if that account exists one day.

## Commerce protocols

### UCP in the store's own domain

- **Kind:** open standard, [Universal Commerce Protocol](https://ucp.dev/2026-08-25/specification/overview/), version 2026-08-25. A store publishes `/.well-known/ucp`, which says what it offers and where, over MCP or REST.
- **For a buyer:** yes, when the profile lists `dev.ucp.shopping.catalog.search`. The [catalogue](https://ucp.dev/2026-08-25/specification/shopping/catalog/) has price, list price, availability and seller, and optionally SKU and [barcodes](https://ucp.dev/2026-08-25/schemas/shopping/types/variant.json). The standard has no place for a Pix price in the catalogue, and says that only the checkout is binding. Delivery cost belongs to the checkout.
- **Brazil:** we read `/.well-known/ucp` once on the 25 stores of [the audit](PROVIDER-AUDIT.md#stores-that-the-gateway-may-read-by-itself) that allow product pages, where robots.txt allowed it. The results are below.
- **Authentication:** none for the catalogue in Shopify's case, and not stated by Nuvemshop. Every request has to name a public address with the profile of the agent, which the store reads. So one public page is needed, even for a gateway that runs at home.
- **Limits and cost:** set by each store. For [stores on Shopify](https://shopify.dev/docs/agents/catalog/storefront-catalog), up to 250 products a page, and a rate for each store that is not published.
- **Storing and comparing:** Shopify's [rules](https://shopify.dev/docs/agents/catalog) cover its stores: 10 minutes for price and availability, 24 hours for titles and descriptions, no systematic collection, no standing product database, no redistribution. Using it means accepting its [API terms](https://www.shopify.com/legal/api-terms). **We did not find the terms of Nuvemshop's endpoint**, and its host has no robots.txt.
- **Sandbox:** the standard has a [playground](https://ucp.dev/). Not checked.
- **Evidence:** confirmed for the two profiles and the standard. The endpoints were not called.
- **Verdict: build it now.** It is the cheapest way to more stores that state what they offer to agents. Start with the two below, once the terms are accepted.

| Answer to `/.well-known/ucp`      | Stores                                                                                                                                                                          |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A profile with search of products | Guerra Digital (hosted by Nuvemshop, MCP and REST), Shopinfo (hosted by Shopify, MCP)                                                                                           |
| A web page, and not a profile     | Chipart, Brasiltronic, Novo Mundo                                                                                                                                               |
| 404                               | KaBuM, Patoloco, Havan, Colombo, Gazin, eFácil, Nagem, Oficina dos Bits, Rocketz, ITX Gamer, StudioPC, Ibyte, Bringit, Americanas, Mobly, MadeiraMadeira, Bemol, Webcontinental |
| 403 or 503                        | Gigantec, Fast Shop                                                                                                                                                             |

Nuvemshop [says](https://www.nuvemshop.com.br/blog/ucp/), on a page updated on 2026-12-21, that UCP is available to all its stores without anything to set up, and also that the release is gradual. Payment stays in the store's checkout.

### Shopify Global Catalog

- **Kind:** official MCP that follows UCP. `https://catalog.shopify.com/api/ucp/mcp`. [Documentation](https://shopify.dev/docs/agents/catalog), [reference](https://shopify.dev/docs/agents/catalog/mcp.md).
- **For a buyer:** yes, across all stores on Shopify, and the page recommends it for comparison shopping. Filters: destination with postal code, price, condition, stores. It returns price, availability, seller, address and an estimate of the delivery.
- **Brazil:** **not verified.** `ships_to` accepts any country. No page says how many Brazilian stores are in. [Requirements for stores](https://help.shopify.com/en/manual/shopify-catalog/requirements) name no country; an older version of that page asked for delivery to the United States or Canada (excerpt). Offers of stores outside Shopify cover only the United States.
- **Authentication and limits:** the profile of the agent, without a key. Requests without a key share one pool and [are not meant for production](https://shopify.dev/docs/agents/profiles/auth-and-rate-limiting). A key from the Dev Dashboard gives 5 requests a second.
- **Cost:** none found. **Sandbox:** none found.
- **Storing and comparing:** the same rules as above.
- **Evidence:** confirmed, except for Brazil.
- **Verdict: test the coverage first.** After the maintainer accepts Shopify's terms, ask for five common products with `ships_to` `BR` and count the sellers and the prices in BRL. If few come, use only the stores' own endpoints.

### ACP and the shopping of ChatGPT and Google

- **ACP:** [merchants send their products to OpenAI](https://developers.openai.com/commerce). No API was found that lets somebody else search them, and no Brazilian store that offers ACP. Partly confirmed. **Not viable.**
- **Google's checkout with UCP:** [for products eligible in the United States](https://support.google.com/merchants/answer/16837055) (excerpt). Brazil was not in what we read. It is a place to sell, not an API to search. **Not viable.**

## Affiliate networks

### Lomadee

- **Kind:** official API, already integrated. [Documentation](https://docs.lomadee.com.br/api-reference/introduction), [product endpoint](https://docs.lomadee.com.br/api-reference/affiliate/products/all.md), [OpenAPI](https://docs.lomadee.com.br/api-reference/openapi.json).
- **For a buyer:** yes. `GET /affiliate/products` with `search`, `price`, `organizationIds` and `isAvailable`. Each option has `ean`, price, list price and stock. No MPN and no Pix price.
- **New in [December 2026](https://docs.lomadee.com.br/api-reference/changelog.md):** a cursor reads the whole catalogue, at 10 requests a minute with 100 products each. It "reads the full catalog in a few hours; sync once a day". Search does not work together with the cursor. Without it, results stop at 10,000.
- **Account:** free, without a CNPJ, [according to Lomadee](https://www.lomadee.com/llms.txt), which speaks of more than 300 brands. Authentication with `x-api-key` and scopes. In general 60 requests a minute.
- **Storing and comparing:** storing is implied by "sync once a day". No rule on comparing or showing prices was found in the API's pages. The terms of use were not read.
- **Sandbox:** none found. There is also [an MCP](https://www.lomadee.com/llms.txt) that lists brands and questions, without products.
- **Evidence:** confirmed, and tried with a key [before](PROVIDER-AUDIT.md#lomadee-live).
- **Verdict: now.** A daily copy with an index on `ean` and words. It finds stores and addresses. Its prices were weeks old, so they stay stale until the page is read.

### Awin Brasil

- **Kind:** feeds. [Format of Google in JSONL](https://help.awin.com/apidocs/retail-publisher-productapidocumentation-1), and an older one with a [list of feeds](https://help.awin.com/developers/docs/downloading-a-list-of-your-product-feeds).
- **For a buyer:** no search. A file for each store, for a local index, with price, availability, GTIN, MPN and sometimes delivery cost.
- **Brazil:** the stores below have a programme there. **Whether any of them publishes a feed was not found.** The profiles do not mention feeds, and the examples of the format do not include `pt_BR`. The list of feeds has a column with the region, and only a member can download it.
- **Account:** confirmed in the [terms for Brazil](https://www.awin.com/docs.awin.com/Legal/Publisher+Terms/2025/BR_PT-Awin-Brazil-Publisher-terms-August-2025.pdf) (August 2025): individuals or companies (clause 1.5), adults (1.7), a possible deposit that is returned (1.2, 7.2), and acceptance at Awin's discretion (1.3). The amount is not in the terms.
- **Authentication and limits:** a bearer token, and another key for the older feeds. 5 requests a minute, and one at a time for each store.
- **Storing and comparing:** data may be used only for the purposes of the contract (10.7), which is to promote the stores. Their material has to be shown without changes (10.1) and removed on request (4.6). Dafiti has a commission for comparison sites, so comparing is not foreign to the network. KaBuM forbids browser extensions and ads on search engines.
- **Sandbox:** none found.
- **Evidence:** the terms, the format and the profiles are confirmed. Feeds of Brazilian stores are not verified.
- **Verdict: third, after the sign-up,** for KaBuM first.

| Store                                                    | Takes individuals                                    |
| -------------------------------------------------------- | ---------------------------------------------------- |
| [KaBuM](https://ui.awin.com/merchant-profile/17729)      | Yes, adults, except staff of KaBuM and Magalu        |
| [Dafiti](https://ui.awin.com/merchant-profile/17697)     | Yes                                                  |
| [Fast Shop](https://ui.awin.com/merchant-profile/17590)  | No                                                   |
| [Carrefour](https://ui.awin.com/merchant-profile/17665)  | No                                                   |
| [Mobly](https://ui.awin.com/merchant-profile/17777)      | No                                                   |
| [AliExpress](https://ui.awin.com/merchant-profile/18879) | Not stated                                           |
| Acer, Webcontinental                                     | No (excerpt)                                         |
| eFácil, Gigantec, iPlace, taQi                           | Have a programme (excerpt). The rest was not checked |

### Rakuten Advertising

- **Kind:** official API. [Portal](https://developers.rakutenadvertising.com/documentation/en-US/affiliate_apis), [product search](https://pubhelp.rakutenadvertising.com/hc/en-us/articles/5949953174029-Product-Search-API).
- **For a buyer:** yes, in the feeds of the stores that one has joined. `GET /productsearch/1.0`, by words, in XML, up to 5,000 results and 100 calls a minute.
- **Brazil:** it has a team and awards here, and [the press](https://grandesnomesdapropaganda.com.br/mercado/rakuten-advertising-anuncia-vencedores-do-golden-link-awards/) names Netshoes and Asus among the winners of 2026 (excerpt). Which stores publish products was not found.
- **Account:** a publisher account, and access tokens. CPF or CNPJ, cost, storing, comparing and sandbox: not found.
- **Evidence:** partly confirmed. The help site answered 403 to us, so this is from excerpts.
- **Verdict: not viable now.** Only worth a sign-up if Netshoes matters and Awin worked.

### Admitad

- **Kind:** feeds in CSV and XML for each store, [exported by the publisher](https://support.mitgo.com/hc/en-us/articles/360019922878), also by its API (excerpt; the site answered 403).
- **For a buyer:** no search. A local index.
- **Brazil:** an office since 2019 and "more than 300 programmes in the region", in a [press release of 2023](https://www.businesswire.com/news/home/20230130005798/pt). No current list of Brazilian stores was found.
- **Account, limits, cost, storing, comparing and sandbox:** not verified.
- **Evidence:** partly confirmed.
- **Verdict: not viable now.** Nothing that Lomadee or Awin does not offer.

### Impact

- **Kind:** official API. [Catalogue search](https://integrations.impact.com/impact-publisher/reference/search-catalog-items).
- **For a buyer:** yes, in the catalogues open to the account. `GET /Mediapartners/{AccountSID}/Catalogs/ItemSearch` with words and filters. It has GTIN, MPN, current and original price, availability and `ShippingRate`: the best documented fields of all networks here.
- **Brazil:** no Brazilian store with a catalogue was found. That is the problem.
- **Account:** an account identifier and a token. 100 results a page. Rate, cost, CPF or CNPJ, storing, comparing and sandbox: not found.
- **Evidence:** the API is confirmed. Brazil is not verified.
- **Verdict: not viable now.** Look again if a store that we want says that it uses Impact.

### CJ

- **Kind:** official GraphQL API at `https://ads.api.cj.com/query`. [Guide](https://docs.cj.com/docs/product-feed-api).
- **For a buyer:** yes. Publishers can search products and download whole feeds, one at a time.
- **Account:** a CJ account and a personal access token. Rate, cost, CPF or CNPJ, storing, comparing and sandbox: not found.
- **Brazil:** no Brazilian store was found.
- **Evidence:** partly confirmed. The [reference](https://developers.cj.com/graphql/reference/Product%20Search) needs JavaScript. Its summary names GTIN, MPN, availability and shipping, and we could not read how they work.
- **Verdict: not viable now,** for the same reason as Impact.

## Comparison and deal sites

### Buscapé and Zoom

- **For a buyer:** two comparison sites of the same group. No current public API was found. An [old PHP library](https://packagist.org/packages/olavocn/buscape-php) used one that was tied to Lomadee. What exists now is for stores that want to be listed.
- **Access:** both robots.txt ([Buscapé](https://www.buscape.com.br/robots.txt), [Zoom](https://www.zoom.com.br/robots.txt)) close the whole site to the agents of OpenAI, Anthropic and others. Zoom's says that it is to protect its catalogue and prices.
- **Evidence:** robots.txt confirmed. We read nothing else there, for that reason. No API: not found.
- **Verdict: not viable.** Only an agreement would change it.

### Pelando

- **For a buyer:** deals posted by people. No API and no feed found.
- **Access:** its [robots.txt](https://www.pelando.com.br/robots.txt) allows most pages. Its [terms](https://www.pelando.com.br/sobre/termos-de-uso) strictly forbid using any content without authorization, and do not mention automated access.
- **Evidence:** confirmed.
- **Verdict: not viable** without written permission. A deal is also not proof of a price: the store's page is.

### Promobit

- **For a buyer:** the same kind of site. No API and no feed found.
- **Access:** its [terms](https://www.promobit.com.br/index/termos/) forbid robots and software that extract information without consent (excerpt), and its [robots.txt](https://www.promobit.com.br/robots.txt) closes `/api/`.
- **Evidence:** robots.txt confirmed, terms partly.
- **Verdict: not viable** without written permission.

## Discovery

### Google Shopping

- **For a buyer:** the site, yes. No official API to search it was found. Google's [robots.txt](https://www.google.com/robots.txt) closes `/search`. Services that sell its results take them from there.
- **Evidence:** robots.txt confirmed. No API: not found.
- **Verdict: not viable,** as in [ADR 0009](../adr/0009-federated-discovery.md).

### Google Merchant API

- **Kind:** official API. [Overview](https://developers.google.com/merchant/api/overview).
- **For a buyer:** no. A store manages its own products in Merchant Center. A [report](https://developers.google.com/merchant/api/guides/reports/understand-the-market) compares the prices of **one's own** products with a reference made from other stores, without naming them (excerpt).
- **Account, limits and sandbox:** a Merchant Center account of a store. Quotas by method. The rest was not checked, because it is not for us.
- **Evidence:** confirmed.
- **Verdict: not viable.**

### Google Custom Search

- **What we read:** [closed to new customers, and it ends on 2027-01-01](https://developers.google.com/custom-search/v1/overview) for the others. Google points to Vertex AI Search, for up to 50 domains of one's choice. That one is paid and was not evaluated.
- **Evidence:** confirmed.
- **Verdict: not viable.**

### Brave Search API

- **Kind:** official API for web pages. [Prices](https://api-dashboard.search.brave.com/documentation/pricing): US$ 5 for 1,000 searches, with US$ 5 of free credit a month, a credit card, and up to 50 requests a second.
- **For a buyer:** addresses of pages, not offers. No stock, freight or codes.
- **Storing and comparing:** its [terms](https://api-dashboard.search.brave.com/terms-of-service) (2026-09-01) forbid storing, caching or making a database of results, except for what is needed for a moment to work. They forbid redistribution, and use to train, evaluate, benchmark or improve AI models or services.
- **Brazil:** not checked. **Sandbox:** none found.
- **Evidence:** confirmed.
- **Verdict: not viable.** A list of stores that were found is a database made from results. Ask Brave in writing, or do without.

### SearXNG

- **Kind:** metasearch that runs on one's own server, without a key. [API](https://docs.searxng.org/dev/search_api.html). JSON has to be turned on in its settings.
- **For a buyer:** addresses of pages, from the engines that it asks. No offers.
- **Limits and terms:** its own are ours to set. Those of the engines behind it still hold, and Google closes its search to robots.
- **Cost:** the server. AGPL-3.0, as a separate program.
- **Evidence:** the API is confirmed. The terms of each engine were not read.
- **Verdict: not now.** It moves the question of permission to other engines and does not answer it.

### Common Crawl

- **Kind:** free dataset of web pages, with an [index](https://index.commoncrawl.org/) by address. The newest one is of December 2026 (`CC-MAIN-2026-51`).
- **For a buyer:** no offers, and its copies of pages are too old for prices. It can list hosts that end in `.com.br` and have product pages.
- **Brazil:** yes, as a sample: [it does not keep whole sites](https://commoncrawl.org/faq).
- **Limits and terms:** no account. It asks people not to overload the index, and points to downloads for large questions. Its [terms](https://commoncrawl.org/terms-of-use) (2024-03-07) say that the owners of pages may have terms of their own.
- **Evidence:** confirmed.
- **Verdict: now, for hosts only.** A new use for it: take hosts, and ask each for `/.well-known/ucp` where robots.txt allows. A person still adds the store.

## Not verified

- Every endpoint here, with a real account. None was called.
- **Mercado Livre:** if an app of somebody who does not sell may use `/products/search` and `/products/{id}`; the full terms; the limits. Its developer site refuses our tool, and a person has to read it.
- **Magalu:** the response fields, the limit of calls, if fewer permissions may be granted, if a watch is accepted, and if KaBuM and Netshoes are in the results.
- **Shopee and AliExpress:** everything about the affiliate APIs that is not in a help page for members.
- **Awin:** which Brazilian stores publish a feed, the amount of the deposit, and if a tool without a public site is accepted.
- **Shopify:** how many Brazilian stores are in the Global Catalog.
- **Nuvemshop:** the terms, the limits and the authentication of its UCP endpoint.
- **Rakuten, Admitad, Impact and CJ:** the Brazilian stores that publish products.
- Sites that refused us: the developer site of Mercado Livre, the help sites of Rakuten and Admitad (403), the terms of Influenciador Magalu (CAPTCHA). `open.shopee.com` could not be read by our tool.
- Other Brazilian stores with an official MCP for buyers: we searched, and found only Magalu and [iFood](IFOOD.md). That is not proof that there are no others.
