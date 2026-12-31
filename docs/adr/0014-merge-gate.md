# ADR 0014: One required check, up-to-date branches and an image smoke test

Date: 2026-12-31. Status: Accepted. Jira: V1C-137.

## Context

`main` must always work. CI already ran lint, unit, integration and
security jobs, but nothing required them to pass, the image was built and
never started, and quick successive merges cancelled each other's run on
`main`.

## Decision

- **One required check, `ci-ok`**, which fails unless every other job
  succeeded. Jobs can be added or renamed without touching the repository
  settings.
- **Branches must be up to date with `main`** before merging, so the tested
  content is the merged content.
- **The image is smoke-tested**: `scripts/smoke.sh` boots it through the same
  `compose.yaml` that users run, checks health and database readiness,
  restarts it on a migrated database and requires a clean shutdown.
- **Runs on `main` never cancel each other**, and a weekly run catches new
  vulnerabilities.
- **Workflows are code to be checked**: actionlint, shellcheck and zizmor,
  SHA-pinned actions enforced by the repository, and checkouts that do not
  leave the token on disk.
- **CodeQL, Dependabot security updates and private vulnerability reporting**
  are enabled in the repository settings.

## Alternatives considered

- **Merge queue**: the usual answer for busy repositories, but GitHub
  documents it for organization-owned ones. With one maintainer, up-to-date
  branches give the same guarantee. Reconsider if the project moves to an
  organization or pull requests start to wait for each other.
- **Requiring each job by name**: explicit, but every new job needs a
  settings change that is easy to forget.
- **Coverage threshold and scheduled fuzzing**: deferred. They add
  maintenance before there is evidence that they catch real bugs here.
- **Publishing an image on every merge**: rejected while the project is
  pre-alpha. Releases come from version tags (V1C-146).

## Consequences

- Every merge makes the other open pull requests out of date, and each needs
  a new run of about one to two minutes. This favors few, small pull
  requests.
- The gate depends on repository settings that are not versioned.
  [Continuous integration](../CI.md) lists them.
