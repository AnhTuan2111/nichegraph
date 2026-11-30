# Architecture

This file states what exists, and is updated in the change that makes it true. Intended design belongs in
[docs/vision.md](docs/vision.md) and in issues.

## Program

One Go module, `github.com/AnhTuan2111/nichegraph`, built with Go 1.27.

- `cmd/nichegraph`: the desktop app on the person's machine, a Wails 3 window (WebView2 on Windows, WebKitGTK on
  Linux, which CI installs). It opens the local database, creating and migrating it when needed, marks failed the Runs
  it was closed on, and serves the front end embedded from `web/dist` (`web/embed.go`), or a placeholder page while it
  is not built. One instance runs: a second launch brings the window forward. Closing the window quits, unless a Run
  is going: then the app stays in the system tray until the Run ends. `-db` names another file; the default is
  `nichegraph/nichegraph.db` in the user's configuration directory (`%AppData%` on Windows).
- `internal/app`: what the window calls, as one Wails service: the Topics, starting a Topic from its first question,
  asking another question, deleting a Topic, the graph, an Entity's Claims and Posts, a Run's searches, which agent
  CLIs are installed and whether a Gemini API key is saved, saving and deleting that key, and the settings (Runtime,
  language). Runs go in the background, one per Topic, and their
  progress reaches the window as the Wails event `run`. Besides each Entity, the graph it returns hangs each Claim on
  its Entity as a node of its own.
- `web/`: the window's front end, React 19, Vite, TypeScript, Tailwind 4 with shadcn/ui's tokens, built with pnpm into
  `web/dist` and embedded in the binary. The colours are the Figma variables (`docs/design-system.md`), the fonts the
  Figma text styles' (Be Vietnam Pro, Space Grotesk, Unbounded), the icons Phosphor's fill weight. It calls Go only
  through `web/src/data/api.ts`, over the TypeScript bindings `wails3 generate bindings` writes into
  `web/src/bindings` (committed). Screens: the first start, a new Topic, a Topic with its graph, node panel and Runs
  menu, and Settings, in Vietnamese or English. The graph is 3d-force-graph drawn as the approved draft: a type's
  Phosphor icon in an `--icon-*` colour with a black outline and a hard shadow, as `internal/nodetype` gives them,
  each type named in the interface's language (`web/src/graph/type-labels.ts`), the selection ringed, the rest
  dimmed. Claims are left out of the graph's data except around the selected Entity, or all of them when the "Ý kiến"
  chip is on, as 3d-force-graph's expandable-nodes example prunes collapsed nodes; six of them are labelled. A collide
  force and a weak pull to the centre keep nodes apart and unlinked ones near, and the first view frames the linked
  nodes.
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
  `Gone` reads posts and comments again by id (`/api/posts/ids`, `/api/comments/ids`, 500 a request) and names those
  now deleted or removed.
- `internal/runtime`: reaches the model. A `Runtime` turns a prompt and a JSON schema into JSON, and Go validates the
  answer against the schema (`santhosh-tekuri/jsonschema`). Three Runtimes exist: Claude Code (`claude -p` with the
  schema, the prompt on stdin, the person's own settings, MCP servers and skills left out), Codex (`codex exec
  --output-schema`, read-only sandbox, in a temporary folder, with web search and every feature that gives the model
  a tool turned off: Reddit text is in the prompt, and Codex then lists no tool that reads a file, opens a page or acts
  in the person's ChatGPT apps; reasoning effort is high, since at the default the model often skipped reasoning and
  returned an empty graph) and the Gemini API (one `POST /v1beta/interactions` to
  `gemini-3.8-flash` over `net/http` with the person's key, the schema as `response_format` and `store: false`, each
  request bounded by five minutes, the answer joined from the `model_output` steps; a rate
  limit or an overload is retried after 2, 4 and 8 seconds, the daily quota is not; a key Google does not accept, 401,
  403 or 400 with `API_KEY_INVALID`, is `ErrKeyRefused`). `Plan` and `Extract` fill the prompts in
  `internal/runtime/prompts`, compiled into the binary. The plan asks for at most 5 subreddits, not the very large
  ones, and at most 10 short keywords, most important first.
- `internal/keyring`: the person's secrets in the operating system's keyring (Windows Credential Manager, the macOS
  Keychain, the Secret Service on Linux) through `zalando/go-keyring`, under the service `nichegraph`, each call
  bounded by 60 seconds. It holds the Gemini API key (`gemini-api`); no secret goes into the SQLite file. The app
  checks a pasted key with Google (`GET /v1beta/models/gemini-3.8-flash`) before keeping it, and the window only ever
  gets its last four characters.
- `internal/nodetype`: the Entity types, one per Figma "Graph node" variant (197), each with its Phosphor icon,
  `--icon-*` colour and shadow colour, in `types.json`. The extract prompt lists the keys and the model picks one;
  the window gets each node's look from it.
- `internal/run`: drives a Run. It reads the Topic's Posts again by id when the last check is over 48 hours old and
  deletes those gone from Reddit with what rests on them alone; asks the model for a plan; searches keyword by keyword,
  each in every subreddit, one request at a time, at most 20 searches, stopping after 10 in a row that found no new
  Post; skips a failed search and fails the Run only when every search failed; reads the comment trees of at most 100
  new Posts; flags advertising by a phone number or words such as "inbox", "zalo"; sends threads to the model in
  batches of about 2,400 tokens (characters divided by 3); and stores each batch's Posts with the graph taken from
  them in one transaction, merging an Entity of the same normalised name and type, storing a type that is not in
  `internal/nodetype` as "other", and dropping any item that names a
  Post outside its batch or an unknown Entity. Progress goes to an in-process `Hub`, which drops events for a reader
  that falls behind.

## Data

| Table | Holds |
| --- | --- |
| `topics` | id, title, created time, when its Posts were last read again by id |
| `settings` | the app's settings, one row per key (`runtime`, `language`) |
| `runs` | id, Topic, question, Runtime (`claude-code`, `codex`, `gemini-api`), status (`running`, `succeeded`, `failed`), error of a failed Run, start and end times |
| `searches` | each search of a Run: subreddit, keyword, Posts found, new Posts, error |
| `authors` | Reddit user names, shared by every Topic |
| `posts` | a Topic's posts and comments: Reddit id, parent, Author, text, link, date, advertising flag |
| `entities` | name, normalised name, type (a key of `internal/nodetype`), description; one per normalised name and type in a Topic |
| `relationships` | two Entities and a description; one per pair in a Topic |
| `claims` | an Entity and a text; one per normalised text about an Entity |
| `entity_posts`, `relationship_posts`, `claim_posts` | the Posts behind each item |

Every Post, Entity, Relationship, Claim and link records the Run that added it; deleting a Topic's latest Run undoes
it, since every `run_id` cascades, and an earlier Run cannot be deleted while a later one may rest on what it added.
An Entity also rests on the Posts of the Claims and Relationships about it. A Topic has at most one Run going (a
unique index on the running ones); `FailInterruptedRuns` marks failed a Run the program was closed on. Deleting a Topic deletes its Runs and everything they added. A Claim's count is the number of
distinct Authors behind it. Times are Unix milliseconds. What is kept of Posts, once they are stored, follows
[the ADR on keeping Posts](docs/decisions/2026-11-29-keep-posts-while-their-topic-exists.md).

## Checks

CI (`.github/workflows/ci.yml`) runs on pull requests and on `main`, and skips a change of documentation alone:
gofmt, `go mod tidy`, `go vet`, golangci-lint (`.golangci.yml`), the sqlc output, govulncheck, `go test` and
`go test -race`, the Wails bindings, and the front end's lint, type check and build. The tools are pinned in
`tools/ci/go.mod`. Dependabot (`.github/dependabot.yml`) updates Go modules, the front end's packages and GitHub Actions
weekly. CodeRabbit (`.coderabbit.yaml`) reviews pull requests once its GitHub App is installed.
