# ADR 0022: A real browser, only for pages that need it

Status: Proposed (V1C-136). It corrects one point of
[ADR 0019](0019-browser-worker.md) and says when its worker is built.

## Context

ADR 0019 left the browser for when a store that allows us shows a field that
matters only through a script. It did not say how we would find out, nor how
much is enough.

It also asked our proxy to check robots.txt. An ordinary HTTPS proxy cannot:
it sees the name of the host, and the path is encrypted. The browser cannot be
trusted with that check either. Interception in Playwright
[sees only the first address of a redirect](https://github.com/microsoft/playwright/blob/main/docs/src/api/class-page.md),
and service workers go around it unless they are blocked.

## Decision

- **First a report, without a browser.** It reads pages that the gateway may
  read, as they are kept by the benchmark, and lists for each store the fields
  that the plain page does not state. It tells a field that only a script
  shows from one that the store does not publish.
- **The bar:** three stores that allow us, and two cases of the benchmark, miss
  a field that only a script shows. Below it, nothing is built. An adapter for
  the data that the page already carries comes before a browser.
- **Playwright, then Browser Use.** Playwright for Python, Chromium only, in an
  image of ours, with one fixed script per store. Browser Use stays an
  experiment of the benchmark (strategy C), off by default and never a
  fallback. It is tried only after the same pages were read with Playwright.
- **The proxy ends TLS inside the job.** Each job has its own proxy, with a
  certificate authority made for the job and trusted only by its browser. So
  the proxy sees every address, those of redirects and of what a page loads
  too. It applies the list of hosts, robots.txt, the pace of the store and the
  block of private addresses, and keeps the answers for replay. The browser has
  no other way out. Service workers and WebSockets are blocked.
- **A page that refuses is not read.** CAPTCHA, login, 401, 403 and 429 end the
  job with "unknown". The browser says who it is: no stealth, no change of
  address, no person's session.
- **Isolation as in ADR 0019:** one container for each job, not root, with the
  sandbox of Chromium on, read-only, and limits of memory, processes and time.
  One job at a time to begin with.
- **Money is counted outside Browser Use.** It limits steps and time, and tells
  the cost after the run. So its model is reached only through a proxy of ours,
  which reserves the most that each request can cost, repeated ones too, and
  refuses when the budget of [ADR 0020](0020-inference-budget.md) is spent. The
  key is in that proxy and never in the job.
- **What a browser reads is evidence like any other.** The page is kept with
  its versions and hashes, and a value counts only if the gateway finds it
  there again.

## Alternatives considered

- **Checking robots.txt only before the job:** misses redirects and what the
  page loads.
- **Trusting the interception of the browser:** has the holes above.
- **playwright-go:** no second language, but
  [its Chromium was five versions behind](https://github.com/playwright-community/playwright-go/releases),
  and it needs Node anyway.
- **chromedp:** no driver to install. The next choice, if Python is too much.
- **A browser in the cloud:** sends what people look for to one more company,
  and sells ways around blocks.

## Consequences

- The delivery cost that a store shows only after a CEP is typed stays "not
  stated" until the bar is met. Typing it may mean an internal address of the
  store, which has to be allowed like any other.
- A proxy that ends TLS is one more thing to get right. Its authority must not
  leave the job.
- A few sites will refuse a browser that says it is automated. That is their
  answer.

## Not checked

Memory and time of a browser; whether pages notice the proxy; whether
the telemetry of Browser Use is silent when it is off.
