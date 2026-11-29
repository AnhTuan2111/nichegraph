# Architecture

This file states what exists, and is updated in the change that makes it true. Intended design belongs in
[docs/vision.md](docs/vision.md) and in issues.

## Program

One Go module, `github.com/AnhTuan2111/nichegraph`, built with Go 1.27.

- `cmd/nichegraph`: the program that runs on the person's machine. It opens the local database, creating and
  migrating it when needed, and stops. `-db` names another file; the default is `nichegraph/nichegraph.db` in the
  user's configuration directory (`%AppData%` on Windows).
- `internal/store`: the local database, one SQLite file through `modernc.org/sqlite` (pure Go, no cgo). One
  connection, WAL, `synchronous=FULL`, foreign keys on, pragmas read back after opening; a new file is created 0600
  before SQLite opens it, a folder made for it is 0700 while an existing folder keeps its permissions, and on Unix an
  existing file others can read is refused. On Windows nothing is checked: the default file lies in the user's own
  profile, which other users cannot read. Migrations in
  `internal/store/migrations` are applied on open with goose.
- `internal/store/queries` holds the SQL; `internal/store/db` is the Go that sqlc generates from it, committed.
- `internal/source/arcticshift`: reads Reddit through Arctic Shift's API. It searches the titles of one subreddit for
  one query (`/api/posts/search`, 100 posts) and reads a post's whole comment tree (`/api/comments/tree`). A rate limit
  (HTTP 429) or a timeout answer (HTTP 422, "Timeout. Maybe slow down a bit") is retried after the seconds in
  `X-RateLimit-Reset`, at most a minute, four attempts in all. Posts and comments deleted or removed on Reddit are
  left out. A tree with comments collapsed past the limit returns the comments read and an error (`ErrIncomplete`).
  Nothing calls it yet; the Run does (issue #5).
- `internal/runtime`: reaches the model. A `Runtime` turns a prompt and a JSON schema into JSON, and Go validates the
  answer against the schema (`santhosh-tekuri/jsonschema`). Two Runtimes exist: Claude Code (`claude -p` with the
  schema, the prompt on stdin, the person's own settings, MCP servers and skills left out) and Codex (`codex exec
  --output-schema`, read-only sandbox, in a temporary folder). `Plan` and `Extract` fill the prompts in
  `internal/runtime/prompts`, compiled into the binary. Nothing calls them yet; the Run does (issue #5).

## Data

| Table | Holds |
| --- | --- |
| `topics` | id, title, created time |
| `runs` | id, Topic, question, Runtime (`claude-code`, `codex`, `gemini-api`), status (`running`, `succeeded`, `failed`), error of a failed Run, start and end times |

Deleting a Topic deletes its Runs. Times are Unix milliseconds. What is kept of Posts, once they are stored, follows
[the ADR on keeping Posts](docs/decisions/2026-11-29-keep-posts-while-their-topic-exists.md).

## Checks

CI (`.github/workflows/ci.yml`) runs on pull requests and on `main`, and skips a change of documentation alone:
gofmt, `go mod tidy`, `go vet`, golangci-lint (`.golangci.yml`), the sqlc output, govulncheck, `go test` and
`go test -race`. The tools are pinned in `tools/ci/go.mod`. Dependabot (`.github/dependabot.yml`) updates Go modules
and GitHub Actions weekly. CodeRabbit (`.coderabbit.yaml`) reviews pull requests once its GitHub App is installed.
