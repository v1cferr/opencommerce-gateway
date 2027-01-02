# Is a browser needed?

Measured on 2027-01-01, for issue #49. [ADR 0022](../adr/0022-browser-for-pages-that-need-it.md), still proposed, sets the bar: three stores that allow us, and two cases of the benchmark, miss a field that only a script shows.

**The bar is not met, so no browser was built.** Nor was Browser Use tried: the record puts it after Playwright.

## What was read

The 68 product pages of five stores that nine development questions had led to, as they came over HTTP, without running a script. They stay on one machine. No store was asked anything for this report.

| Store            | Product pages | Price  | Pix price          | Stock  | Asks for a CEP |
| ---------------- | ------------- | ------ | ------------------ | ------ | -------------- |
| KaBuM            | 23            | stated | in the page's text | 21     | 23             |
| Patoloco         | 2             | stated | in the page's text | stated | 2              |
| Guerra Digital   | 13            | stated | in the page's text | stated | 13             |
| Oficina dos Bits | 23            | stated | in the page's text | stated | 23             |
| iByte            | 7             | stated | in the text of one | stated | 7              |

"Stated" means in the structured data of every page. "In the text" means that the word is there, not that the gateway reads the value.

## What only a script shows

- **The delivery cost**, in all five: it comes after a CEP is typed. In three of them robots.txt closes what it would go through, or may: `/frete/` at Guerra Digital, `/api/` and `/checkout/` at iByte, and `/ajax` at Patoloco. At KaBuM and Oficina dos Bits the address was not looked for. So at most two stores could allow it, and the bar asks for three.
- **The Pix price of iByte**, in the data of a script on six of seven pages. The page carries it, so an adapter comes before a browser.

## What this does not say

- Stores whose pages have no product data were not looked at one by one. Eight pages of ITX Gamer had none: they may be categories, or need a script.
- Words were searched in the pages by a program, and nobody looked at each page.
- Five stores are few. The report is worth repeating when more are live.

## When to look again

The maintainer agreed on 2027-01-01 to wait. Issues #49 and #50 stay open. Any of these is a reason to measure again, with the same report and on pages already kept:

| What is counted                                                                                 | Look again when                        | On 2027-01-01                          |
| ----------------------------------------------------------------------------------------------- | -------------------------------------- | -------------------------------------- |
| Stores that allow us, state no price or stock in the page, and show it after a script           | 3, or 1 that sells what none else does | 0 known                                |
| Ready cases of the benchmark that fail only for such a field                                    | 2                                      | 0                                      |
| Stores that allow us, and whose robots.txt leaves open the address that gives the delivery cost | 3                                      | at most 2, not confirmed               |
| Real questions whose pick would change if the delivery cost of a store were known               | 1 in 5 of those asked, and 10 asked    | not counted yet                        |
| `candidate` stores of the [catalog](../STORES.md) that wait for nothing but a script            | 5                                      | not known: 8 pages of 1 store had none |

Looking again is not building. ADR 0022 still decides that, and asks for all of this:

1. An adapter for the data that the page already carries, or for an official endpoint, cannot give the field.
2. The store's terms and robots.txt allow the page **and** what it loads. A browser changes neither.
3. One store shows with Playwright the same value that a person sees, in a replay that gives it again.
4. Memory and time of a job are measured on the machine that will run it.

Browser Use comes after that. It needs, besides, a task that a fixed script for one store cannot do, a budget that stops it in a test with a fake model, and the maintainer's yes for each paid run. Until then it costs nothing, because it is not there.

These are **not** reasons: a store that answers 403 or shows a CAPTCHA, terms that forbid robots, and a page that is merely slow.
