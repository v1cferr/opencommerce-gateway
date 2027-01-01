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

## The name: a first check (2027-01-01)

The name "OpenCommerce" was in use here before anybody recorded a search for it.
This is what a short public search found. It is not legal advice, and it does
not say that the name is free to use.

| Where                                                          | Found                                                                                                                                                                                                                                    |
| -------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GitHub, repositories with the name                             | 81, and `opencommerce-gateway` is only this one. The organization [opencommerce](https://github.com/opencommerce) is of others, since 2018                                                                                               |
| [npm](https://www.npmjs.com/package/opencommerce)              | `opencommerce` is reserved by opencommerce.sh. `open-commerce` and `opencommerce-gateway` do not exist                                                                                                                                   |
| PyPI                                                           | `opencommerce`, `open-commerce` and `opencommerce-gateway` do not exist                                                                                                                                                                  |
| pkg.go.dev, crates.io                                          | Two unrelated Go modules with the word in a longer name; no crate                                                                                                                                                                        |
| Packagist, Docker Hub                                          | The vendor `opencommerce` has modules for Magento; seven images, of other projects                                                                                                                                                       |
| General search                                                 | [opencommerce.sh](https://opencommerce.sh), "the OpenRouter for commerce", for buying from stores with apps and AI agents; Mailchimp Open Commerce; OpenCommerce Group (ShopBase); Open Commerce LLC; an old shop system on SourceForge  |
| [INPI](https://busca.inpi.gov.br/pePI/), marks, in all classes | Four for "opencommerce", filed in 1996 and 1997, all extinct or shelved. No live one for "opencommerce" or "open commerce"                                                                                                               |
| [USPTO](https://tsdr.uspto.gov/), United States                | OPEN COMMERCE, registration 5912620, cancelled in May 2026. An application for OPENCOMMERCE, serial 99184166, was named by a search engine as pending and of MealMe, Inc.; the office's page refused the request, so it is not confirmed |

What it means for us:

- The word is common in this field, so it says little by itself, and somebody
  else may already have a better right to it.
- opencommerce.sh is close to what this project does, and uses the same word.
- No conflict with a live Brazilian mark was found, by exact and similar words
  only.

Not checked: the European and other offices and WIPO; marks that sound or look
alike; company names in Brazil; who owns the domains; app stores. Before a
release under this name, a person who knows trademark law should look at it,
with the license and the CLA. Changing the name is cheaper before the first
release than after.
