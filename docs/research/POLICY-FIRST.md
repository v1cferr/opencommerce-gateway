# Policy before collection

What a store allows is read before its pages, by every agent and person that works on this project. This page has the order, what checks it, what no check sees, and the day on which the order was wrong.

## The order

1. **What we know.** `gateway stores policy HOST` looks in [the catalog](../STORES.md) and in the [list of refusals](../../internal/stores/refusals.json). If it says `stop`, ask nothing: not the home page, not its images, not its API.
2. **robots.txt, alone.** The same command reads it, for the exact path, with the gateway's own name. A path that is closed, or an answer of 401, 403 or 429, ends it.
3. **The terms.** Look for robots, automatic reading, copies, personal use, databases and comparison. Terms that forbid it, or that you cannot read, end it. Some stores have terms of use **and** terms of sale: read both.
4. **A few pages**, one a second, with the gateway's own name. One 403 or 429 ends that host for the day. No CAPTCHA, login or block is worked around.

Do one step and read its answer before the next. Steps in one script, or in calls that run together, are how the order gets lost.

Write down what you found: a store in the catalog, and a host that refused and is no store to turn on in the list of refusals, with its day and the document that says more.

## After a mistake

1. Stop. Ask that host for nothing else, also not to confirm the mistake.
2. Delete what was collected, and do not use it in results.
3. Write down here the host, the day, how many requests and why.
4. Tell the maintainer, in the report of the same work.

## What checks it

| Check                                                                             | Who it stops                                                                           | When                                                       |
| --------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| The gateway's own client: an allowlist, and robots.txt on each page               | The gateway                                                                            | Always                                                     |
| `gateway stores policy`                                                           | Whoever runs it. Exit code 0 is allowed, 3 is stop, 4 is ask a person                  | When it is run                                             |
| `gateway stores check`                                                            | Whoever runs it: it refuses what is known to be a stop                                 | Before its first request                                   |
| A [hook](../../.claude/hooks/store-policy.py) of Claude Code, which works offline | Claude Code and its subagents, in WebFetch, Bash, Monitor and the navigation of Chrome | Before each call, when the session started in this project |

The hook has two rules:

- **Known to be a stop:** denied each time, with the reason.
- **To be asked about in the catalog, or a `.com.br` that is not in it:** denied **once** for each agent, with the order above. The same call goes through when it is made again. Its robots.txt is never denied, nor are hosts that start with `docs.`, `api-docs.`, `developer.` or `developers.`.

Everything else goes through with no message: GitHub, documentation, registries of packages.

### What the hook does not see

- **Hosts that are not in the command:** in a script or a file that it runs, in a variable that is put together, in a shortened link or a redirect.
- **Code written in the command that names no library that asks.** An edit of a document with Python names stores, and asks nobody.
- **Unknown stores outside `.com.br`**, such as `.com` or `.ind.br`.
- **Whether the order was kept.** The second call goes through because the agent says that it looked. Nobody checks that.
- **Other tools:** web searches, other MCP servers, clicks in a browser, and other agents such as Codex. For them there is only [the rule](../../AGENTS.md).
- **Accounts of a platform with another name** than that of the store.

It may also stop a command that only names a store next to a program such as `curl`, for example in a commit message. Take the name out of that command, or put the text in a file.

**What it costs you.** It runs for everybody who opens the repository in Claude Code and trusts the folder. It asks nobody, and takes some 30 ms for each call. The name of a host that it stopped once is kept as an empty file in the temporary folder, and nothing of the command. It needs `python3`, 3.9 or newer: without it, each session says once that nothing is checked. To turn it off for yourself, set `"disableAllHooks": true` in `.claude/settings.local.json`, which turns off your other hooks too. The rule still holds.

**How often it stops work.** We gave it the 1,854 calls of one long session of this project, from before it existed. It would have stopped some 20 calls for hosts on the list, and told an agent to look first in up to 19 more. Most were the real requests that this page is about, and some were edits of documents, which it lets through now.

When the hook fails, the tool runs and the person sees a message. It is a reminder that is hard to miss, and not a wall: it is not for an agent that wants to go around it.

## What happened on 2027-01-01

Agents of this project did research on stores, with `curl`, a tool that reads web pages, and scripts. Three times policy came after collection:

| Hosts                        | What was asked                 | What was missed                                                                                         |
| ---------------------------- | ------------------------------ | ------------------------------------------------------------------------------------------------------- |
| Polishop, Arno               | 11 and 10 pages                | Their terms forbid it. The first look missed the clause at Polishop, and the terms of sale of Arno      |
| Tauste, Mercadinhos São Luiz | The home page of each          | Their robots.txt closes everything                                                                      |
| 18 stores on VTEX            | One call to the search of each | Nobody had decided that it may be used. robots.txt left it open. 11 answered 429, with the reason `bot` |

Two smaller ones are in [Store terms](STORE-TERMS.md#how-it-was-read): a page that was asked for in the same step as the robots.txt that closes it, and one request more after a 429 of Covabra.

**What was done.** No block, login or CAPTCHA was worked around. The agents stopped, the lists of pages of Polishop and Arno were deleted, both are `blocked` in the catalog, and nothing was asked of these hosts again. The gateway has no code for the search of VTEX ([ADR 0032](../adr/0032-what-a-vtex-page-says.md)). What is published of that day is in [Stores on VTEX](VTEX-STORES.md) and [Groceries](GROCERIES.md): counts, and no content of the stores.

**Why.** The gateway checks robots.txt and an allowlist in its own code. The tools of the agents do not, and the order was only written for one command. Nothing knew it when a page was asked for.

**What would be different now.** At a `.com.br` that nobody looked at, which these were, the hook stops the first call that names it, and says the order. Terms that are misread, as at Polishop, would still be misread. So the clause to look for is written above, and a doubt is for a person.

## The list of refusals

It says `again` for an answer that was of one day, such as 429. We chose 2027-02-01. That day opens nothing: the verdict goes from `stop` to `ask a person`. A rule, such as a robots.txt that closes everything, has no such day.

- Six hosts are on it with no record of what they answered: eFácil, Nestlé, Fallenstore, Infoparts, Megamamute and TGT. They were on the list to leave alone at the end of that day.
- Decathlon answered 429 to the request for its robots.txt, as the catalog says.
- An entry without a dot is a name: `zaffari` is `zaffari.com.br`, `zaffari.com` and its files at VTEX. Research often wrote down the name of a shop and not its address, so a few names may not be those of the right host, and may stop another one.
