# Read Voz in place of Reddit

- Status: accepted by the owner on 2026-12-02, built in issue #49 (design in #48). Supersedes decisions 2 and 4 of
  [Keep Posts while their Topic exists](2026-11-29-keep-posts-while-their-topic-exists.md); its decisions 1, 3 and 5
  stand, for Voz Posts as they did for Reddit's.
- Date: 2026-12-02
- Decision owner: the owner (AnhTuan2111)

## Context

Two Runs on Reddit took 36 and 52 minutes, and Arctic Shift's searches took 2,007 of their 2,152 seconds and 2,939
of their 3,096 seconds, with 8 of 18 and 13 of 20 searches refused
([research](../research/2026-12-02-a-first-answer-in-seconds.md)). On 2026-12-02 the owner chose Voz, a Vietnamese
forum that runs XenForo, as the source, then dropped Arctic Shift entirely: "tối ưu thời gian là quan trọng nhất"
([#48](https://github.com/AnhTuan2111/nichegraph/issues/48)). Reading Reddit is left for later.

The ADR on keeping Posts was written for Reddit read through Arctic Shift. Its decision 2 names Reddit's marks for
deleted and removed content, and its decision 4 reads Posts again by id through Arctic Shift. Neither has a meaning
on Voz.

What Voz offers and asks, as read on 2026-12-02 ([research](../research/2026-12-02-reading-voz.md#rules)):

- Thread pages open to a reader who is not logged in. A thread that was deleted, or that such a reader may not see,
  answers 404, and the sitemap leaves it out.
- robots.txt allows `/` to every agent and disallows `/search/`, `/whats-new/`, `/p/`, `/t/*/post-` and others, so a
  single post cannot be looked up by its id. It names the sitemap: 17 parts listing 826,553 threads.
- robots.txt signals `search=yes,ai-train=no,use=reference` to every agent, with no `ai-input` signal, which the file
  says "neither grants nor restricts". It disallows AI crawlers by name everywhere: ClaudeBot, anthropic-ai, GPTBot,
  CCBot, Google-Extended and others.
- Voz's terms (version 1.1, 5 October 2026) allow third-party applications that connect through an API, and forbid
  unauthorised data collection without saying what is authorised.

## Decision

1. **Voz is the Source.** A Run finds threads in a title index built from Voz's sitemap and reads them from Voz's
   pages; Arctic Shift and its package go. The Reddit Posts stored by earlier Runs can no longer be checked again,
   so migration `00006` deletes them, with every item that rested on them alone.
2. **What is kept.** For each Post a Topic uses, the columns decision 1 of the earlier ADR lists: its id
   (`voz:<thread>:<post>`), its parent (the post it quotes, or else the thread's first post), author, text, link,
   date and the advertising flag. A thread's first post keeps the thread's title before its text. Quotes, link
   previews, embedded threads, images and the footers Voz's apps add are not kept. The title index keeps, for every
   thread the sitemap lists, its id and the title its URL carries, without diacritics; one index serves every Topic,
   and a Run refreshes it when it is more than a day old.
3. **Nothing gone is stored.** A thread that answers 404 when a Run reads it or checks it again is left out, and its
   title leaves the title index; a post left with no text is left out too.
4. **Checking again.** When a Run of a Topic starts, and when the Topic is opened, once its last check is more than 48
   hours old, page 1 of each thread the Topic holds Posts of is read again. A thread that answers 404 is deleted with
   its Posts, and with every Entity, Relationship and Claim left with no Post behind it. A check that fails for any
   other reason, a page without the thread's first post included, leaves the last check time unchanged. The 48 hours
   are the earlier ADR's; Voz names no period.
5. **Requests.** Only paths robots.txt allows to every agent: the sitemap, `/t/<id>/` and `/t/<id>/page-<n>`, and
   a redirect only on the same host, to the same sitemap or to the same or an earlier page of the same thread, as Voz
   moves `/t/<id>/` to `/t/<slug>.<id>/` and a page past the last to the last. At most 4 requests at once. A request
   Voz refuses (403, 429) or fails (5xx, or no answer) is sent four times in all, with a random wait of up to 1, 2 and
   4 seconds before the retries. The User-Agent is `NicheGraph/<version>`. A Run reads at most 40 threads, and at most
   10 pages of each: page 1 and the last ones.
6. **No training.** NicheGraph does not use Voz posts to train or tune a model, following `ai-train=no`. The
   posts are sent to the model of the Runtime the person chose, to extract the graph; whether that model's provider
   trains on them depends on the person's settings with it (Consequences).

## Alternatives considered

| Option | Learned from | Why not chosen |
| --- | --- | --- |
| Keep reading Reddit through Arctic Shift | the ADR on keeping Posts | its searches took most of a Run and were often refused ([research](../research/2026-12-02-a-first-answer-in-seconds.md)); the owner dropped it on 2026-12-02 |
| Check each stored Post by its id, as decision 4 did | Arctic Shift's `/api/posts/ids` | Voz has no lookup by post id that robots.txt allows (`/p/`, `/t/*/post-`) |
| Read every stored page again, to find posts deleted inside threads that still exist | forum-dl, which reads a thread page by page | up to 10 pages for each of up to 40 threads a Run, every 48 hours, against one page a thread |
| Keep the title index in a file of its own, `voz-index.db` | #48, item 8 | SQL belongs to `internal/store` and schema changes are migrations ([conventions](../conventions.md)); changed in #49 |

## Consequences

- The first Run downloads the sitemap, 30.6 MB with gzip (11 seconds on 2026-12-02), and the index adds about 89 MB
  to the SQLite file (#48).
- The sitemap lagged about 209 threads behind Voz on 2026-12-02, and the index is refreshed once a day, so a thread
  opened that day is found a day or so later.
- A post deleted inside a thread that still exists stays in the file until its Topic is deleted, and edits made on
  Voz after a Post was stored are not followed.
- A thread moved where a reader who is not logged in may not see it answers 404, and is deleted like a deleted one.
- Only the check when a Run starts is built (`internal/run`), as it was for Reddit; the check on opening a Topic is
  not.
- Voz posts reach the model of the Runtime the person chose. Whether that model's provider may train on them depends
  on the person's settings with that provider, which NicheGraph does not read. Not checked further.
- Migration `00006` cannot be undone: its Down migration brings back the Reddit tables empty, not the Reddit graph.
  Keeping that graph means quitting NicheGraph, from the system tray too, then copying the database file together
  with the `-wal` and `-shm` files beside it, if there are any, before this version first opens it. In WAL mode,
  changes already written can still sit in the `-wal` file, so the database file alone may lack them.
- A thread taken out of the title index after a 404 is not found again if Voz shows it later, since a refresh adds
  only threads newer than the last one it read.
