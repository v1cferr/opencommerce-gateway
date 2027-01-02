# May the gateway read these stores?

Read on 2027-01-01, for issue #47: the legal pages and robots.txt of nineteen stores, and the terms of the platforms some of them run on. An agent read them and recommends. **The maintainer decides.** This is not legal advice.

## In short

| Merchant         | Terms found                         | On robots, copies or price comparison | robots.txt for us         | Recommendation         | How sure |
| ---------------- | ----------------------------------- | ------------------------------------- | ------------------------- | ---------------------- | -------- |
| KaBuM            | Site policy, 2026-12-21             | Nothing                               | Open, and invites search  | `activate`             | High     |
| Patoloco         | Terms of use, no date               | Nothing                               | Open                      | `activate with limits` | Medium   |
| Bringit          | General conditions, no date         | Nothing                               | Open, not `/api`          | `activate with limits` | Medium   |
| Colombo          | Sales policy, no date               | Nothing                               | Open, not its search      | `activate with limits` | Medium   |
| Havan            | Site policy, no date                | Nothing                               | Open, not its search      | `activate with limits` | Medium   |
| Guerra Digital   | Privacy policy with rules of use    | Nothing. Asks for "proper use"        | Open, not its search page | `activate with limits` | Medium   |
| iByte            | None. Other policies were read      | Nothing                               | Open, `/api` is unclear   | `activate with limits` | Low      |
| Oficina dos Bits | None. Other policies were read      | Nothing                               | Open, but see below       | `ask first`            | Medium   |
| Savegnago        | Yes, and a program may not read     | **Not known**                         | Open, not its search      | `do not activate` yet  | High     |
| Covabra          | One file was not read               | Nothing in the others                 | Open, not its search      | `do not activate` yet  | High     |
| Andaraki         | None. Other policies were read      | Nothing                               | Open                      | `activate with limits` | Low      |
| CIAPC            | None. Other policies were read      | Nothing                               | Open                      | `activate with limits` | Low      |
| Comclick         | None. Other policies were read      | Nothing                               | Open                      | `activate with limits` | Low      |
| Concórdia        | Policies of sale, no date           | Nothing                               | Open                      | `activate with limits` | Medium   |
| Mastercell       | Named in a policy, and not shown    | **Not known**                         | Open                      | `ask first`            | Medium   |
| Mundoware        | None. Other policies were read      | Nothing                               | Open                      | `activate with limits` | Low      |
| My PC Store      | Terms of use, no date               | Nothing                               | Open                      | `activate with limits` | Medium   |
| OTH              | None. Other policies were read      | Nothing                               | Open                      | `activate with limits` | Low      |
| Papelaria Judá   | Terms and conditions, no date       | Nothing                               | Open                      | `activate with limits` | Medium   |
| Nuvemshop        | Terms of use, 2026-12-14            | Copies need consent. See below        | Depends on the store      | `activate with limits` | Medium   |
| Tray             | Contract with merchants, 2026-09-30 | Nothing. See below                    | Depends on the store      | `activate with limits` | Medium   |

"How sure" is about the recommendation, and not about what a court would say.

### What silence means

In what was read, none of the seventeen live stores forbids this, and none allows it in words. Their pages are public, and no rule against reading them was found. That is less than consent. So:

- a store that asks us to stop is turned off, whatever this table says;
- terms change: they are read again when `checked` in the catalog is three months old (our proposal);
- keeping a **history** of prices is not mentioned by any of them. It goes further than showing a price once, and is the first thing to ask.

### The limits

`activate with limits` means all of these. The first three are what the gateway does today.

1. robots.txt is obeyed on each page, with the gateway's own name, and a refusal ends the reading.
2. At most one page a second, or the limit of the platform's endpoint, and only pages that a question or a watched price leads to. Never a copy of the whole catalogue.
3. No account, cart or checkout.
4. Facts only: name, price, stock, identifiers, link and time. No descriptions, photos or reviews shown as ours.
5. Each price is shown with its time and a link to the store. KaBuM, Havan, Colombo and iByte all say that the price that counts is the one on their site.
6. One person's own use. A public service, or selling the data, needs a new review.

## Stores

### KaBuM

- [Site and marketplace policy](https://www.kabum.com.br/politicas), updated 2026-12-21: orders, offers, payment, delivery, returns, marketplace. Nothing on robots, copying, databases, comparison or links to it. Current prices are on the product's page, it says.
- [robots.txt](https://www.kabum.com.br/robots.txt): `Content-Signal: search=yes, ai-input=yes` for everybody. It closes the cart, the account and searches with parameters.
- It has an [affiliate programme through Awin](https://www.kabum.com.br/hotsite/afiliados/), which invites people to share its offers. That is the formal way, and needs an account.
- Not clear: whether the signal covers keeping prices. Its privacy portal is a form, with no terms.
- Contact: <faleconosco@kabum.com.br>.
- **`activate`**, with the limits above as good manners. It is the only one whose file tells every program that search may use its content.

### Patoloco

- [Terms of use](https://patoloco.com.br/documentos/termos), no date, and its [privacy](https://patoloco.com.br/documentos/politica) and [security](https://patoloco.com.br/documentos/seguranca) pages: purchases and warranty only. They mention prices that are late on "plataformas de terceiros/google" (platforms of others), for which it does not answer.
- [robots.txt](https://patoloco.com.br/robots.txt): open, except internal paths such as `/ajax` and `/integracao`.
- Contact: <atendimento@patoloco.com.br>.
- **`activate with limits`**: silent terms, open robots.txt.

### Bringit

- [General conditions](https://www.bringit.com.br/condicoes-gerais), no date, a short page on delivery and payment, and its [privacy policy](https://www.bringit.com.br/politica-de-privacidade), [returns](https://www.bringit.com.br/trocas-e-devolucoes), [delivery](https://www.bringit.com.br/politica-de-entrega) and [questions](https://www.bringit.com.br/perguntas-frequentes). Nothing on the subject.
- [robots.txt](https://www.bringit.com.br/robots.txt): open. It closes `/api`, `/catalog/` and `/brand/`.
- Not clear: partners with a CNPJ see other prices after signing in. We read the public ones only.
- Contact: <atendimento@bringit.com.br>.
- **`activate with limits`**: silent terms, open robots.txt.

### Colombo

- [Sales policy](https://www.colombo.com.br/PoliticaVendas), no date. The privacy part inside it is of 2023-09-29. Prices hold only for the day they are shown, and only on the site. It claims a licence over reviews, which we do not read. The newer [privacy notice](https://www.colombo.com.br/hotsite/politica_privacidade_lp/politica_privacidade_007.html) says nothing on the subject.
- [robots.txt](https://www.colombo.com.br/robots.txt): lets many AI crawlers in by name, under the title "acesso liberado" (access granted). We are not named, so the general rules count: no search, no `/produtoDetalhe`, no filters, no PDF files.
- Not clear: goods of partners in its marketplace have conditions of their own.
- Contact: the [form of its customer service](https://colombo.custhelp.com/app/ask).
- **`activate with limits`**: silent terms, and a robots.txt that welcomes programs.

### Havan

- [Site policy](https://www.havan.com.br/politica-do-site) and [security page](https://www.havan.com.br/politicas-e-seguranca), no date, and its pages on [returns](https://www.havan.com.br/politica-de-trocas), [delivery](https://www.havan.com.br/politica-de-entregas) and [privacy](https://www.havan.com.br/politica-de-privacidade). Nothing on the subject. Prices may change in a short time, it warns, and the link has the current one.
- [robots.txt](https://www.havan.com.br/robots.txt): open for product pages. It closes search, filters, `/catalog/` and `*.php`.
- Contact: its [service portal](https://portalcliente.havan.com.br/atendimento).
- **`activate with limits`**: silent terms, open robots.txt. Prices here should grow old quickly.

### Guerra Digital

- Our catalogue said that no terms were found. The [privacy policy](https://www.guerradigital.com.br/politica-de-privacidade/), of June 2022, ends with a part on how visitors may use the site: "uso adequado dos conteúdos" (proper use of the content). It forbids illegal acts, offensive content and damage to systems. Nothing on robots or copies.
- [Returns](https://www.guerradigital.com.br/trocas-e-devolucoes/): purchases only. Its sitemap has no other legal page.
- [robots.txt](https://www.guerradigital.com.br/robots.txt): that of Nuvemshop. It closes `/search/`, `/comprar/` (cart) and `/frete/`. `/api/` is not closed.
- It runs on [Nuvemshop](#nuvemshop), and the gateway asks the endpoint for agents.
- Not clear: what "proper" means for a program.
- Contact: <contato@guerradigital.com.br>.
- **`activate with limits`**, those of Nuvemshop too.

### iByte

- No terms of use: not in the links of the home page, not in the sitemap's list of pages, not in a web search. Its [privacy notice](https://www.ibyte.com.br/institucional/politica-de-privacidade), [returns](https://www.ibyte.com.br/institucional/politica-de-devolucao-e-reembolso) and [regulations of campaigns](https://www.ibyte.com.br/regulamentos) say nothing on the subject. The foot of each page says that the price that counts is that of the payment screen.
- [robots.txt](https://www.ibyte.com.br/robots.txt): `Allow: /` for everybody. `Disallow: /api/*` comes at the end, under a Google robot, so by the letter it is not for us. It reads like a general rule in the wrong place, so **we should not call `/api/`** there.
- It runs on [VTEX](#vtex).
- Contact: <sac@ibyte.com.br>.
- **`activate with limits`**, product pages only. The least sure of the `activate` ones: the store has no rule at all to read.

### Oficina dos Bits

- No terms of use: its sitemap lists every page of text, and none is about that. Its [privacy policy](https://www.oficinadosbits.com.br/pagina/politica-de-privacidade/), [returns](https://www.oficinadosbits.com.br/pagina/trocas-e-devolucoes/) and [questions](https://www.oficinadosbits.com.br/duvidas-frequentes/) say nothing on the subject.
- [robots.txt](https://www.oficinadosbits.com.br/robots.txt): open for everybody, and then closed for dozens of robots by name: collectors of data, `Scrapy`, `wget`, tools that copy sites. A comment says it would rather not have crawlers "unless they're feeding search engines". Our name is not there, so by the letter we may read product pages.
- It runs on Shoppub. [Shoppub's terms](https://www.shoppub.com.br/termos) cover Shoppub's own site, and not the stores.
- Contact: <vendas@oficinadosbits.com.br>.
- **`ask first`**: the letter allows us, and the list says that somebody there does not want general collectors. A price comparison is close enough to ask. The text looks copied from a public example, which is why we are only fairly sure.

### Savegnago

- It **has** terms of use. The home page links to them in [a privacy centre of another company](https://privacy-central.securiti.ai/#/notices/fbd34612-1bcf-4474-8b51-597b751e979f). That page needs a script, and the robots.txt of its host closes everything to every robot. So a person has to open it.
- The pages on promotions and on substitutions are drawn by a script too, and were not read. The foot of the site says that prices may change without notice, and that it does not sell wholesale.
- [robots.txt](https://www.savegnago.com.br/robots.txt): lets many AI agents in by name. For the others, it closes search and filters.
- It runs on [VTEX](#vtex).
- Contact: <atendimento@savegnago.com.br>.
- **`do not activate`** until a person reads the terms. Look for: robots or "meios automatizados", "reprodução", "uso pessoal", "banco de dados". If they say nothing, it is a case like Havan's.

### Covabra

- Its menu calls one file "Termos e Políticas" (terms and policies): its [manual of conduct](https://covabra.vteximg.com.br/arquivos/Manual_conduta_etica.pdf). **It was not read**: the host answered 429 (too many requests), and we stopped. By its name it is about conduct, and a person should open it.
- Three of its other [policies](https://www.covabra.com.br/politicas) were read and say nothing on the subject: [protection of personal data](https://covabra.vteximg.com.br/arquivos/Politica_protecao_dados.pdf) and [data on the site](https://covabra.vteximg.com.br/arquivos/Politica_tratamento_dados.pdf), of December 2024, and [delivery](https://docs.google.com/document/d/1LjND5zY5IuD8PPbZRo7IzzaRUTc0--l5/mobilebasic), no date. The one on refunds was not opened.
- The foot of the site says that prices hold for that site and that day.
- [robots.txt](https://www.covabra.com.br/robots.txt): closes search, account and checkout.
- It runs on [VTEX](#vtex).
- Contact: <sac@covabra.com.br>.
- **`do not activate`** yet, for two reasons: that file, and that none of 16 pages had product data, so there is nothing to turn on. Another way in, such as the search of VTEX, should be asked first.

### The nine stores on Tray

What they have in common, so that it is said once:

- They run on [Tray](#tray), and the gateway asks the endpoint for agents.
- **robots.txt**: eight have the one of the platform. It lets many robots in by name, AI agents too, and then everybody: `Allow: /`. It closes the cart, the checkout, shipping quotes, `/loja/comparador.php` and `/pricing/`. None closes `/mcp-app/`, the path of the endpoint. Mundoware has its own.
- Where no terms of use were found, they are not in the links of the home page. The address `/termos-de-uso`, where My PC Store has its own, shows no terms in the six others where it was tried.
- `limits` means the limits above and [those of Tray](#tray).

### Andaraki

- No terms of use. Its [privacy policy](https://www.andaraki.com.br/PoliticaDePrivacidade) and [returns](https://www.andaraki.com.br/TrocaseDevolucoes), no date, are about customers only. [robots.txt](https://www.andaraki.com.br/robots.txt).
- Contact: <sac@andaraki.com.br>.
- **`activate with limits`**: nothing against it, and no rule to read.

### CIAPC

- No terms of use. Its [privacy policy](https://www.ciapc.com.br/privacidade), [security](https://www.ciapc.com.br/seguranca) and [returns](https://www.ciapc.com.br/trocas-e-devolucoes), no date, say nothing on the subject. [robots.txt](https://www.ciapc.com.br/robots.txt).
- Contact: <contato@ciapc.com.br>.
- **`activate with limits`**: nothing against it, and no rule to read.

### Comclick

- No terms of use. Its [privacy policy](https://www.comclick.com.br/politica-de-privacidade), no date, once calls itself a policy "de Privacidade e Uso" (of privacy and use), and has no rule on use. It says that visits are logged, to look into fraud. [Security](https://www.comclick.com.br/seguranca), [questions](https://www.comclick.com.br/duvidas-frequentes) and [returns](https://www.comclick.com.br/politica-troca-devolucao) say nothing on the subject. [robots.txt](https://www.comclick.com.br/robots.txt).
- Contact: <contato@comclick.com.br>.
- **`activate with limits`**: nothing against it, and no rule to read.

### Concórdia

- [Policies](https://www.concordia.inf.br/politicas), no date: returns, warranty, used goods and refunds. Nothing on the subject, and the same in [how to buy](https://www.concordia.inf.br/como-comprar). [robots.txt](https://www.concordia.inf.br/robots.txt).
- Contact: <concordia@concordia.inf.br>.
- **`activate with limits`**: silent policies, open robots.txt.

### Mastercell

- Its [privacy policy](https://www.mastercell.com.br/politica-privacidade), of 2020-05-08, says that it is part of the "termos de uso da Loja" (terms of use of the store), which a customer accepts when signing up. **The site does not link to those terms**, and a web search did not find them. They may be in the sign-up, where we do not go.
- That policy and its [returns](https://www.mastercell.com.br/garantia) say nothing on the subject. [robots.txt](https://www.mastercell.com.br/robots.txt).
- Contact: <shop@mastercell.com.br>.
- **`ask first`**: there are terms that nobody here read. Ask for them. If they say nothing, it is a case like My PC Store's.

### Mundoware

- No terms of use. Its [privacy policy](https://www.mundoware.com.br/politica-de-privacidade), no date, and [returns](https://www.mundoware.com.br/garantia-troca-e-devolucao) say nothing on the subject.
- [robots.txt](https://www.mundoware.com.br/robots.txt): its own. `Allow: /` for everybody. The cart and the checkout are closed under Bing's robot only, so by the letter not for us. We keep out of them anyway.
- Contact: <contato@mundoware.com.br>.
- **`activate with limits`**: nothing against it, and no rule to read.

### My PC Store

- [Terms of use](https://www.mypcstore.com.br/termos-de-uso), no date, for whoever uses the store: accounts, orders, prices. Prices and stock change without notice, and count when the order is closed. Nothing on the subject, and the same in [privacy](https://www.mypcstore.com.br/privacidade), [security](https://www.mypcstore.com.br/seguranca) and [returns](https://www.mypcstore.com.br/trocas-e-devolucoes). [robots.txt](https://www.mypcstore.com.br/robots.txt).
- Contact: <atendimento@mypcstore.com.br>.
- **`activate with limits`**: silent terms, open robots.txt. The clearest of the nine.

### OTH

- No terms of use. Its [privacy policy](https://www.oth.com.br/privacidade), of 2023-01-01, and [returns](https://www.oth.com.br/trocas-devolucoes) are **pictures of text**, which a search for words does not see. They were read by eye, and say nothing on the subject. Who does not agree with the privacy policy is asked not to use the site. [robots.txt](https://www.oth.com.br/robots.txt).
- Contact: <comercial@oth.com.br>.
- **`activate with limits`**: nothing against it, and no rule to read.

### Papelaria Judá

- [Terms and conditions](https://www.papelariajuda.com.br/termos-e-condicoes), no date: what the customer and the store promise each other in a purchase. Nothing on the subject, and the same in [security](https://www.papelariajuda.com.br/seguranca) and [returns](https://www.papelariajuda.com.br/devolucoes-trocas). [robots.txt](https://www.papelariajuda.com.br/robots.txt).
- Contact: <vendas@papelariajuda.com>.
- **`activate with limits`**: silent terms, open robots.txt.

## Platforms

### Nuvemshop

The legal pages look empty to a program because each shows a public Google document, and the text is there.

What it documents:

- [Storefront MCP](https://nuvemshop.dev/en-US/ai-agents/storefront-mcp), updated 2026-10-09: "it is a public endpoint for shopper actions". It needs no login, application or key. Requests from servers are expected. 200 calls a minute for each store, from everybody together.
- [Help for merchants about UCP](https://atendimento.nuvemshop.com.br/pt_BR/canais-de-venda/como-vender-por-assistentes-de-ia-na-minha-loja-nuvemshop-com-o-comercio-agentico-ucp), 2026-12-04: a shopper's assistant sees only what the store shows in public, and every store has it on. It is about UCP, and not about the endpoint that we use.
- [Storefront API](https://nuvemshop.dev/storefront-api/getting-started.md), 2026-12-10: answers only for stores that were enabled through their account manager. It is not a way into stores in general.

What the terms say:

- [Terms of use](https://www.nuvemshop.com.br/termos-de-uso/nuvemshop), 2026-12-14. No clause on robots or price comparison. Merchants let Nuvemshop show their content in channels of others, AI agents included (3.6 and 8). We are not one of those channels, so this is no licence for us.
- The same terms (5) forbid users to copy or exploit the services "ou de seus conteúdos" (or their content) without written consent. They are written for merchants, but call everybody who uses the platform a user (1).
- [Partner terms](https://www.nuvemshop.com.br/termos-de-uso/parceiros), 2026-06-18, part E: the API licence is for partners who make applications for merchants. The page of the endpoint asks for no such thing. We read them as two different things, and Nuvemshop does not say so. Its one rule on robots is for affiliates: none to fake visits.
- The [acceptable use policy](https://www.nuvemshop.com.br/termos-de-uso/nuvemshop/aceitavel), 2026-02-11, is about what may be sold.

Not clear: whether answers may be kept, compared or put in a history. Contact: <contato@nuvemshop.com.br>.

**`activate with limits`**. Nuvemshop publishes the endpoint for this kind of client. Besides the limits above:

- only `search_products`, for a question that somebody asked. No cart and no order tracking;
- at most a quarter of the documented limit, as today;
- no trying of addresses in bulk to find stores;
- no price history from it before an answer;
- each store still needs its own review: a merchant who forbids it is not overruled by the platform.

### Tray

What it documents, in [MCP Storefront](https://developers.tray.com.br/ia/mcp-storefront), no date:

- Each store has the endpoint on its own domain, with no key and no sign-up. That is so on purpose: "é isso que permite conectores em nuvem e agentes de terceiros sem chave" (it is what lets cloud connectors and agents of others in without a key).
- It gives only what the store already shows to visitors.
- 60 calls a minute for each IP address, over all stores together. After a 429, wait for the time in `Retry-After`.
- Of its seven tools, one writes: `add-to-cart` makes a real cart. Its [good practices](https://developers.tray.com.br/ia/boas-praticas) ask for the shopper's yes before each call. We never call it.

What its terms say:

- The [contract with merchants](https://tray.com.br/contratos-e-politicas), a file of 2026-09-30. Nothing on robots, agents, visitors or the endpoint. It forbids merchants to copy or take apart the software (17.3), and not the data of the stores.
- [Legal aspects](https://tray.com.br/aspectos-legais), no date: Tray does not answer for the content of the stores. So the one to ask is the merchant.
- No terms of use for the endpoint were found, neither on its page nor in a web search.
- Not read: the contracts for partners who make applications or integrations. They are for the API with keys, which we do not use.

Not clear: whether answers may be kept, compared or put in a history, and whether merchants know that the endpoint is on. Contact: its [contact page](https://tray.com.br/contato).

**`activate with limits`**. Tray publishes the endpoint for this kind of client, more plainly than Nuvemshop does. Besides the limits above:

- only `product-search`, and `products` for one product, for a question that somebody asked. No cart;
- below the 60 calls a minute, over all stores, as today;
- no listing of a whole store with `products`, which would allow it, and no trying of addresses in bulk to find stores;
- no price history from it before an answer;
- each store still needs its own review.

### VTEX

iByte, Savegnago and Covabra run on it.

- [Intelligent Search API v1](https://developers.vtex.com/docs/api-reference/intelligent-search-api-v1): the page needs a script, so its [official description file](https://github.com/vtex/openapi-schemas) was read. Each endpoint "does not require authentication or permissions". The purpose it states is a store's own front end. It does not say that others may, or may not, use it, and states no limit.
- The older [Search API](https://developers.vtex.com/docs/api-reference/search-api) (`/api/catalog_system/pub/`) declares keys in its description file, though its path says "pub". Do not read it as open.
- [VTEX's contract in Brazil](https://www.vtex.com/wp-content/uploads/2025/05/Brasil-MSA-April-26-2024.pdf), April 2024: between VTEX and the merchant. The data in the store belong to the merchant alone (8.3). Nothing on visitors or robots.

So an endpoint that answers is not a permission, and **the one to ask is the merchant**. Product pages follow the review of each store. Calling the search API of a store is `ask first`, unless its terms or robots.txt say more.

## A message to send

For a store marked `ask first`. Nobody sent it. The maintainer fills in the name and may change anything.

> Assunto: consulta sobre leitura de páginas públicas de produtos
>
> Olá! Mantenho o OpenCommerce Gateway, um projeto de código disponível que roda no computador de cada pessoa e compara preços de lojas brasileiras: <https://github.com/v1cferr/opencommerce-gateway>.
>
> Ele lê páginas públicas de produtos, no máximo uma por segundo, identifica-se como `OpenCommerceGatewayBot` e respeita o robots.txt. Guarda apenas fatos, como nome, preço, estoque e horário da leitura, e sempre leva a pessoa à página da loja. Não faz pedidos e não copia fotos nem descrições.
>
> Gostaria de saber:
>
> 1. Vocês permitem esse uso com a loja [nome]?
> 2. Podemos guardar o histórico dos preços lidos?
> 3. Há um limite de acessos, um feed ou uma API que prefiram?
>
> Se preferirem que a loja não seja lida, basta responder a esta mensagem. Obrigado!

## How it was read

- With `curl --compressed` and the gateway's own name, at about one request a second, and with web searches for legal pages. No product page was opened, no endpoint for agents was called, and no form or account was used. In stores on Tray, at most six requests each, and four more for the pictures of OTH, which are on Tray's host for images.
- **Scripts were searched too.** Some stores keep their terms in the data of a script and not in the visible text. So for the seventeen live stores the whole HTML of each page that was kept was searched again, scripts included, with its escapes undone. Nothing new turned up. The same was done with the pages kept of Savegnago, Covabra and Nuvemshop.
- Separate terms of sale were looked for in the links and scripts of the same pages. None was found for the seventeen, except those that Mastercell names. Pages on returns, delivery and warranty that had not been opened before were read in Bringit, Patoloco, Havan, iByte and Oficina dos Bits.
- Some pages about how to buy, delivery or warranty of the stores on Tray were seen in the menu and not opened.
- The hosts of Tray's contracts answered 403 when asked for their robots.txt, so nothing more was asked of them. The contract with merchants was read in a copy that the work on the adapter had downloaded earlier the same day.
- "Nothing" means that a search of the whole text for words on robots, automatic collection, copies, databases, comparison, links and commercial use found no rule. The terms of use of Nuvemshop and part E of its partner terms were read line by line.
- Two mistakes. The first pages of the two addresses of Savegnago's privacy centre were requested in the same step as the robots.txt that closes one of them. Both came without text. And a second file of Covabra was requested right after the first 429. Nothing else was asked of those hosts.
- Sites change, and terms may be in places that we did not see, such as the screens of an account.
