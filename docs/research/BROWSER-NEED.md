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
