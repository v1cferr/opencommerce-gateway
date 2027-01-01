# ADR 0027: The MCP tools are a versioned contract

Status: Proposed (V1C-143)

## Context

Clients of MCP name tools: in lists of what is allowed, in rules of a proxy, in
prompts. An update of another MCP server renamed its tools, and everything that
named them stopped working, without an error that said why. The REST API has its
contract in OpenAPI. The tools had only tests that list their names, and a change
of a name and of its test in one commit would have passed.

## Decision

- **The tools are a file** for each server, `api/mcp/gateway.json` and
  `api/mcp/remote.json`: names, inputs, outputs and hints, one field in each line. A test fails when the gateway offers something
  else.
- **CI compares with the base branch.** A snapshot alone is regenerated without a
  second look. An incompatible change needs a new major version, any other a new
  minor one. What cannot be understood counts as incompatible.
- **The version is of the contract, not of the program.** It starts at 1.0 while
  the project is pre-alpha, because clients already depend on the names.
- **Who runs a gateway can check it:** `mcpcontract check` compares a running one,
  through any proxy, with the contract and with the tools that a client needs.
- **A new name comes before the old one goes**, for at least until the next major
  version.

## Alternatives considered

- **The JSON Schemas as they are:** nearly 400 KB, mostly the same parts again and
  again. Nobody would read the difference.
- **A prefix or a version in each name,** such as `search_products_v1`: clients
  would have to change for each version, which is what this avoids.
- **The version in the answer to `initialize`:** few clients show it or act on it.
  It can be added when one does.
- **An existing tool to compare schemas:** those that we know compare OpenAPI, and
  hints and lists of allowed tools matter as much here.

## Consequences

- A change of an output type in Go is a change of the contract, and shows in the
  review.
- Limits that are only in a description, such as "1 to 100", are not compared.
- Two changes of the contract at the same time may choose the same version, and Git
  sees no conflict. The second one fails in CI once it is brought up to date with
  `main`, which the merge requires.
- CI also runs when a pull request is edited, because that is how GitHub tells of
  another base branch.
