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
  progress, the answer's pieces among it, reaches the window as the Wails event `run`; a Topic comes with its latest
  Run's answer and the threads it cites. Besides each Entity, the graph it returns hangs each Claim on
  its Entity as a node of its own.
- `web/`: the window's front end, React 19, Vite, TypeScript, Tailwind 4 with shadcn/ui's tokens, built with pnpm into
  `web/dist` and embedded in the binary. The colours are the Figma variables (`docs/design-system.md`), the fonts the
  Figma text styles' (Be Vietnam Pro, Space Grotesk, Unbounded), the icons Phosphor's fill weight. It calls Go only
  through `web/src/data/api.ts`, over the TypeScript bindings `wails3 generate bindings` writes into
  `web/src/bindings` (committed). Screens: the first start, a new Topic, a Topic with its latest answer, graph, node
  panel and Runs menu, and Settings, in Vietnamese or English. The graph is 3d-force-graph drawn as the approved draft: a type's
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
- `internal/source/voz`: reads Voz (`voz.vn`), a XenForo forum, logged out, with goquery and the selectors of forum-dl's
  XenForo extractor. `Titles` reads the sitemap index robots.txt names and its parts, from a given part to the last, and
  gives each thread's id with the title its URL carries. `Thread` reads page 1 and, for a longer thread, its last pages,
  10 in all at most: each post's id, author, time and text, without quotes, link previews, embedded threads and the
  footers Voz's apps add. A post left with no text is skipped; the first post starts with the thread's title; a reply's
  parent is the post it quotes, or else the first post. `Gone` reads page 1 of each thread again and names those that
  answer 404 (`ErrGone`); a page 1 without the thread's first post fails the check. Requests go only to the sitemap and
  `/t/<id>/` pages, at most 4 at once, with the User-Agent `NicheGraph/<version>` and a one-minute timeout; a redirect
  is followed only on the same host, to the same sitemap or to the same or an earlier page of the same thread. A post
  is linked to the page Voz sent, a post read on an earlier page is not added again, and a thread that sends an earlier
  page than asked is read no further. A 403, 429, 5xx or a request with no answer is sent four times in all, after
  random waits of up to 1, 2 and 4 seconds. When the sitemap has fewer parts than the part asked for, `Titles` reads its
  last part.
- `internal/runtime`: reaches the model. A `Runtime` turns a prompt and a JSON schema into JSON, and Go validates the
  answer against the schema (`santhosh-tekuri/jsonschema`). Three Runtimes exist: Claude Code (`claude -p` with the
  schema, the prompt on stdin, the person's own settings, MCP servers and skills left out), Codex (`codex exec
  --output-schema`, read-only sandbox, in a temporary folder, with web search and every feature that gives the model
  a tool turned off: forum text is in the prompt, and Codex then lists no tool that reads a file, opens a page or acts
  in the person's ChatGPT apps; reasoning effort is high, since at the default the model often skipped reasoning and
  returned an empty graph) and the Gemini API (one `POST /v1beta/interactions` to
  `gemini-3.8-flash` over `net/http` with the person's key, the schema as `response_format` and `store: false`, each
  request bounded by five minutes, the answer joined from the `model_output` steps; a rate
  limit or an overload is retried after 2, 4 and 8 seconds, the daily quota is not; a key Google does not accept, 401,
  403 or 400 with `API_KEY_INVALID`, is `ErrKeyRefused`). `Answer` writes the answer to a question from threads: Claude
  Code's process starts at once and gets the prompt when the threads are read, and its text comes piece by piece
  (`--input-format stream-json --output-format stream-json --include-partial-messages`, no tools); Codex and the Gemini
  API give it whole, as JSON. The prompt shows each thread's first post and at most 8 replies, the first and the last
  4. `Plan`, `Extract` and `Answer` fill the prompts in `internal/runtime/prompts`, compiled into the binary. The plan asks for at most 10 keywords of two to five words,
  in Vietnamese, as people title Voz threads, with synonyms and both orders of a comparison, most important first. The
  extraction keeps only the entities and claims that help answer the Topic's question and writes them in its language.
- `internal/rerank`: scores texts against a question with a model running on the person's machine: llama.cpp's
  `llama-server` (b12887, CPU build, MIT) with `bge-reranker-v2-m3` in Q8_0 GGUF (Apache 2.0). Both are downloaded on
  first use into `nichegraph/models` in the user's cache folder, from URLs pinned with their size and SHA-256, and a
  file that does not match is removed; the archive is unpacked beside its final folder and moved in whole. The server
  runs as a child process on a free port of `127.0.0.1`, with no console window, from the first score until five
  minutes without one or the app's end. Builds are pinned for Windows and Linux on x86-64; elsewhere nothing is scored.
- `internal/keyring`: the person's secrets in the operating system's keyring (Windows Credential Manager, the macOS
  Keychain, the Secret Service on Linux) through `zalando/go-keyring`, under the service `nichegraph`, each call
  bounded by 60 seconds. It holds the Gemini API key (`gemini-api`); no secret goes into the SQLite file. The app
  checks a pasted key with Google (`GET /v1beta/models/gemini-3.8-flash`) before keeping it, and the window only ever
  gets its last four characters.
- `internal/nodetype`: the Entity types, one per Figma "Graph node" variant (197), each with its Phosphor icon,
  `--icon-*` colour and shadow colour, in `types.json`. The extract prompt lists the keys and the model picks one;
  the window gets each node's look from it.
- `internal/run`: drives a Run, the answer first and the graph after it. When the Topic's last check is over 48 hours
  old, it reads page 1 of the Topic's threads again and deletes those Voz answers 404 for, with what rests on them
  alone. While the model plans, it builds the title index on its first use, or adds the newest threads of the
  sitemap's last parts once the index is a day old, one Run at a time since every Topic shares the index; a Run with no
  index that cannot read the sitemap fails. It then looks up the question's own words in the index, any of them, and
  answers from the best 4 threads, taking a thread the Topic holds from the store and reading the others; the answer is
  stored with the threads it cites before the graph starts, an empty answer when no thread was found, without calling
  the model, and a failed answer fails the Run. For the graph it looks up each keyword in the index as a phrase, then as
  all its words, leaving out the threads the Topic has and those the answer read, which come first, 20 threads a keyword
  at most, and keeps them by their best rank and newest first among equals, 40 at most. It reads them 4 at a time,
  leaving out a thread that is gone or fails, and fails only when not one could be read; a thread that answers 404, when
  read or checked, also leaves the title index. It then keeps, in each thread, the replies `internal/rerank` scores
  at -8.32 or more against the question, with the thread's first post, and leaves out a thread with nothing kept;
  while the model downloads, or when it fails, every post goes on and the Run says why. It flags advertising by a phone number or words such as "inbox", "zalo";
  sends threads to the model in batches of about 2,400 tokens (characters divided by 3); and stores each batch's Posts
  with the graph taken from them in one transaction, merging an Entity of the same normalised name and type, storing a
  type that is not in `internal/nodetype` as "other", and dropping any item that names a Post outside its batch or an
  unknown Entity. Progress goes to an in-process `Hub`, which drops events for a reader that falls behind.

## Data

| Table | Holds |
| --- | --- |
| `topics` | id, title, created time, when its Posts were last read again by id |
| `settings` | the app's settings, one row per key (`runtime`, `language`) |
| `runs` | id, Topic, question, Runtime (`claude-code`, `codex`, `gemini-api`), status (`running`, `succeeded`, `failed`), error of a failed Run, start and end times, the answer and when it was written |
| `answer_sources` | the threads a Run's answer cites: its number in the answer, the Voz thread, title, link to the first post, when the first post was written |
| `searches` | each search of a Run: where it ran (`voz-index`), keyword, threads found that the Topic did not have, those of them no earlier keyword of the Run found, error |
| `authors` | user names, unique within their source (`voz`), shared by every Topic |
| `posts` | a Topic's Posts: source id (`voz:<thread>:<post>`), parent, Author, text, link, date, advertising flag |
| `entities` | name, normalised name, type (a key of `internal/nodetype`), description; one per normalised name and type in a Topic |
| `relationships` | two Entities and a description; one per pair in a Topic |
| `claims` | an Entity and a text; one per normalised text about an Entity |
| `entity_posts`, `relationship_posts`, `claim_posts` | the Posts behind each item |
| `voz_titles` | the title index, an FTS5 table: every thread the sitemap lists, its title without diacritics, its id as the rowid |
| `voz_sitemap` | one row: how many parts the sitemap had, the newest thread indexed, when the sitemap was read |

Every Post, Entity, Relationship, Claim and link records the Run that added it; deleting a Topic's latest Run undoes
it, since every `run_id` cascades, and an earlier Run cannot be deleted while a later one may rest on what it added.
An Entity also rests on the Posts of the Claims and Relationships about it. A Topic has at most one Run going (a
unique index on the running ones); `FailInterruptedRuns` marks failed a Run the program was closed on. Deleting a Topic deletes its Runs and everything they added. A Claim's count is the number of
distinct Authors behind it. Times are Unix milliseconds. What is kept of Posts, once they are stored, follows
[the ADR on keeping Posts](docs/decisions/2026-11-29-keep-posts-while-their-topic-exists.md) and, for Voz,
[the ADR on reading Voz](docs/decisions/2026-12-02-read-voz-in-place-of-reddit.md). The title index is searched with
the keywords folded (lower case, no diacritics, "đ" as "d"), first as a phrase, then as all its words, ranked by BM25.

## Checks

CI (`.github/workflows/ci.yml`) runs on pull requests and on `main`, and skips a change of documentation alone:
gofmt, `go mod tidy`, `go vet`, golangci-lint (`.golangci.yml`), the sqlc output, govulncheck, `go test` and
`go test -race`, the Wails bindings, and the front end's lint, type check and build. The tools are pinned in
`tools/ci/go.mod`. Dependabot (`.github/dependabot.yml`) updates Go modules, the front end's packages and GitHub Actions
weekly. CodeRabbit (`.coderabbit.yaml`) reviews pull requests once its GitHub App is installed.
