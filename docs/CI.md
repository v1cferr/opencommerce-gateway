# Continuous integration

`main` must always build, pass its tests and start. This page describes
what enforces that. The reasons are in
[ADR 0014](adr/0014-merge-gate.md).

## What runs

`.github/workflows/ci.yml` runs on every pull request, on every commit that
reaches `main`, and weekly on `main`, because new vulnerabilities appear
without new commits.

| Job           | What it proves                                                                          |
| ------------- | --------------------------------------------------------------------------------------- |
| `lint`        | golangci-lint (with gosec) and markdownlint are clean                                   |
| `workflows`   | actionlint, shellcheck and zizmor find no error or security problem in workflows        |
| `test`        | Modules match `go.sum`; unit tests pass under the race detector; no MCP tool breaks     |
| `integration` | The same tests plus the PostgreSQL ones pass against a real database                    |
| `security`    | govulncheck finds no reachable vulnerability; gitleaks finds no secret in the history   |
| `image`       | The production image builds, starts, migrates, restarts and shuts down cleanly          |
| `nix`         | The Nix package builds, with the hash of its Go modules. Not the virtual machine test   |
| `ci-ok`       | Every job above succeeded. A failed, cancelled or skipped job fails it                  |

CodeQL runs separately, through GitHub's default setup.

## What blocks a merge

- `ci-ok` must pass, on a branch that is up to date with `main`. What was
  tested is therefore what `main` becomes.
- Review conversations must be resolved.
- No direct push, force-push or deletion of `main`, administrators
  included.
- Only merge commits. The branch is deleted after the merge.
- Actions must be pinned to a full commit SHA; GitHub refuses to run others.

To add a job, add it to `needs` in `ci-ok`. Nothing changes in the
repository settings.

## Run the checks locally

`nix develop` provides every tool. Run them in any order:

```sh
go test -race ./...
golangci-lint run --build-tags=integration ./...
govulncheck ./...
gitleaks git .
markdownlint-cli2 "**/*.md"
actionlint && shellcheck scripts/*.sh && zizmor --strict-collection .
scripts/mcp-contract.sh   # the MCP tools against origin/main
scripts/smoke.sh   # builds and boots the image in a disposable environment
nix build .#default --no-link
nix build .#checks.x86_64-linux.remote -L --no-link   # by hand: needs KVM
```

The integration tests need a database; see
[Development](DEVELOPMENT.md#tests-and-checks). `scripts/smoke.sh` needs
only Docker and creates its own project, passwords and ports, so it does not
touch your testbed.

## When CI fails

- **On a pull request:** open the failed job and reproduce it with the
  command above. Do not re-run until it passes: a flaky test is a bug, so
  fix it or open an issue.
- **On `main`:** it comes before any other work. If the fix takes more than a
  few minutes, revert the merge through a pull request and fix it calmly.
- **`security`, with no change of yours:** a new vulnerability was published.
  Update the dependency in its own pull request.

- **`nix`, "hash mismatch":** the Go modules changed, or the code imports
  more of one. Put the hash that it got in `vendorHash` of `nix/package.nix`.
  Pull requests of Dependabot need this too.

## Dependency updates

Dependabot opens weekly pull requests for Go modules, actions and images.
Releases wait 7 days before being proposed, so a compromised one has time to
be caught; security updates do not wait. They go through the same checks as
any other change. The versions of actionlint and zizmor in the workflow, and
the tools in `flake.lock`, are updated by hand.

## Releases

There is no published image yet. Releases will be built from version tags,
with an SBOM and a provenance attestation (V1C-146).
