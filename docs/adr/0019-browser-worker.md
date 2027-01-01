# ADR 0019: A browser worker is optional, and not built yet

Status: Accepted (V1C-142)

## Context

Some pages show a price or a delivery cost only after their scripts run. A
browser reads them. An agent that drives a browser, such as
[Browser Use](https://github.com/browser-use/browser-use), also finds its way
in pages that nobody wrote a script for.

What we measured on 2026-12-31, over 18 stores: 13 answered plain requests. Two
answered 403, and a browser would not make reading them allowed: it would only
hide who asks. The lists of pages of the other three could not be read, which
is not something that a browser solves. So no store needs one yet. The first
real need is the delivery cost, which some stores show only after a CEP is
typed into the page.

We read the source of Browser Use 1.0.12 (2026-12-08, MIT, Python 3.11 or
later) and of 0.13.14, the last of the old line. We ran neither.

## What we found in Browser Use

| Topic         | 1.0.12                                                                                                         |
| ------------- | -------------------------------------------------------------------------------------------------------------- |
| How it works  | The model writes Python, which runs as the user who started it                                                 |
| Browser       | By default a paid one in the cloud, with a US proxy, stealth and CAPTCHA solving; a local one can be asked for |
| Actions       | None can be taken away                                                                                         |
| Limits        | Steps and total time. None on money, and some calls to the model are not counted as steps                      |
| Allowed sites | Main page only; not what the page loads, nor what the Python code opens                                        |
| Secrets       | The code it writes can read the environment, so a hostile page could reach the API key                         |
| robots.txt    | Not read                                                                                                       |
| Telemetry     | On by default, with visited addresses and the final result                                                     |
| Replay        | None                                                                                                           |

The old line can remove actions, but its instructions tell the model to look
for a way around a login wall or a 403, and its check of allowed sites accepts
`good.com.evil.com` when they are written with `https://`.

## Decision

- **Order of acquisition does not change:** official APIs and feeds, JSON-LD,
  deterministic extraction, a scripted browser, and an agent last.
- **When a page that we may read needs a browser, Playwright comes first,**
  with a fixed script per store. It repeats, it can be replayed, and it costs
  no inference.
- **Browser Use is only an experiment (strategy C)**, to measure whether it
  finds offers that the others miss. It is off by default and never a fallback.
- **The gateway owns the limits, because the library cannot.** Any browser
  worker runs under all of these:

  1. One container per job, thrown away after it: not root, read-only, without
     the home folder or the repository, with limits of CPU, memory and
     processes.
  2. Network only through a proxy of ours, with a list of hosts and private
     addresses blocked.
  3. robots.txt and the store's policy are checked before the job and again in
     the proxy.
     Note of 2026-12-31: an ordinary HTTPS proxy sees hosts and not paths, so
     it cannot do this. [ADR 0022](0022-browser-for-pages-that-need-it.md)
     proposes one that can.
  4. No key inside. Calls to a model go through the gateway, which reserves
     budget first and refuses when it is spent (V1C-141).
  5. A limit of jobs at a time, of steps, and a hard stop by the clock.
  6. CAPTCHA, login, 403 or 429 end the job. The answer is "unknown".
  7. What it returns is not verified until the gateway finds it in the page
     that was kept.
- **Settings for Browser Use, if it is tried:** exactly 1.0.12, with hashes;
  `Browser('chromium', headless=True, allowed_domains=[...], keep_alive=False)`
  and never `Browser()`; `Agent(..., judge=False, web_search=False,
  use_vision=False)` without `sensitive_data`; `run(max_steps=10,
  timeout=120)`; `ANONYMIZED_TELEMETRY=false`, `BROWSER_USE_AUTO_LOGIN=false`
  and no `BROWSER_USE_API_KEY`.
- **Never:** solving a CAPTCHA, changing address to get past a block, hiding
  that it is automated, using a person's session, filling a cart or paying.

## When to build it

When a store that allows us shows a field that matters only through a script,
and a case of the benchmark needs that field.

## Consequences

- Delivery costs that need a CEP stay "not stated" for now.
- Strategies B and C appear in the benchmark as not built, not as beaten.

## Not checked

Memory and CPU of either; whether telemetry is silent when turned off; what
its dependencies do.
