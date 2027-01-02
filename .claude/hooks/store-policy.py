#!/usr/bin/env python3
"""Stops a tool before it asks a store that said no.

Claude Code runs it before WebFetch, Bash, Monitor and the navigation of a
browser, with the call as JSON on stdin. It reads what the repository knows and
asks nobody. It denies:

- a host or path that the repository says to leave alone, each time;
- a host that the catalog says to ask about, or a .com.br that nobody looked at,
  the first time that an agent goes there, with what to do first. Not its
  robots.txt, which is how to find out.

What it does not see is in docs/research/POLICY-FIRST.md. When it fails, the
tool runs, and the person sees a message. It never repeats the command, which
may have a secret.

The rules are those of internal/stores/policy.go, and internal/stores/hook_test.go
runs both on the same cases.
"""

import datetime
import hashlib
import json
import os
import posixpath
import re
import sys
import tempfile
from urllib.parse import unquote

HERE = os.path.dirname(os.path.abspath(__file__))

# An address, or a host alone, and its path.
ADDRESS = re.compile(
    r"(?P<scheme>https?://)?(?:[^\s/@'\"<>]*@)?(?P<host>(?:[a-z0-9_-]+\.)+[a-z]{2,})\.?(?::\d+)?(?P<path>/[^\s'\"<>|;]*)?",
    re.I,
)
# Another address inside one, as readers and archives have.
INNER = re.compile(r"(?=https?://(?:[^\s/@'\"<>]*@)?(?P<host>(?:[a-z0-9_-]+\.)+[a-z]{2,})(?::\d+)?(?P<path>/[^\s'\"<>|;]*)?)", re.I)

# Programs that are only for asking, or the gateway when it asks.
ASKS = re.compile(
    r"(?<![\w.-])(?:curl|wget|xh|httpx|aria2c|lynx|w3m|bdata|brightdata|nimble)(?=\s)"
    r"|(?:^|[;|&(\n])\s*https?\s"
    r"|(?<![\w.])stores\s+check(?=\s)"
)
# Programs that may ask: then only an address counts, and not one in code that is
# written in the command, such as an edit of a document. When the command names a
# library that asks, any host counts.
MAY_ASK = re.compile(r"(?<![\w.-])(?:python[\d.]*|node|deno|bun|ruby|perl|php|go)(?=\s)")
LIBRARY = re.compile(r"urllib|urlopen|requests|aiohttp|http\.client|HTTPSConnection|net/http|LWP|fetch\(|https?\.(?:get|request)\(|\bsocket\b|playwright|selenium|['\"](?:curl|wget)['\"]")
CODE = re.compile(r"""(<<-?[ \t]*(['"]?)(\w+)\2[^\n]*\n).*?(?:\n[ \t]*\3(?=\n|$)|\Z)|(\s-[ce][ \t]+)(?:"(?:\\.|[^"\\])*"|'[^']*')""", re.S)
# This is the question that comes first. It asks for robots.txt only.
POLICY = re.compile(r"(?<![\w.])stores\s+policy\b[^\n;|&]*")
# Documentation is not a store.
DOCUMENTS = re.compile(r"(?:developers?|docs|api-docs)\.")


def addresses(tool_input):
    """The hosts that a call may ask, each with its path."""
    if "url" in tool_input:
        text = tool_input["url"]
        found = [m for m in [ADDRESS.match(text)] if m]
    else:
        text = POLICY.sub(" ", tool_input.get("command", "").replace("\\\n", " "))
        found = list(ADDRESS.finditer(text))
        if not ASKS.search(text):
            if not MAY_ASK.search(text):
                return []
            if not LIBRARY.search(text):
                text = CODE.sub(lambda m: m[1] or m[4], text)
                found = [m for m in ADDRESS.finditer(text) if m["scheme"]]
    found += INNER.finditer(unquote(text))
    return [(m["host"].lower(), m["path"] or "/") for m in found]


def within(host, domain):
    return host == domain or host.endswith("." + domain)


def at_platform(name, host, platforms):
    return any(host.endswith("." + p) and host[: -len(p) - 1].split(".")[-1].split("--")[-1] == name for p in platforms)


def covers(entry, host, platforms):
    if entry == "*":
        return True
    if "." in entry:
        return within(host, entry.removeprefix("www."))
    return within(host, entry + ".com.br") or within(host, entry + ".com") or at_platform(entry, host, platforms)


def known(catalog, refusals, host, path, today):
    """stop, ask, allowed or nothing, and why."""
    at = posixpath.normpath("/" + unquote(re.split(r"[?#]", path)[0]).lstrip("/")).lower() + "/"
    platforms, past = refusals["platforms"], ""
    for r in refusals["refusals"]:
        if r.get("paths") and not at.startswith(tuple(r["paths"])):
            continue
        if not any(covers(h, host, platforms) for h in r["hosts"]):
            continue
        why = f"{r['why']} That was on {r['day']}: {r['written']}."
        again = r.get("again")
        if not again or today < again:
            return "stop", why + (f" A person may decide to look again from {again}." if again else "")
        past = why
    for s in catalog:
        names = (s["id"], s["id"].replace("-", ""))
        if not within(host, s["host"].removeprefix("www.")) and not any(at_platform(n, host, platforms) for n in names):
            continue
        why = f"{s.get('why', '')} {s.get('note', '')} The catalog, on {s['checked']}.".strip()
        advice = s.get("advice", "")
        if s["status"] == "blocked" or s["terms"] == "forbidden" or advice == "no":
            return "stop", why
        if past:
            return "ask", past
        if advice in ("activate", "limits") or not advice and s["terms"] == "silent":
            return "allowed", why
        return "ask", why
    return ("ask", past) if past else ("", "")


def first_time(call, host):
    """If this agent was not stopped at this host before."""
    who = hashlib.sha256(f"{call.get('session_id')} {call.get('agent_id')}".encode()).hexdigest()[:16]
    folder = os.path.join(call.get("scratchpad_dir") or tempfile.gettempdir(), f"store-policy-{getattr(os, 'getuid', int)()}-{who}")
    os.makedirs(folder, mode=0o700, exist_ok=True)
    try:
        os.close(os.open(os.path.join(folder, host), os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600))
    except FileExistsError:
        return False
    return True


def reason(call, data):
    """Why the call may not run, or nothing."""
    found = addresses(call["tool_input"])
    if not found:
        return ""
    with open(os.path.join(data, "catalog.json"), encoding="utf-8") as f:
        catalog = json.load(f)
    with open(os.path.join(data, "refusals.json"), encoding="utf-8") as f:
        refusals = json.load(f)
    today = datetime.date.today().isoformat()
    look = []
    for host, path in found:
        verdict, why = known(catalog, refusals, host, path, today)
        if verdict == "stop":
            return (
                f"Store policy: make no request to {host}, with any tool. {why} "
                "Go on without it, and say so in your report. If this is wrong, the maintainer changes the entry. "
                "If the command only names the store, take the name out of the command that asks: docs/STORES.md."
            )
        if re.split(r"[?#]", path)[0] == "/robots.txt" or DOCUMENTS.match(host):
            continue
        if verdict == "ask" or not verdict and host.endswith(".com.br"):
            look.append((host, why or "Nobody wrote down what it allows."))
    look = [(h, w) for h, w in dict(look).items() if first_time(call, h)]
    if not look:
        return ""
    return (
        "Store policy: this was stopped once, before any request. "
        + " ".join(f"{h}: {w}" for h, w in look)
        + " First its robots.txt, alone. Then its terms. Only then a few pages, one a second. "
        "Stop if one of them says no, or answers 401, 403 or 429, and write it down: docs/STORES.md. "
        "If you did this, or it is not a store, or a person said yes, make the same call again."
    )


def main():
    try:
        data = sys.argv[1] if len(sys.argv) > 1 else os.path.join(HERE, "..", "..", "internal", "stores")
        why = reason(json.load(sys.stdin), data)
        if not why:
            return
        out = {"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": why}}
    except Exception as e:  # noqa: BLE001 - a bug here must not stop all work
        out = {"systemMessage": f"The store policy hook did not check this call ({type(e).__name__}). Check the host by hand: docs/STORES.md."}
    print(json.dumps(out))


main()
