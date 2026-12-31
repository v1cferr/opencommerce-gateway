# ADR 0006: Pinning, vulnerability and secret scanning, SBOM

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

## Decision

- **Go toolchain**: the `toolchain` directive in `go.mod` is the single
  pin. CI reads it through `setup-go`, and the dev shell runs with
  `GOTOOLCHAIN=auto`, so a security release such as Go 1.27.5 does not
  have to wait for nixpkgs. The Dockerfile's Go image must match it.
- **Pinning**: Go modules through `go.sum` (and `go mod verify` in CI and
  the image build), container images by digest, GitHub Actions by commit
  SHA, and dev tools through `flake.lock`. Dependabot proposes updates for
  all four ecosystems.
- **CI gates**: golangci-lint (including gosec), unit tests with `-race`,
  integration tests against PostgreSQL, govulncheck, gitleaks over the
  full history, and markdownlint.
- **SBOM**: syft writes an SPDX JSON SBOM of the built image as a CI
  artifact. Signing and provenance attestation come with releases
  (V1C-146).
- **Token scope**: workflows default to `contents: read`.

## Consequences

- Updates arrive as reviewable PRs instead of silent drift.
- GitGuardian already checks PRs at the account level. gitleaks in CI
  covers forks and local runs as well.
