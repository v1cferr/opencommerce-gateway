# Project management

How work is planned, followed and proved in OpenCommerce Gateway. It applies
to people and to coding agents. This is the only place that defines the
process: other documents point here instead of repeating it.

To fix a typo or a small bug, you need only
[Small changes](#small-changes).

## Where each thing lives

Each fact has one home. The others link to it.

| Fact                                           | Home                                                                                   | Who writes it                    |
| ---------------------------------------------- | -------------------------------------------------------------------------------------- | -------------------------------- |
| What is to be done, and when it counts as done | [GitHub issue](https://github.com/v1cferr/opencommerce-gateway/issues)                 | Anyone                           |
| Status, priority and area                      | [GitHub Project](https://github.com/v1cferr/opencommerce-gateway/projects)             | Automation, then maintainers     |
| The change, its review and how it was verified | Pull request                                                                           | Its author                       |
| Whether the checks pass                        | GitHub Actions ([Continuous integration](CI.md))                                       | Automation                       |
| Direction and order of the larger pieces       | [Roadmap](ROADMAP.md)                                                                  | Maintainers, by pull request     |
| Why the architecture is as it is               | [Decision records](adr/README.md)                                                      | Whoever decides, by pull request |
| Whether the gateway answers well               | [CommerceBench-BR](research/COMMERCEBENCH-BR.md)                                       | Whoever runs it                  |
| What was delivered to users                    | [GitHub releases](https://github.com/v1cferr/opencommerce-gateway/releases) (none yet) | Maintainers                      |
| Strategy, epics and private notes              | The maintainer's private Jira                                                          | Maintainers and their agents     |

Keys such as `V1C-142` in branches, commits and documents belong to that
Jira. They are never needed to take part, and no public text depends on
what is behind them.

## Take part

- **Find something to do:** the Project's *Good First Issues* view, or the
  label [good first issue](https://github.com/v1cferr/opencommerce-gateway/labels/good%20first%20issue).
  *Ready* means that nothing is in the way.
- **Take it:** comment on the issue. A maintainer assigns it to you.
- **Propose something:** open a
  [proposal](https://github.com/v1cferr/opencommerce-gateway/issues/new/choose).
  Questions and discussion happen in issues.
- **Deliver it:** follow [Contributing](../CONTRIBUTING.md). You need no
  access to the Project or to Jira: maintainers keep both.

### Small changes

Open a pull request directly, without an issue, and write
`No issue: <reason>` in it, such as `No issue: typo`.

## The life of a task

| Step   | What happens                                                                                                                      | Status      |
| ------ | --------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| Plan   | One issue with the goal, acceptance criteria and what it waits for                                                                | Backlog     |
| Accept | The criteria are clear and nothing is in the way                                                                                  | Ready       |
| Start  | The issue has an assignee and a branch. A draft pull request shows early work                                                     | In Progress |
| Review | The pull request is ready: exact checks, results and limits are written in it                                                     | In Review   |
| Merge  | `ci-ok` passed on a branch up to date with `main`. Afterwards, CI on `main` is checked, and the issue says which criteria are met | Unchanged   |
| Done   | The [definition of done](#definition-of-done) is met. The issue is closed                                                         | Done        |

*Blocked* replaces any status while the task cannot advance. The issue says
what it waits for, and from whom.

**Merging is not finishing.** A pull request says `Closes #12` only if, once
merged, every criterion of the issue is met. Otherwise it says `Refs #12`,
and the issue stays open, with what is missing.

One delivery is one item in the Project: the issue. Its pull requests are
linked to it and are not added. A pull request without an issue may be an
item of its own.

### Status in Jira

Jira has three statuses. Maintainers keep them like this:

| Project                           | Jira        |
| --------------------------------- | ----------- |
| Backlog, Ready                    | To Do       |
| In Progress, In Review, Blocked   | In Progress |
| Done, and every criterion of Jira | Done        |

A Jira task can cover several issues, and is done only after all of them.

## What "it works" means

These are different claims. Say which one is true, and link the evidence.
Only those that matter to the task are needed.

| Claim                  | Evidence                                                          |
| ---------------------- | ----------------------------------------------------------------- |
| Implemented            | The commits                                                       |
| Builds                 | The `image` job, or the build command and its output              |
| Tested                 | The tests, and the run that passed                                |
| Reviewed               | The review, and who did it. A review by an agent is said to be so |
| Merged                 | The pull request, and CI on `main` after it                       |
| Validated on real data | Date, source, number of requests and the limits of the sample     |
| Validated by a person  | Who judged and how, without private data                          |
| Released               | The release that has it                                           |

## Definition of done

What applies to the task is true, and can be checked from its issue:

- [ ] Every acceptance criterion is met, with its evidence.
- [ ] Tests cover the change and pass, and `ci-ok` passed.
- [ ] It was reviewed, when it changes behavior, contracts or security.
- [ ] Documentation, contracts and decision records say what is true now.
- [ ] No known regression gets in the way of using it.
- [ ] Known limits are written down.
- [ ] Security and [privacy](#what-never-becomes-public) were checked in the
      diff.
- [ ] The issue and the Project are up to date. So is Jira, for maintainers.

A criterion that turned out to be wrong is changed in the issue, with the
reason. It is never quietly dropped.

## When to write an update

Update when somebody following the work would want to know: work started, a
status changed, a pull request opened or merged, a test result that means
something, a blocker, an architectural decision, a relevant fix, or a
criterion met. Not for each command, test or commit.

Updating twice must change nothing the second time:

1. **Search before creating,** closed issues included. Same goal, same
   issue.
2. **Edit before adding.** The description has the current state of the
   criteria. Progress goes in one comment that starts with
   `**Status**` and is edited, in the issue and in Jira alike. A new comment
   is for something that people should be notified of, such as a question, a
   blocker or a result.
3. **Read before writing.** If the status is already right, leave it.
4. **Link instead of copying.** Jira gets the link to the evidence and what
   it means for the plan.

## Automation

| What happens                                   | How                                                                       |
| ---------------------------------------------- | ------------------------------------------------------------------------- |
| A new issue enters the Project as *Backlog*    | Built-in workflows of GitHub Projects                                     |
| A closed issue becomes *Done*                  | Built-in workflow                                                         |
| An issue closes when its pull request merges   | `Closes #12` in the pull request                                          |
| A pull request says which issue it belongs to  | `.github/workflows/pull-request.yml`, without secrets or checked-out code |
| Jira shows branches, commits and pull requests | The official GitHub app for Jira, from the key in their names             |

The switches that are not in Git, and whether they are on, are in
[Project setup](PROJECT-SETUP.md).

**No loops.** Information flows one way: GitHub tells Jira what happened to
the code. Nothing in Jira writes to GitHub by itself, and nothing in GitHub
moves a Jira task: a merge is not proof that the criteria are met. So no
Smart Commit commands (`#done`, `#comment`) in commit messages.

**No service of our own.** A token that can write to a user's Project would
have to be stored as a secret, for what built-in workflows and the person or
agent doing the work already cover. Reconsider if statuses are often wrong.

Workflows get the least permission that works. Those started by a pull
request from a fork never receive secrets and never run its code with
privileges, so `pull_request_target` is not used.

## What never becomes public

Not in issues, pull requests, the Project, commits, logs or fixtures:

- text from the private Jira, or from private conversations;
- personal or financial data, and residential CEPs;
- credentials and tokens;
- kept pages of stores and raw benchmark data;
- vulnerabilities that were not disclosed. They follow
  [Security](../SECURITY.md).

A private need becomes a public issue by stating the general requirement:
"a shopping list for one household", not whose. Read it once more as a
stranger before publishing, because deleting does not undo it.

## For maintainers and their agents

- At the start of a session, compare the issues you will touch with the
  Project and Jira, and correct what you can prove.
- Create the issue before the work, unless it is a
  [small change](#small-changes).
- After each merge, go through the *Merge* step above before starting
  something else.
- Never mark as done what waits for a person, a credential or a real check.
- Accepting a decision record, merging, releasing, spending and closing a
  Jira epic are the maintainer's decisions. Merging this document grants
  none of them.
- If a tool or permission is missing, say exactly what was not updated,
  in the issue or in [Project setup](PROJECT-SETUP.md), and go on with the
  rest.
