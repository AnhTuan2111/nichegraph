# Vision

This file states intent, not fact. What exists is in [ARCHITECTURE.md](../ARCHITECTURE.md).

## The problem

Practical questions, such as which bus to take, which homestay is cheap and liked, or which shop overcharges, are
answered best by ordinary people in small places: Threads replies, Facebook groups, TikTok comments, Reddit. A web
search returns booking sites and paid articles instead, and the small places need a login, scrolling and time to read.
On 18 November 2026 a search for a homestay in Tam Đảo showed both: the search engine returned listings and
promotional posts, and Threads search asked for a login before showing anything
([research](research/2026-11-18-existing-tools.md)).

## The outcome

A person types one question and gets back, from several of those places at once:

- what people said, grouped by point, with how many people said each point;
- a link and a date for every post the answer rests on;
- a mark on posts that look like advertising (a phone number, "inbox me").

Answers are opinions, not verified facts. People disagree, and the tool shows the disagreement instead of hiding it.

Once searching works well, the collected posts may also be shown as a graph: who said what about which place
(owner, 2026-11-18).

## Principles

- Vietnamese questions first; no tool found so far covers them
  ([research](research/2026-11-18-existing-tools.md)). The language of the sources follows the question: a question
  about something only Vietnamese people discuss is searched in Vietnamese, any other question in every language that
  has useful posts, English included (owner, 2026-11-28).
- Free and open source. It runs on the user's own machine with the user's own accounts and keys; there is no hosted
  service to pay for.
- Every claim in an answer links to its post.

## Direction agreed with the owner

Agreed in conversation on 18 November 2026, before any research or code. Each point becomes an ADR once its
implementation starts, and may change if research shows it is wrong.

- **Shape: a CLI and a skill.** A Go command line program fetches posts and prints them as JSON (author, text, link,
  date, comments). A skill teaches an agent (Claude Code, Codex) the method: which Vietnamese phrasings to search,
  which sources, how to group points, count people and mark advertising. The agent is the model, paid by the user's
  own subscription. Learned from hypomnema's
  [CLI and skill](https://github.com/kl3inIT/hypomnema/blob/main/docs/decisions/2026-11-09-coordinator-cli-and-skill.md)
  and [one tool for every agent](https://github.com/kl3inIT/hypomnema/blob/main/docs/decisions/2026-11-15-one-tool-for-every-agent.md)
  decisions: a tool is code the agent calls, a skill is a document on method. A web page may come later and reuse the
  same fetching code.
- **Reading sources: a browser, not official APIs.** The CLI drives a browser profile the user has logged in to,
  because Threads search shows nothing without an account. It therefore runs on the user's machine.
- **Video sources, in tiers.** The first version reads a video's description, comments and existing captions.
  Speech to text and text on screen come later as options, because they need `ffmpeg` and Whisper installed.

Agreed on 23 November 2026, changing the shape above:

- **A web app on top of the CLI and the skill.** The question is typed in the web app. The core stays a CLI, tools and
  a skill: tools do the fixed work (driving the browser, fetching posts, filtering comments) without a model, and a
  model only groups and analyses what was fetched. The model is reached through an agent, an API key or the
  subscription already logged in on the machine (owner, 2026-11-23).
- **A desktop app first; the website is a trial.** The app is installed on the person's machine, keeps every topic
  in a file there and calls Claude Code or Codex on the person's own subscription, in a window of its own rather than
  a browser tab on `127.0.0.1`. A trial on nichegraph.com may come later: it runs in the browser tab, keeps nothing
  once the browser forgets it, and calls the model with a key the person enters. Signing in and backing up to the hub
  are for the installed app ([#6](https://github.com/AnhTuan2111/nichegraph/issues/6); owner, 2026-11-29).
- **One topic, one growing graph.** Each topic has its own graph. Later research on the same topic adds to it, or
  edits and removes from it, instead of starting over (owner, 2026-11-23).
- **The graph follows [3d-force-graph](https://github.com/vasturiano/3d-force-graph) alone.** bl00d.money was the first
  reference for showing results as a graph (owner, 2026-11-23); it is no longer a reference for colours or components
  (owner, 2026-11-27).
- **One graph, no view switcher.** Clicking a node flies the camera to it, as in 3d-force-graph's `click-to-focus`
  example; grouping by type is done with the filters beside the graph (owner, 2026-11-27).
- **Icons follow the topic.** Entity types differ from topic to topic, as GraphRAG's `entity_types` setting does
  (default `organization`, `person`, `geo`, `event`). Claims, claims backed only by advertising, and places keep fixed
  icons: a speech bubble, a megaphone and a map pin. Every other type gets an icon when the model creates it: the model
  picks a name from [Phosphor](https://github.com/phosphor-icons/core) (MIT, an icon library shadcn/ui supports), and a
  type whose name is not in Phosphor falls back to a grey hexagon. Every icon, fixed or picked, is Phosphor's `fill`
  weight, so each type is a solid silhouette of its own; Lucide was tried first and dropped because its icons are
  outlines only (owner, 2026-11-27). Icon colours are free, as long as they suit the topic: each topic takes a palette
  of four colours from the Figma variable collection "Icon palette", picked to match what the icon shows (a gold trophy,
  an orange flame). An icon in a warm colour casts a blue shadow and one in a cool colour a red shadow. Each topic has
  at least ten to twenty icons (owner, 2026-11-29).
- **Vietnamese interface first, English later.** Every label is in Vietnamese, with a button to switch language once the
  English version exists (owner, 2026-11-27).
- **Red, white, blue and black,** after the colours of Spider-Man: Across the Spider-Verse (owner, 2026-11-27). Components
  and tokens are learned from shadcn/ui and the kits in [the UI kits research](research/2026-11-27-ui-kits.md).
- **Sources in order:** Voz first; Reddit again once a way to read it is found, then Facebook; video platforms
  (TikTok, YouTube) after those (owner, 2026-11-23 and 2026-12-02).
- **Voz is read from its own pages, and its threads are found from its sitemap and through DuckDuckGo** (owner,
  2026-12-02; [research](research/2026-12-02-reading-voz.md)). Reddit was read first through
  [Arctic Shift](https://github.com/ArthurHeitmann/arctic_shift) (owner, 2026-11-28), until two Runs of 36 and 52
  minutes spent most of their time waiting on its searches; the owner then dropped it, and time comes first
  ([research](research/2026-12-02-a-first-answer-in-seconds.md),
  [#48](https://github.com/AnhTuan2111/nichegraph/issues/48)). Until Reddit is read again, it gives only what
  DuckDuckGo shows of a thread.
- **A 3D graph drawn with [3d-force-graph](https://github.com/vasturiano/3d-force-graph).** Chosen over 2D by the
  owner; the library's `graphData()` adds nodes to a running graph, which fits a topic that grows
  ([research](research/2026-11-23-graph-ui-references.md)) (owner, 2026-11-23).
- **Interface drafts in Figma, through [Figwright](https://github.com/awdr74100/figwright).** Motion and the 3D graph,
  which Figma cannot show, are drafted as HTML instead (owner, 2026-11-23).
- **The words for the parts of the system** are in the [glossary](glossary.md) (owner, 2026-11-27).

Agreed on 28 November 2026, adding to the shape above:

- **Signing in is optional, data stays on each person's machine.** The app researches topics without an account;
  signing in is needed only to add friends and share topics (owner, 2026-11-29). Anyone can sign in, research their
  own topics, share a topic with others and add friends to see their topics. Fetched posts and graphs are kept on the person's own
  machine, as Zalo keeps messages on the device, so that hosting costs little; a hosted server keeps only accounts,
  their sign-in data and what is needed to share. The core stays open source, so anyone can run all of it on their
  own machine or server and keep their own data (owner, 2026-11-28).
- **On a computer and on a phone,** each keeping its own data, as Zalo keeps messages on both (owner, 2026-11-28).
- **A shared topic is an encrypted snapshot,** as Excalidraw's share links are (`exportToBackend`,
  `excalidraw-app/data/index.ts`): the person's machine encrypts the topic's graph and uploads it, the hosted server
  keeps bytes it cannot read, and the key travels in the link's `#` part, which browsers never send to a server. A
  friend sees the last snapshot even while the owner's machine is off, so a new snapshot goes up after each Run
  ([research](research/2026-11-28-local-first-sharing.md)) (owner, 2026-11-28).
- **Go drives a Run.** The program runs the steps in order (plan, fetch, flag advertising, extract the graph, merge
  it) and calls the model only to plan and to extract, each call taking text and returning JSON, as GraphRAG's indexing
  pipeline calls its model. An agent does not choose the steps (owner, 2026-11-28).
- **Three Runtimes:** Claude Code (`claude -p`) and Codex (`codex exec`) on the person's subscription, and Gemini
  through a Google AI Studio API key. Gemini is not reached through the Antigravity CLI, because Antigravity's
  [FAQ](https://antigravity.google/docs/faq/) does not support wrapping `agy` in another application on consumer
  plans (owner, 2026-11-28).
- **The model is reached as before** through the Runtime; a self-hosted model may replace it later, since NicheGraph
  only summarises and analyses, with no question answering (owner, 2026-11-28).

Agreed on 29 November 2026, for the hosted part ([research](research/2026-11-29-hub.md)):

- **Accounts are kept by [Keycloak](https://github.com/keycloak/keycloak),** which runs as several instances and is
  fully open source (Apache-2.0); PocketBase was dropped because its single SQLite file cannot be shared by a second
  instance, and Ory Kratos because its README sends business-critical use to a paid licence (owner, 2026-11-29).
- **The program on the person's machine signs in through the browser and gets the answer back on `127.0.0.1`,** the
  loopback redirect with PKCE that `gh auth login` also uses (`internal/authflow/flow.go`); the person pastes no code
  (owner, 2026-11-29).
- **A topic shared with friends follows any-sync's access list:** the topic has its own key, that key is encrypted for
  each friend with the friend's public key, and removing a friend changes the key
  (`commonspace/object/acl/aclrecordproto/protos/aclrecord.proto`) (owner, 2026-11-29).

- **One person is one person, however they sign in.** The hub trusts Keycloak only; Google and other providers are
  brokered inside Keycloak, and a passkey or a password belongs to the Keycloak account. The hub maps the exact
  `(issuer, subject)` pair to its own person id and keeps everything by that id, never by email, as MemoryOS does
  (`docs/specs/identity.md`). The same email arriving through Google is linked to the existing account only after the
  person confirms and proves they own it, Keycloak's first broker login flow. A new account must verify its email
  ([research](research/2026-11-29-one-person-many-sign-ins.md)) (owner, 2026-11-29).
- **Topics live on the person's machine, with an encrypted backup on the hub.** While the person is signed in, each
  topic's snapshot is uploaded after every Run, encrypted on the machine, so the hub reads neither the questions nor
  the graphs. A snapshot holds the graph, the claims' short text and the posts' links, never a post's full text, so the
  hub keeps no post text it would have to delete. One snapshot per topic carries its history: each part of the graph
  records the Run that added it ([#7](https://github.com/AnhTuan2111/nichegraph/issues/7), Backup and history; owner,
  2026-11-29).

## Open questions

Each is decided with the owner, one at a time, and recorded in an issue.

1. Which Go library drives the browser, once a source needs one; Reddit does not
   ([research](research/2026-11-28-reddit-access.md)).
2. What a phone does: the agent CLIs (Claude Code, Codex) do not run on a phone, so a phone either runs Runs through
   an API key or shows topics carried over from the person's computer.
