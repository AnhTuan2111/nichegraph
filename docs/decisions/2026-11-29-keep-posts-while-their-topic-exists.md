# Keep Posts while their Topic exists

- Status: accepted by the owner on 2026-11-29; the store it governs starts with issue #2. Decisions 2 and 4 are
  superseded by [Read Voz in place of Reddit](2026-12-02-read-voz-in-place-of-reddit.md) on 2026-12-02, when Reddit
  stopped being read.
- Date: 2026-11-29
- Decision owner: the owner (AnhTuan2111)

## Context

A Run fetches Reddit posts and comments through Arctic Shift and builds a Topic's graph from them. The conventions ask
that what is kept afterwards, and for how long, be decided in an ADR before any storage is built
([conventions](../conventions.md#accounts-and-sources)). Issue #1 proposed keeping Posts in the local SQLite file while
their Topic exists and dropping those deleted on Reddit.

What the decision has to respect:

- Every claim in an answer links to its post ([vision](../vision.md#principles)).
- Topics stay on the person's machine; the hub keeps only accounts and what sharing needs
  ([vision](../vision.md), 2026-11-28 and 2026-11-29).
- Reddit's [Data API Wiki](https://support.reddithelp.com/hc/en-us/articles/16160319875092): content deleted on Reddit
  must be deleted by whoever holds a copy, and Reddit recommends deleting stored user data within 48 hours
  ([research](../research/2026-11-28-reddit-access.md#reddits-rules)).
- Arctic Shift re-reads content after 36 hours and can restore deleted text
  ([research](../research/2026-11-28-reddit-access.md#arctic-shift)). The research note names the mark
  `_meta.was_initially_deleted`; the answers read on 2026-11-29 carry `_meta.was_deleted_later` instead: of 100
  r/VietNam posts from before 2026-10-01, 22 had it, and 6 of those still had their text.
- A post removed on Reddit comes back from Arctic Shift with `removed_by_category` set and its text replaced: on
  2026-11-29 `api/posts/search?subreddit=VietNam` returned post `1y7rwy7` with `removed_by_category: "moderator"` and
  `selftext: "[removed]"`.
- Arctic Shift looks up posts and comments by id, up to 500 per request (`/api/posts/ids`, `/api/comments/ids`,
  [API README](https://github.com/ArthurHeitmann/arctic_shift/tree/master/api)).

## Decision

1. **What is kept.** For each Post a Topic uses, the columns issue #1 lists: Reddit id, parent, author, text, link,
   date and the advertising flag. Images, media and the rest of Arctic Shift's JSON are not kept.
2. **Nothing deleted is stored.** When a Run fetches a post or comment whose author or text is `[deleted]` or
   `[removed]`, whose `removed_by_category` is set, or whose `_meta.was_deleted_later` is true, it is left out.
3. **How long.** Posts stay in the local file while their Topic exists. Deleting a Topic deletes its Posts, and the
   Authors no other Topic uses.
4. **Checking again.** The Topic's stored Posts are read again by id when a Run of that Topic starts, and when the
   Topic is opened if its last check is more than 48 hours old. A Post now marked deleted or removed is deleted with its
   links to Entities, Relationships and Claims; a Claim left with no Post behind it is deleted too, since every claim
   must link to its post. A check that fails, for example when Arctic Shift times out, leaves the last check time
   unchanged, so the next opening tries again.
5. **Posts never leave the machine through this store.** What a shared snapshot carries is decided in #7.

## Alternatives considered

| Option | Learned from | Why not chosen |
| --- | --- | --- |
| Keep only the graph and each Post's link and date, drop the text after the Run | search engine APIs, which give links and snippets only ([research](../research/2026-11-28-reddit-access.md#routes)) | a later Run could no longer skip Posts already read (GraphRAG `get_delta_docs`), and a claim could not show the words it rests on |
| Keep everything Arctic Shift returns, for good | Arctic Shift, an archive that keeps deleted text | keeps the text Reddit says a holder must delete |
| Check every 48 hours on a timer, as Reddit recommends | the Data API Wiki | the program runs on the person's machine and is often closed, so a timer adds a moving part that still misses those days; checking on opening covers the moment the Posts are seen |

## Consequences

- The SQLite file grows with each Topic and shrinks when a Topic is deleted.
- A Post deleted on Reddit stays in the file until its Topic is opened or run again.
- Arctic Shift re-reads content once, after 36 hours, so a Post deleted later than that may never be marked deleted
  there, and NicheGraph will not learn of it either. Inferred from the research note, not checked.
- Each check costs one Arctic Shift request per 500 Posts.
- Edits made on Reddit after a Post was stored are not followed.
- If Arctic Shift stops, as it may when Reddit's public API access ends in March 2027 (inferred in the research note),
  checking stops with it and this ADR is revisited.
