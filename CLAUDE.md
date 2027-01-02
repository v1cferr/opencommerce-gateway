# Claude Code

@AGENTS.md

The shared rules are in [AGENTS.md](AGENTS.md), imported above. Only what is specific to Claude Code is here.

- Use the Claude Code subscription for software engineering. The runtime Anthropic API is separate; never accidentally route coding tasks to the experimental API account, and never use the subscription's sign-in in the runtime.
- GitHub is reached with `gh`. Reading or writing the Project needs the `project` scope, described in [Project setup](docs/PROJECT-SETUP.md). Jira is reached with the Atlassian MCP when it is connected.
- What matters to the next session goes in the repository, an issue or the Project, not only in the memory of this one.
- Subagents follow the same rules. The session that started them updates the issue, so that it is written once.
- A hook in `.claude/` stops a request to a store that said no, and the first one to a store that nobody looked at. Do what it says: do not look for another tool.
