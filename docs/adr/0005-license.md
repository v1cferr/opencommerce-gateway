# ADR 0005: PolyForm Shield 1.0.0 with a CLA

Date: 2026-12-17. Status: Accepted. Jira: V1C-137.

## Context

The maintainer wants the code public for reach, study and contributions,
but does not want others to clone it and sell it, or offer it, as a
competing product. The bootstrap documents proposed Apache-2.0, which
allows exactly that. No release under Apache-2.0 was ever published.

## Decision

- **PolyForm Shield License 1.0.0.** Any use is allowed, including
  commercial and internal company use, except providing a product that
  competes with the software or with products the licensor builds with it.
  Free substitutes count as competing.
- **Source-available, not open source.** Public text must not call the
  project open source, because OSI open source excludes field-of-use
  restrictions.
- **CLA.** Contributors keep their copyright and grant a broad license that
  lets the maintainer relicense, including commercially. The draft
  (`CLA.md`) needs legal review, and a CLA bot is a follow-up.
- **Dependency policy.** Allowed: permissive licenses (MIT, BSD, Apache-2.0,
  ISC, PostgreSQL). Copyleft dependencies need their own ADR. The
  dependencies at the time of writing are MIT (chi, pgx, goose, multierr,
  interpolate) and BSD-3-Clause (golang.org/x).

## Alternatives considered

- **Apache-2.0** (the original proposal): permits competing products.
- **Commons Clause on top of Apache-2.0**: its "sell" wording is
  ambiguous, and n8n dropped it in 2022 for that reason.
- **Elastic License 2.0**: blocks hosted services only, so a competing
  self-hosted product stays allowed.
- **PolyForm Noncommercial**: blocks even internal company use, which
  hurts adoption more than the goal needs.
- **FSL or BSL**: they convert to open source after 2 to 4 years, which the
  maintainer rejected.
- **AGPL-3.0 with dual licensing**: stays open source, but still allows
  competitors who publish their source.

## Consequences

- Some companies and distributions will not use or package
  source-available software, and contributor volume may be lower.
- GitHub will not show a recognized license badge. The SPDX identifier is
  `PolyForm-Shield-1.0.0`.
- Not legal advice. Have a lawyer familiar with Brazilian law
  (Lei 9.609/98) review the license and the CLA before accepting external
  contributions.
