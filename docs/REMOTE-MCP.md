# Agents on other machines

`gateway remote` is for an agent that does not run on this machine, such as one on a phone or in a web app. It is a server of its own, with a few tools that only read. What a client may do is decided here, whatever its model was told. The decision and its alternatives are in [ADR 0028](adr/0028-remote-profile.md).

**Nothing here puts the gateway on the internet.** The server listens on this machine only. What brings requests from outside, such as a tunnel, is for you to set up, and to think about first: see [Before you open it](#before-you-open-it).

## Architecture

```text
agent ──HTTPS, sign-in──> tunnel or portal ──loopback, token of a client──> gateway remote ──> stores (allowed domains only)
                                                                              └──reads──> PostgreSQL (one table, role ocg_remote)

this machine: gateway (REST, MCP, watches, alerts) is another process, and is not reached from there
```

## What a client may do

| Tool                                                      | What it reads                                   |
| --------------------------------------------------------- | ----------------------------------------------- |
| `search_products`, `compare_offers`, `recommend_products` | Stores that are configured                      |
| `plan_basket`                                             | The same. It plans, and there is no cart        |
| `verify_offer`                                            | One page, on an allowed domain                  |
| `get_offer`, `price_history`                              | What the gateway saw before. Needs the database |

| It does not have                          | Why                                                                                     |
| ----------------------------------------- | --------------------------------------------------------------------------------------- |
| Watches and alerts                        | They say what a person wants to buy, and change the gateway                             |
| `quote_shipping`, `cep` and `price_basis` | They need the postal code of a person. Fields that the server does not know are refused |
| Deliveries in `price_history`             | They say in which region somebody asked. The list is always empty                       |
| REST, readiness and the API description   | Not needed. Only `/mcp` and `/healthz` answer                                           |
| Anything that buys, reserves or pays      | The gateway has none                                                                    |

A postal code written with its hyphen inside the words of a search or of a list is refused too, and no store is asked. This is for mistakes, and not a wall: eight digits without a hyphen may be a product code, and go through. The address for `verify_offer` and the ids of offers are not looked at. A part number of five digits, a hyphen and three digits is refused by this as well.

What an outside client asks for is not stored in the database. With a database, its searches do look among the offers that the local gateway kept, to read again the pages of what stores no longer list. So a client can learn that this gateway read a page before, and not who asked for it ([ADR 0034](adr/0034-listings-that-are-known.md)).

## Start it

```sh
export OCG_REMOTE_CLIENTS_FILE="$PWD/secrets/remote-clients"
export OCG_STORES=kabum,patoloco OCG_DISCOVERY_DIR="$PWD/data/discovery"

bin/gateway remote add phone -token-file secrets/remote-phone   # the token is written there, and nowhere else
bin/gateway remote                                              # http://127.0.0.1:8081/mcp
```

| Variable                                                                 | Meaning                                                                                        |
| ------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------- |
| `OCG_REMOTE_CLIENTS_FILE`                                                | Required. Who has access: a name, the SHA-256 of a token and the tools, on each line           |
| `OCG_REMOTE_ADDR`                                                        | IP address and port, `127.0.0.1:8081` if not set                                               |
| `OCG_REMOTE_ALLOW_NON_LOOPBACK`                                          | `true` lets it listen on another address, for a private network of containers. There is no TLS |
| `OCG_DATABASE_URL`, `OCG_DATABASE_PASSWORD_FILE`                         | Optional. Without them there is no `get_offer` and no `price_history`                          |
| `OCG_STORES`, `OCG_EGRESS_ALLOWED_DOMAINS`, `OCG_DISCOVERY_*`, log level | As in [Development](DEVELOPMENT.md#configuration)                                              |

With a database, use a role of its own. Of the gateway's tables it reads the one with offers, and nothing else. It still has what PostgreSQL gives to every role, such as temporary tables. The gateway also opens the connection as read-only.

```sh
psql "$ADMIN_URL" -v ON_ERROR_STOP=1 -f deploy/postgres/remote-reader.sql
psql "$ADMIN_URL" -c '\password ocg_remote'
```

### NixOS

```nix
{
  imports = [ inputs.opencommerce-gateway.nixosModules.remote ];
  services.opencommerce-gateway-remote = {
    enable = true;                                  # false, and a rebuild, turns it off
    catalogStores = [ "kabum" "patoloco" ];         # names from `gateway stores`: docs/STORES.md
    # allowedDomains = [ "www.store.example" ];     # and a store that is not in the catalog
    # stores = [ "www.store.example" ];
    # databaseUrl = "postgres://ocg_remote@127.0.0.1:5432/opencommerce?sslmode=disable";
    # databasePasswordFile = "/run/secrets/ocg-remote";
  };
}
```

It runs as a user of its own, confined by systemd, and opens no port of the firewall. Nobody has access until you run `sudo opencommerce-remote add phone -token-file /root/phone.token`. The service reads the file of clients, and cannot change it or see the token. `nix build .#checks.x86_64-linux.remote -L` tests it in a virtual machine.

## Access

The token goes in `Authorization: Bearer …`, or in `X-Ocg-Client-Token` when something in between already uses the first one. The second one wins.

- **Give less:** `gateway remote add phone -token-file FILE -tools search_products,verify_offer`.
- **Take it away:** `gateway remote remove phone`. The next request is refused, also in a session that is open. The others go on.
- **A new token:** remove, and add again.
- **See who has access:** `gateway remote list`.

A file with a mistake in it, or that others can write to, lets nobody in. In a container the file of clients has to be readable by the user that runs there: it has hashes only, so mode 644 in a folder of yours is enough. The server has to see it change, so mount its folder and not the file itself.

| Limit, for each client     | Value                           |
| -------------------------- | ------------------------------- |
| Requests in a minute       | 120                             |
| Calls of tools in a minute | 20                              |
| Calls at the same time     | 3                               |
| Size of a request          | 64 KiB, and one request in each |
| Time of a call             | 30 s                            |

Half of what a minute allows can come at once. The limits of each store, which protect the store, hold for all clients together. They are kept by each process: the gateway and `gateway remote` do not know of each other, so a store may be asked by both.

## What is written down

One line for each call, and the answer has the same `run_id`, in its `_meta` and as a last line of text, `run_id: …`, for clients that do not show the first:

```json
{"msg":"remote call","run":"705394c17157a408","client":"phone","tool":"recommend_products","outcome":"ok","bytes":2768,"duration_ms":597}
```

What was asked is not there, and neither are tokens. Only fields of a list are written, and of an error only its kind, because its text has addresses of pages. A call that is refused counts as a call. Requests without a good token are refused, and at most ten of them in a minute are written down.

## Before you open it

The server needs something in front of it that has TLS, a public name and a sign-in for people. Requirements for it:

- It connects outwards, so that no port of your network is opened.
- It asks people to sign in, and lets in only those you name. The token of the gateway says which client this is, and not which person.
- It passes on every `Mcp-*` header, which newer versions of the protocol need.
- It adds the token of a client to each request, and keeps it secret.

Two that fit, from their documentation on 2027-01-01. The first was used with this gateway, the second was not.

| Choice                                                                                                                                  | Sign-in                          | How it sends the token                                         | To know                                                 |
| --------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------- | -------------------------------------------------------------- | ------------------------------------------------------- |
| [Cloudflare MCP server portal](https://developers.cloudflare.com/cloudflare-one/access-controls/ai-controls/mcp-portals/) with a tunnel | OAuth, with your Access rules    | `auth_type` `bearer`: a bearer token, or headers that you name | Calls end after 60 s. Its logs are outside this machine |
| [OpenAI Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)                                            | Who may use the OpenAI workspace | `mcp.extra_headers`, from a file                               | For products of OpenAI only                             |

### Risks that stay

| Risk                                                                       | What limits it                                                                                                                                                                  |
| -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The words of a search reach the agent's provider, the tunnel and the store | Nothing in the gateway. Do not put personal things in a search                                                                                                                  |
| A token leaks                                                              | It gives tools that read public offers, within the limits. Remove the client                                                                                                    |
| A page of a store has orders for the agent                                 | Answers are data with a source and a status, and no tool here changes anything. What else the agent can do is not under this gateway: do not give the same agent tools that buy |
| Somebody uses up what a store allows                                       | The limits of each client, and those of each store. Yours may then wait too                                                                                                     |
| A flaw in the gateway                                                      | No watches or postal codes in this process, a database role for one table, allowed domains only, a confined service                                                             |
| A client learns that somebody asked a store for the same words             | `not_asked` may say so with a time, for 24 hours at most, and never who. Only clients that you let in can ask                                                                   |
| What the gateway saw is asked for by its id                                | It tells that this gateway saw an offer. Leave the database out if that matters                                                                                                 |

### Going back

1. Stop the tunnel, or turn off the server in the portal. Nothing from outside arrives any more.
2. Stop `gateway remote`, or set `enable = false` and rebuild. The other gateway and its watches are not touched.
3. Remove the clients, and delete the files with their tokens.
4. `DROP OWNED BY ocg_remote; DROP ROLE ocg_remote;` takes the database role away.

## ChatGPT

[Custom MCP servers](https://help.openai.com/en/articles/12584461) are described for Business, Enterprise and Edu on the web. The page does not name Plus, so whether a Plus account has them is **not known**: look for the option to add a custom server in the settings of your account. ChatGPT signs in with OAuth, or uses no sign-in, and takes no fixed token. So it cannot use this server by itself, only through something that does OAuth and adds the token, as above.

**State on 2027-01-01: one person used it from ChatGPT, through a Cloudflare portal that signs them in.** `recommend_products` found the same offers as on the machine itself. Which plan the account has was not written down.

`get_offer` and `price_history` answer 404 there, which is right: what the remote tools find is not stored. `verify_offer` reads the page of an offer again.

## Tested

| What                                                                                 | How                                                                                                                   |
| ------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| Tools, refusals, tokens, limits, log, a mistake in the file, a failure inside a tool | `internal/remote`, over HTTP with the official Go SDK. Faults put in on purpose, one at a time, each made a test fail |
| The command, and that it does not listen beyond this machine                         | `cmd/gateway/remote_test.go`                                                                                          |
| The database role reads offers and cannot read watches, alerts or deliveries         | `cmd/gateway/remote_integration_test.go`, with PostgreSQL                                                             |
| Service, other machine, other user, restart, turning it off                          | `nix/remote-test.nix`, in two virtual machines                                                                        |
| The official MCP Inspector 2.21.0, with two real stores and PostgreSQL               | By hand on 2027-01-01                                                                                                 |
| A portal in front of it, and ChatGPT as the client                                   | By hand on 2027-01-01, by the person who runs it                                                                      |
