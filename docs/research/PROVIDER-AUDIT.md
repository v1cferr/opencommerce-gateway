# Provider audit (Brazil)

Date: 2026-12-17. Jira: V1C-139. Re-check every row before building on it:
terms, endpoints and eligibility change often.

Evidence levels: **official** (read on the provider's own docs or site),
**third-party** (blogs, SDKs, complaints), **unverified** (no source
found). Rule applied throughout: a source is used only through access its
owner offers. Blocked fetches, login walls, CAPTCHAs and robots.txt are
never worked around.

## Matrix

| Provider                                   | Kind         | Capability           | Access and auth                                                         | Limits                                                                                     | Terms and risk                                                                                                                                                      | Evidence                                           | Verdict                                |
| ------------------------------------------ | ------------ | -------------------- | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------- | -------------------------------------- |
| Lomadee Affiliate API                      | official_api | search               | Free affiliate account; `x-api-key` with scopes                         | 60 req/min per key and IP; `/affiliate/products` 10 req/min, 1-100 per page                | Display rules for offers not stated; keyword parameter not documented on the intro page                                                                             | official (docs.lomadee.com.br)                     | Recommended                            |
| Melhor Envio API                           | official_api | shipping_quote       | Account + OAuth 2.0 app; access token 30 days, refresh 45 days; sandbox | 250 req/min per user ([FAQ](https://docs.melhorenvio.com.br/reference/faq.md), 2027-01-01) | Quotes what a shipper would pay, not the merchant's freight: results are `inferred`, never `verified`                                                               | official (docs.melhorenvio.com.br)                 | Recommended (estimate)                 |
| Awin Brasil Publisher Product API          | feed         | search (local index) | Publisher account; per-advertiser approval; token; JSONL feeds          | Not checked                                                                                | Brazil publisher terms (Aug 2025); which big BR retailers publish feeds is unverified                                                                               | official (developer.awin.com), coverage unverified | Candidate                              |
| Mercado Livre API                          | official_api | search               | OAuth app                                                               | Not checked                                                                                | `/sites/MLB/search` widely reported as HTTP 403 in 2026 even with valid tokens; a migration deadline (25/10/2026) is reported; the developer site refused our fetch | third-party                                        | Blocked until tested with an app token |
| Mercado Livre MCP (`mcp.mercadolibre.com`) | mcp          | unknown              | Unknown                                                                 | Unknown                                                                                    | Endpoint only cited by a third-party wrapper; may be seller-oriented                                                                                                | unverified                                         | Investigate                            |
| Amazon Creators API (replaced PA-API 5)    | official_api | search               | Amazon Associates Brasil + OAuth client credentials                     | Not checked                                                                                | Access reportedly requires qualifying affiliate sales (e.g. 3 in 180 days); PA-API 5 returns 403                                                                    | official (deprecation notice) + third-party        | Blocked until eligible                 |
| VTEX Intelligent Search on store domains   | official_api | search               | Public, no auth (per third-party guide)                                 | Per store                                                                                  | API is VTEX's, data is each store's: needs each store's permission and terms                                                                                        | official (API docs), permission unverified         | Not now                                |
| Merchant pages, schema.org JSON-LD         | extraction   | offer_lookup         | HTTP GET of public product pages, honoring robots.txt                   | Polite per-domain rate                                                                     | Only for domains that allow crawling. Mercado Livre and Magazine Luiza returned HTTP 403 even for robots.txt, so they are out                                       | official (robots.txt responses)                    | Candidate (verification)               |
| SearXNG                                    | metasearch   | discovery (URLs)     | Self-hosted container; JSON output must be enabled                      | Instance-defined                                                                           | AGPL-3.0 (fine as a separate service); upstream engines such as Google forbid automated queries; no prices                                                          | official (docs.searxng.org)                        | Deferred                               |
| Google Shopping                            | -            | -                    | No public product-search API; Merchant API is for sellers               | -                                                                                          | SERP-scraping vendors (SerpApi and similar) break Google's terms                                                                                                    | third-party                                        | Rejected                               |
| ViaCEP                                     | official_api | CEP to address       | Free, no key                                                            | No published limit found                                                                   | No published terms found: cache and rate-limit                                                                                                                      | third-party                                        | Auxiliary only                         |
| Correios APIs                              | official_api | CEP, shipping        | Business contract and CWS token                                         | Contract-defined                                                                           | Needs a Correios contract                                                                                                                                           | official (manual)                                  | Later                                  |

## Recommendation

The task asks for three viable, distinct providers. Only two official
search sources are viable today without affiliate sales or unverified
access. The recommended set is three distinct kinds:

1. **Lomadee** (`search`): an official API covering many Brazilian
   retailers through one affiliate account.
2. **Merchant-page JSON-LD verifier** (`offer_lookup`): re-reads the
   product page an affiliate API pointed to, on domains whose robots.txt
   allows it, and upgrades fields to `verified` with fresh evidence.
3. **Melhor Envio** (`shipping_quote`): a delivery estimate to the user's
   CEP, explicitly marked `inferred`.

Alternatives: Awin instead of, or in addition to, Lomadee once retailer
coverage is confirmed; Mercado Livre as soon as an app token proves the
search endpoint works.

## Accounts the maintainer must create

None of these can be created by an agent, and credentials stay out of the
repository (`secrets/`, see docs/DEVELOPMENT.md):

- a Lomadee affiliate account and an API key with product-read scope;
- a Melhor Envio sandbox account and OAuth app (production later);
- optionally, an Awin publisher account and a Mercado Livre developer app.

## Sources

- Lomadee API introduction: <https://docs.lomadee.com.br/api-reference/introduction>
- Melhor Envio docs: <https://docs.melhorenvio.com.br/>
- Mercado Livre item search docs: <https://developers.mercadolivre.com.br/pt_br/itens-e-buscas>
- Reports of 403 on `/sites/MLB/search`: <https://www.reclameaqui.com.br/mercado-livre/erro-403-forbidden-ao-acessar-endpoint-sitesmlbsearch-da-api-do-mercado-livre_4HqcUyVoCdJmt4Lv/>
- Amazon PA-API 5 deprecation: <https://affiliate-program.amazon.com/creatorsapi/docs/en-us/paapiv5-deprecation>
- Awin Publisher Product API: <https://developer.awin.com/apidocs/retail-publisher-productapidocumentation-1>
- VTEX Intelligent Search API: <https://developers.vtex.com/docs/api-reference/intelligent-search-api>
- SearXNG search API: <https://docs.searxng.org/dev/search_api.html>
- Correios CEP API manual: <https://www.correios.com.br/atendimento/developers/manuais/manual-api-busca-cep>

## Implementation status

| Provider         | Package                         | Capability     | Wired                                                                               | Tested against                             |
| ---------------- | ------------------------------- | -------------- | ----------------------------------------------------------------------------------- | ------------------------------------------ |
| Lomadee          | `internal/provider/lomadee`     | search         | `GET /v1/search` when `OCG_LOMADEE_API_KEY_FILE` is set                             | Invented answer; the live API, see below   |
| JSON-LD verifier | `internal/provider/jsonld`      | offer_lookup   | `verify_offer` and watches, when `OCG_EGRESS_ALLOWED_DOMAINS` is set                | Synthetic page; robots.txt cases; 20s fuzz |
| Store sitemaps   | `internal/provider/sitemap`     | search         | `OCG_DISCOVERY_STORES`                                                              | Invented stores; live in the ones below    |
| Melhor Envio     | `internal/provider/melhorenvio` | shipping_quote | `quote_shipping` when `OCG_MELHORENVIO_TOKEN_FILE` is set; needs an explicit parcel | Synthetic fixture in the documented format |

Not yet checked against the live API: whether Melhor Envio returns an
`error` field for unavailable services (handled defensively; not in its
schema). It needs the maintainer's account.

### Lomadee, live

Four searches on 2027-01-01 with an affiliate key, 60 products in all. Too few
for rates, and enough to show that the service is not as documented:

- **Prices are in reais with decimals** (`1499.9`), and the documentation says
  integers in cents. Read as documented, a price would be wrong by 100 times.
  A price counts only when it has a fraction, or a list price that is not below
  it does, which shows the unit. Of 72, six had none: five were not real prices
  (0 and 1), and one was a book for 27.
- **An `id` is a string for some stores and a number for others**, and is not
  unique: two stores had the same ones for different products. Ours has the
  store in it.
- **Everything was old:** the newest product was updated 23 days before, and
  the oldest eleven months. All of it is reported as stale, so none of it is a price
  to trust before the page of the store was read.
- **The search is loose.** A mouse brought shoes, and milk brought books with
  "integral" in the title. The exact code of the mouse brought nothing.
- **A test store is in the results**, with products that do not exist.

So it finds stores, and does not replace reading their pages.

## Stores that the gateway may read by itself

Checked in December 2026 with the gateway's own User-Agent and rules (ADR
0009). robots.txt is not permission to do anything: read the store's terms
before adding it to `OCG_DISCOVERY_STORES`.

| Answer                                                   | Stores                                                                                                                                                                                                                                                            |
| -------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| robots.txt allows product pages                          | KaBuM, Patoloco, Havan, Colombo, Gazin, eFácil, Nagem, Oficina dos Bits, Guerra Digital, Chipart, Rocketz, Gigantec, ITX Gamer, StudioPC, Shopinfo, Ibyte, Brasiltronic, Bringit, Americanas, Fast Shop, Mobly, MadeiraMadeira, Bemol, Novo Mundo, Webcontinental |
| robots.txt refused (401 or 403) or everything disallowed | Magazine Luiza, Terabyte, Casas Bahia, Ponto, Extra, Kalunga, Inpower, Eletrosom, Bondfaro                                                                                                                                                                        |
| Agents that act for a person are opted out               | Mercado Livre, Amazon Brasil, Buscapé, Zoom                                                                                                                                                                                                                       |
| robots.txt allows, pages answer 403                      | Pichau, Carrefour                                                                                                                                                                                                                                                 |

None of the stores read so far states the delivery cost in its page's data.
KaBuM shows it only after the CEP is typed in a form.
