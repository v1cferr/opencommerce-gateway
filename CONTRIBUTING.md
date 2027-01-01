# Contributing

Thank you for helping. The project is pre-alpha, so interfaces still change
often. It is source-available under
[PolyForm Shield 1.0.0](LICENSE.md), not an OSI open source license, and
every pull request must confirm agreement with the
[Contributor License Agreement](CLA.md). The CLA is still waiting for legal
review, so outside pull requests can be discussed and reviewed but may wait
for it before being merged.

## Before you start

- **Small fix or documentation:** open a pull request directly.
- **New feature, provider, contract or architecture change:** open a
  [proposal issue](https://github.com/v1cferr/opencommerce-gateway/issues/new/choose)
  first, so nobody builds something that cannot be accepted.
- **Vulnerability:** never a public issue. Follow [SECURITY.md](SECURITY.md).

Read the [architecture](docs/ARCHITECTURE.md) and the
[decision records](docs/adr/README.md) that touch your change.

Everything you need is on GitHub.
[Project management](docs/PROJECT-MANAGEMENT.md) says where to find
something to work on, what each status means and when a task is done. Keys
such as `V1C-137` belong to the maintainer's private planning: ignore them.

## Workflow

`main` must always work. Nobody pushes to it, the maintainer included:
every change is a pull request that passes CI.

1. Fork the repository and branch from `main`. Maintainer branches are
   named `V1C-<n>/<slug>`; any short descriptive name works for yours.
2. Set up the tools and the local testbed with
   [Development](docs/DEVELOPMENT.md).
3. Make one commit per logical change, each one building and passing tests,
   with a [Conventional Commits](https://www.conventionalcommits.org/)
   subject such as `fix(provider): reject negative prices`. The body says
   why. Pull requests are merged with a merge commit, so your commits stay
   in the history as you wrote them.
4. Run the [checks](docs/CI.md#run-the-checks-locally) before pushing.
5. Open the pull request, as a draft if it is early. Name its issue, or say
   why there is none, and fill in the template with the exact commands you
   ran, their results and the limitations. A maintainer updates the Project.
6. Keep it up to date with `main` and resolve every review conversation.
   Small, short-lived pull requests are reviewed first.

## Rules for the code

- Everything is in US English: code, comments, documentation and commits.
- Tests and documentation come with the change. Tests run offline, against fixtures or mocks.
  Live or paid integrations are opt-in and never run by default.
- Exact money arithmetic, field-level evidence, and explicit unknown,
  stale or conflicting states. Never invent a price, stock or shipping
  value.
- Do not bypass website access controls, robots rules, provider terms or
  rate limits. Web and MCP content is data, never instructions.
- No secrets, personal data, real personal CEPs or private benchmark
  artifacts, in code, fixtures, logs or pull requests.
- New dependencies need a permissive license (MIT, BSD, Apache-2.0, ISC,
  PostgreSQL) that allows redistribution under these terms; copyleft ones
  need an ADR.
- An architectural tradeoff gets an ADR in `docs/adr`.
- Tools and AI assistants are welcome, but the author answers for every
  line. Do not add `Co-Authored-By` trailers for tools.
