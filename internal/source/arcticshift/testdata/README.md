# Recorded answers

Recorded from https://arctic-shift.photon-reddit.com on 2026-11-29 and replayed by the tests.

| File | Request |
| --- | --- |
| `posts_search_homestay.json` | `/api/posts/search?subreddit=VietNam&title=homestay&limit=25` |
| `comments_tree_1vuiydb.json` | `/api/comments/tree?link_id=t3_1vuiydb&limit=9999` |
| `timeout.json` | `/api/posts/search?subreddit=VietNam&query=homestay&limit=25&before=2026-10-01`, answered HTTP 422 with `x-ratelimit-reset: 16` |

Before they were committed:

- only the fields the client reads were kept;
- every username was replaced by `author1`, `author2` and so on;
- the title and text of every post or comment deleted or removed on Reddit (`removed_by_category`,
  `_meta.was_deleted_later`, `[deleted]`, `[removed]`) were replaced by "kept out of the recording", since Reddit asks
  whoever holds a copy to delete them ([ADR](../../../../docs/decisions/2026-11-29-keep-posts-while-their-topic-exists.md)).
