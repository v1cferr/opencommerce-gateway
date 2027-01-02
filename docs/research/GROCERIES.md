# A supermarket for a whole basket

Looked at on 2027-01-01, for issues #46 and #51. The question: can this gateway price a complete grocery list at one supermarket in Brazil, within that shop's rules?

**Yes for the items, and not yet for what is paid.** Comper and Fort Atacadista gave all of a list of ten common things, with price, stock and pack size. Their delivery and service fees are not on the pages that were read, so the gateway gives no total, and says why. Neither sells in the interior of São Paulo.

## The best candidate

**Comper**, with Fort Atacadista, of the same group, next to it:

- Their robots.txt allows product pages, and closes search, which the gateway does not use.
- Their [terms](https://www.comper.com.br/termos-de-uso) ([Fort](https://www.fortatacadista.com.br/termos-de-uso)) say nothing of robots or of the use of content. That is not permission, and the maintainer decides whether to turn them on.
- They needed no adapter: the reader of sitemaps and JSON-LD was enough.

Both show the price of a shop that the site picks for a visitor who chose none, in Mato Grosso do Sul and in Santa Catarina. Somebody elsewhere pays another price, or cannot buy.

## The cheapest way to the interior of São Paulo

**A written permission of Super Pague Menos.** Its [terms](https://www.superpaguemenos.com.br/termos-e-condicoes-de-uso) allow no other use of its content. It is the only shop whose flat delivery fee was found: R$ 17.90, within 7.5 km ([policy](https://www.superpaguemenos.com.br/politica-de-entrega-e-retirada)), so its list could have a real total. Whether its product pages can be read was not tried.

After it: São Vicente, whose terms are silent and whose sitemap answers with an error, and Coop, whose page of terms is empty. Savegnago and Covabra are in another piece of work.

## The lists

Ten things: condensed milk 395 g, cream 200 g, whole milk 1 l, rice 5 kg, carioca beans 1 kg, soy oil 900 ml, sugar 1 kg, coffee 500 g, pasta 500 g and 12 eggs. Asked through `plan_basket`, as an agent asks. "Before" is the gateway before the changes below, with at most 4 calls a store, and "after" with at most 5.

| Store           | Found before         | Found after                        | Calls after | Items, before | Items, after | Delivery and service fee |
| --------------- | -------------------- | ---------------------------------- | ----------- | ------------- | ------------ | ------------------------ |
| Comper          | 10 of 10             | 10 of 10                           | 3           | R$ 166.14     | R$ 107.94    | unknown                  |
| Fort Atacadista | 10 of 10, one wrong  | 10 of 10                           | 4           | R$ 144.25     | R$ 99.24     | unknown                  |
| Condor          | 7 of 10              | 9 of 10, one doubtful              | 4           | R$ 80.04      | R$ 95.05     | unknown                  |
| Mambo           | 7 of 10, time was up | 9 of 10, one doubtful, time was up | 5           | R$ 59.79      | R$ 98.30     | unknown                  |
| Coop            | 4 of 10, time was up | 9 of 10, time was up               | 5           | R$ 36.26      | R$ 80.41     | unknown                  |

Packs are whole, so a store may have to sell more than the list asks: 20 eggs for 12. The sums are of different packs and brands, in different states, on one evening. They do not say which store is cheaper.

The picks were read by one person's agent, not by a blind reviewer. What it found:

- At Condor the only pasta that could be picked was a ready meal called "macarrão", and the page of 12 eggs was out of stock.
- At Mambo the pasta was udon.
- "Time was up" is the gateway's own limit of 25 seconds a call, and not a refusal. No product page answered 429.

**A frozen dessert** (condensed milk, cream 400 g, whole milk, eggs, chocolate powder and biscuits): 6 of 6 at Comper for R$ 61.23, and 6 of 6 at Fort for R$ 52.68, in one call after the first list.

**A ceiling of R$ 150**: the ten items leave R$ 42.06 at Comper and R$ 50.76 at Fort for fees that are not known. So nobody can say that the list fits. `plan_basket` has no field for a ceiling.

**Substitutes**: a list that wanted cream in a tin, and allowed a carton, got the tin at Mambo, so none was proposed. No pick of any list was a substitute. That a substitute waits for a person is tested with fixtures, and was not seen live.

## What real pages changed in the gateway

Each has a test that failed first, and none names a store:

- A price that a page hides until it has a CEP or a login is unknown, though the page states one for programs. Tenda does this. Without this change its list looked complete, at the price of some region.
- "Tetra Pack" is a carton, and not a pack of several. "Tipo 2" and "nº 8" are not counts.
- "Aprox. 180g" is no exact size: the price may be that of a kilo.
- "Feijão Preto Caldo Carioca" is not taken for carioca beans, and waits for the person.
- A title may start with the brand that the page states.
- A store reads four pages for each thing, out of hundreds that fit. It now reads first those whose address has the size of the list. This is most of the difference in the table, and costs no more requests.

## What is missing for a complete basket

| What                          | Who can unlock it                                                                                    |
| ----------------------------- | ---------------------------------------------------------------------------------------------------- |
| Delivery and service fee      | The shop, by stating it. A fee that an operator types in, with its source and day, would need an ADR |
| The price of the right region | The shop, with an address for each region that programs may read                                     |
| The interior of São Paulo     | Super Pague Menos, with a permission                                                                 |
| Speed on VTEX                 | The work on VTEX: a search that gives price, stock and size, where robots.txt allows it              |
| Goods sold by weight          | This project: a price for each kilo is not read yet                                                  |

## Platforms

What one adapter could reach. The counts come from news found by a search, the articles were not opened, and some are years old.

| Platform           | Shops here                                                                   | What it gives a program                                                       | Shops that it has, by others                                                           | Adapter                                   |
| ------------------ | ---------------------------------------------------------------------------- | ----------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ----------------------------------------- |
| Osuper             | Comper, Fort Atacadista, Condor, Super Koch                                  | A list of products and JSON-LD with price and stock. robots.txt closes search | 37 supermarkets in Santa Catarina in 2024, and a goal of 100 [1]. The total is unknown | None needed: the sitemap reader works     |
| VTEX               | Mambo, Coop, Super Pague Menos, Bistek, Zona Sul, Atacadão and about 20 more | Most have a list of products. Pages are slow                                  | Unknown for groceries. About 25 of the addresses that were asked                       | Its search, looked at in the work on VTEX |
| VipCommerce        | SuperPrix, D'avó, Rossi, Verdemar                                            | robots.txt closes product pages, and the home page answers 403                | Over 100 chains in 2021 [2], over 120 in 2022 [3]                                      | Only with permission of the platform      |
| Instabuy           | Redemix                                                                      | robots.txt closes to robots of AI, and the platform's terms forbid robots     | Unknown                                                                                | No                                        |
| Mercadapp          | Mercadinhos São Luiz                                                         | robots.txt closes everything                                                  | About 170 supermarkets in 2020 [4]                                                     | Only with permission                      |
| SiteMercado, iFood | None                                                                         | No shop of its own on the web. See [iFood](IFOOD.md)                          | 2,100 places in 2020, and over 30,000 in 2024 [5]                                      | Only with a contract                      |
| Salesforce         | São Vicente, Jaú Serve, Nagumo                                               | No list of products that answers                                              | Unknown                                                                                | No                                        |

1. [Startupi, September 2024](https://startupi.com.br/delivery-much-osuper-digitalizar-supermercados/)
2. [Mercado&Consumo, March 2021](https://mercadoeconsumo.com.br/2021/03/03/magazine-luiza-compra-vipcommerce-plataforma-de-e-commerce-de-supermercados/)
3. [Mercado&Consumo, June 2022](https://mercadoeconsumo.com.br/28/06/2022/inovacao/vipcommerce-lanca-aplicativo-omnichannel-para-supermercados/)
4. [Mercado&Consumo, November 2020](https://mercadoeconsumo.com.br/13/11/2020/supermercados/linx-anuncia-aquisicao-da-mercadapp-especializada-no-setor-de-supermercados/)
5. [E-Commerce Brasil, on 2024](https://ecommercebrasil.com.br/noticias/ifood-mercado-escalada-de-pedidos-e-expressiva-em-2024)

No supermarket platform was found with a public API or MCP for buyers' agents.

## The shops

95 addresses were asked for their robots.txt, and 67 of them gave a home page. Not all are supermarkets, and some do not exist any more. These are the ones that say something. The platform is a guess from marks in the page. "Open in part" means that robots.txt has rules, and nobody checked what they say of product pages. Tauste and Mercadinhos São Luiz are two of the 67, though their robots.txt closes everything: their home pages should not have been read, and [the order changed](POLICY-FIRST.md). "Silent" means that the terms were read, and say nothing of robots or of the use of content.

| Shop                                                                                                                    | Where                  | Platform    | robots.txt      | Terms                      | Price without a CEP or login | Result                |
| ----------------------------------------------------------------------------------------------------------------------- | ---------------------- | ----------- | --------------- | -------------------------- | ---------------------------- | --------------------- |
| Comper                                                                                                                  | MS, MT, DF             | Osuper      | allows products | silent                     | yes, of one shop             | **works**             |
| Fort Atacadista                                                                                                         | SC and others          | Osuper      | allows products | silent                     | yes, of one shop             | **works**             |
| Condor                                                                                                                  | PR                     | Osuper      | allows products | silent                     | yes, of one shop             | works, 9 of 10        |
| Mambo                                                                                                                   | São Paulo city         | VTEX        | allows          | silent                     | yes                          | works, 9 of 10, slow  |
| Coop                                                                                                                    | ABC and interior of SP | VTEX        | allows products | page is empty              | yes, of one region           | works, terms to ask   |
| Super Pague Menos                                                                                                       | interior of SP         | VTEX        | open in part    | no other use of content    | not looked at                | needs permission      |
| São Vicente                                                                                                             | interior of SP         | Salesforce  | none            | silent                     | yes, on the home page        | its list answers 500  |
| Tenda                                                                                                                   | SP                     | own         | allows products | none found                 | no: asks for a CEP           | no price to take      |
| Confiança                                                                                                               | interior of SP         | Oracle      | open in part    | could not be read          | not looked at                | terms to read         |
| Tauste                                                                                                                  | interior of SP         | Magento     | closes all      | not read                   | not looked at                | out                   |
| Jaú Serve                                                                                                               | interior of SP         | Salesforce  | none            | no reproduction of texts   | not looked at                | needs permission      |
| Tonin                                                                                                                   | interior of SP and MG  | unknown     | allows          | no reproduction            | not looked at                | needs permission      |
| Good Bom                                                                                                                | interior of SP         | own         | allows          | says it blocks robots      | yes                          | out                   |
| Nagumo                                                                                                                  | SP                     | Salesforce  | none            | no use of content          | not looked at                | out                   |
| Oba                                                                                                                     | SP, DF, GO             | VTEX        | none            | limits the purpose         | not looked at                | terms to ask          |
| Super Koch                                                                                                              | SC                     | Osuper      | allows products | no commercial use          | not looked at                | needs permission      |
| Bistek                                                                                                                  | SC                     | VTEX        | allows products | silent                     | yes                          | 8 pages, no offer     |
| Giassi                                                                                                                  | SC                     | VTEX        | allows          | only filler text           | no: asks for a login         | out                   |
| Super Muffato                                                                                                           | PR, SP                 | VTEX        | open in part    | personal use               | not looked at                | needs permission      |
| Supermercados BH                                                                                                        | MG                     | own         | allows          | forbids robots             | not looked at                | out                   |
| Redemix                                                                                                                 | MG                     | Instabuy    | closes to AI    | forbids robots             | not looked at                | out                   |
| Mercadinhos São Luiz                                                                                                    | CE                     | Mercadapp   | closes all      | not read                   | not looked at                | out                   |
| SuperPrix, D'avó, Rossi, Verdemar                                                                                       | RJ, SP, MG             | VipCommerce | closes products | not read                   | not looked at                | answers 403           |
| Hortifruti, Natural da Terra                                                                                            | RJ, SP and others      | VTEX        | closes to AI    | not read                   | not looked at                | out                   |
| Assaí, Trimais, Casa Santa Luzia                                                                                        | SP and others          | unknown     | varies          | not read                   | not looked at                | answers 403           |
| Amigão                                                                                                                  | SP                     | unknown     | answers 429     | not read                   | not looked at                | stopped               |
| Zaffari                                                                                                                 | RS, SP                 | VTEX        | open in part    | not read                   | not looked at                | answered 429, stopped |
| Atacadão, Pão de Açúcar, Zona Sul, Super Nosso, Prezunic, GBarbosa, Bretas, Hiperideal, Festval, Mundial, Apoio Entrega | several                | VTEX, own   | allows          | none in the links followed | not looked at                | next to look at       |

## What this does not say

- Prices were not compared with a cart, because the gateway never opens one.
- One evening and ten things are a small sample. Stock and prices change by the day.
- Terms were read by an agent, and this is not legal advice.
