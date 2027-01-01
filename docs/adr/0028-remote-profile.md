# ADR 0028: Agents elsewhere get a server of their own

Status: Proposed (V1C-141)

## Context

An agent in a web app or on a phone cannot reach a gateway that listens on
loopback. The gateway has one token for everything: who has it reads watches,
which say what a person wants to buy, and can create and stop them. Several
tools take a postal code. A model that reads pages of strangers should not
decide what it may do.

## Decision

- **Another process, `gateway remote`.** It has no REST, no watches, no alerts
  and no quotes. What is not in the process cannot be reached by a mistake in a
  rule.
- **Seven tools that only read, and inputs of their own.** The types have no
  postal code, and the server refuses fields that it does not know. What is
  known of deliveries is left out of the history.
- **A token for each client, with its tools.** A file has the SHA-256 of each
  token, and is read again when it changes, so access ends with the next
  request. A mistake in the file lets nobody in.
- **Limits for each client, and one line in the log for each call** with an id
  that the answer has too. What was asked is not in the log.
- **It reads the database as a role that sees one table,** in a connection that
  only reads, or runs without a database.
- **It listens on loopback.** Another address takes a setting of its own, for a
  private network of containers. TLS, a public name and the sign-in of people
  are left to what is in front, and the repository does not choose it.

## Alternatives considered

- **Rules for each token in the same process:** less to run, but every new tool
  and route would be open until somebody remembers the rule.
- **OAuth in the gateway:** web agents ask for it, and it would do without a
  portal. It is also an authorization server to keep safe, for one person. What
  is in front already has it. Reconsider when several people share a gateway.
- **No token, trusting the tunnel:** any program on the machine could then use
  it, and one client could not be stopped alone.

## Consequences

- The two processes do not share their limits for a store, nor what they keep of
  its pages.
- Inputs exist twice. A test lists the tools and refuses a postal code in each.
- Who signs in is known to the portal, not to the gateway: for it, all people
  behind one token are one client.
- Connecting a real client from outside still needs the maintainer's word.
