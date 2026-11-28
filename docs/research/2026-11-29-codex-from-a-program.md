# Calling Claude Code and Codex from a program

Date: 29 November 2026. The question, from issue #4: may NicheGraph, running on the person's machine, call the agent
CLI the person is logged in to, and what does one call cost? OpenAI's terms were to be read before the Codex Runtime
was written.

## OpenAI

- The [Terms of Use](https://openai.com/policies/row-terms-of-use/) forbid to "Automatically or programmatically
  extract data or Output", to share account credentials or "make your account available to anyone else", and to
  "circumvent any rate limits or restrictions".
- The [Codex SDK](https://developers.openai.com/codex/sdk) page: "If you use Codex through Codex CLI, the IDE
  extension, or Codex cloud, you can also control it programmatically. Use the SDK when you need to: Control Codex as
  part of your CI/CD pipeline ... Build Codex into your own internal tools and workflows; Integrate Codex within your
  own application".
- The [non-interactive mode](https://developers.openai.com/codex/noninteractive) page presents `codex exec` for
  pipelines and output "you can pipe into other tools", and `--output-schema` as "useful for automated workflows that
  need stable fields".
- Read together: OpenAI documents scripting Codex on one's own login, inside one's own application. Making a login
  serve other people would break the clause on making an account available to anyone else. NicheGraph runs on the
  person's own machine with the person's own login, so it is the documented case. Inferred, not confirmed by OpenAI.

## Anthropic

Recorded in issue #1: "Claude Agent SDK, claude -p, and third-party app usage still draw from your subscription
limits" ([Anthropic, 15 June 2026](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan)).

## What one call costs

Measured on the owner's machine with the question "What is 1 + 1?" and a one-field schema:

| Call | Result |
| --- | --- |
| `claude -p --output-format json --json-schema ... --tools ""` (Claude Code 2.1.332) | `structured_output: {"answer": 2}`, `total_cost_usd` 0.26: the person's CLAUDE.md files, skills and MCP servers were loaded |
| the same with `--system-prompt`, `--strict-mcp-config`, `--disable-slash-commands`, `--setting-sources ""`, `--no-session-persistence` | the same answer, `total_cost_usd` 0.011, 1,245 input tokens |
| `codex exec --output-schema schema.json -o answer.json --skip-git-repo-check --ephemeral --ignore-user-config --ignore-rules --sandbox read-only -` (codex-cli 0.172.0) | `{"answer":2}`, 16,091 tokens; the global `~/.codex/AGENTS.md` was still read, and a shell command it asked for was refused by the read-only sandbox |
| the same with `-c project_doc_max_bytes=0` | 16,095 tokens: the setting stops project files, not the global one |

`--bare` would skip more of Claude Code's context, but it reads only `ANTHROPIC_API_KEY`, never the subscription
login (`claude --help`). Leaving out Codex's global instructions would need another `CODEX_HOME`, which means copying
the login file.

`--tools` takes several values, so a prompt written after it is read as a tool name; the prompt goes in on stdin.
