# Project setup

Settings of GitHub and Jira that are not in Git, for maintainers. The
process that uses them is in [Project management](PROJECT-MANAGEMENT.md);
the settings that protect `main` are in
[Continuous integration](CI.md#what-blocks-a-merge).

## Access

`gh` needs the scope `project`, which its usual sign-in does not ask for:

```sh
gh auth refresh -h github.com -s project
```

It lets `gh` change every Project of the account, so it stays on the
maintainer's machine. It is not a secret of this repository: the
`GITHUB_TOKEN` of Actions cannot reach a Project, and nothing here needs it
to.

## The Project

Name: **OpenCommerce Gateway — Public Roadmap**. Public, owned by
`v1cferr` and linked to this repository.

| Field    | Values                                                                                                                                                                   |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Status   | Backlog, Ready, In Progress, In Review, Blocked, Done                                                                                                                    |
| Priority | P0 — Critical, P1 — High, P2 — Medium, P3 — Low                                                                                                                          |
| Area     | Core, Providers, Discovery, Extraction, Inference, Monitoring, CommerceBench-BR, Grocery, Cart, MCP, REST, Infrastructure, Security, Documentation, Developer Experience |

An issue has one area, the one where most of the work is.

| View                    | Layout | Shows                                              |
| ----------------------- | ------ | -------------------------------------------------- |
| Overview                | Table  | Everything that is not done                        |
| Development Board       | Board  | By status, without the backlog                     |
| Public Roadmap          | Table  | Issues by priority                                 |
| Backlog                 | Table  | Backlog and Ready                                  |
| Providers               | Table  | Areas Providers, Discovery, Extraction and Grocery |
| Bugs                    | Table  | Label `bug`                                        |
| Good First Issues       | Table  | Label `good first issue`, open and not assigned    |
| Research and Benchmarks | Table  | Areas CommerceBench-BR and Inference               |

*Public Roadmap* is a table because a timeline needs dates, and the project
promises none.

### Built-in workflows

The API can read these switches and cannot turn them on. In the Project:
**⋯ → Workflows**.

| Workflow              | Setting                                                                 |
| --------------------- | ----------------------------------------------------------------------- |
| Auto-add to project   | This repository, filter `is:issue is:open`. GitHub Free allows one      |
| Item added to project | Status: Backlog                                                         |
| Item closed           | Status: Done                                                            |
| Pull request merged   | Status: Done. It reaches only pull requests that are items of their own |
| Item reopened         | Status: Backlog                                                         |
| Auto-close issue      | **Off.** Moving a card is not evidence                                  |

Auto-add does not bring issues that already existed.

## Jira

- The **GitHub for Atlassian** app is installed. It reads branches, commits
  and pull requests, and shows them in the task whose key they name.
- There is no automation rule from GitHub events to Jira statuses, on
  purpose: see [Automation](PROJECT-MANAGEMENT.md#automation). If one is
  added, let it stop at *In Progress*, never at *Done*.

## State

On 2027-01-01:

- [x] The issues that the Project will hold exist, with what each waits for.
- [x] Jira shows the pull requests of this repository.
- [ ] The Project, its fields, views and items. The sign-in of `gh` on the
      maintainer's machine has no `project` scope yet.
- [ ] The built-in workflows, by hand, after the Project exists.

Whoever changes one of these edits this list.
