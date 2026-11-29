# Sources after Reddit

Date: 30 November 2026. The owner, on 29 November 2026, asked to research the other sources. The vision orders them
Reddit, then Facebook, then video platforms (TikTok, YouTube); its problem statement also names Threads. Voz, the
largest Vietnamese forum, is added here because the vision puts Vietnamese questions first. For each source: what an
official route allows, what the platform's rules say about collecting without one, and what a request from the owner's
machine returned without logging in. Platform pages were read on 30 November 2026.

## YouTube

- **An official route that needs no review.** The YouTube Data API's `search.list` searches public videos by a query
  term `q`, up to 50 a page ([search.list](https://developers.google.com/youtube/v3/docs/search/list)), and
  `commentThreads.list` returns a video's comment threads, up to 100 a page, with their replies as an optional part
  ([commentThreads.list](https://developers.google.com/youtube/v3/docs/commentThreads/list)); that part may hold only
  some of a thread's replies, and `comments.list` with the thread's `parentId` returns all of them
  ([comments.list](https://developers.google.com/youtube/v3/docs/comments/list); CodeRabbit on #28). "An API Client can search
  for public videos but does not need user authorization to do so" (developer policies, III.D.2).
- **Quota.** A new project gets "100 `search.list` calls ... and 10,000 units per day combined for all other endpoints";
  a comment-thread page costs 1 unit ([getting started](https://developers.google.com/youtube/v3/getting-started)).
- **Rules that shape a design** ([developer policies](https://developers.google.com/youtube/terms/developer-policies)):
  - Data may be stored "not longer than 30 calendar days", then deleted or refreshed (III.E.4.c, d).
  - "Do not aggregate API Data except ... relating to YouTube channels that are under the same content owner"; "must
    not combine API Data from the different content owners"; must not "create new or derived data or metrics" (III.E.2,
    III.E.4). A NicheGraph Claim counts the people behind it across many videos, which reads as derived data across
    content owners. Inferred, not confirmed by Google.
  - "must not ... merge or intermix results from sources other than YouTube and present them as YouTube search results"
    (III.C.5).
  - One API project per API client, and credentials not shared with third parties nor embedded "in open source
    projects" (III.D.1). The policies do not address an app where each person brings their own key.
  - Must not "scrape YouTube Applications" (III.E.6).

## Threads

- **An official keyword search, after app review.** `GET /keyword_search` on `graph.threads.com/v1.0` takes `q`, `TOP`
  or `RECENT`, dates and up to 100 results; it needs `threads_basic` and `threads_keyword_search`. "If your app has not
  been approved for the `threads_keyword_search` permission, the search is performed only on posts owned by the
  authenticated user. After approval, public posts are searchable." A user may send "a maximum of 2,200 queries within a
  rolling 24-hour period" ([keyword search](https://developers.facebook.com/documentation/threads/keyword-search)).
- **Replies.** `GET /{threads-media-id}/conversation` "returns all replies, regardless of the depth"
  ([replies](https://developers.facebook.com/documentation/threads/retrieve-and-manage-replies/replies-and-conversations)).
- **The person signs in.** Every call is made as a Threads user through Meta's login, so the app needs a Meta app,
  approved for the permission, and the person's Threads account. How approval is decided was not read.
- Without logging in, `threads.com/search?q=...` returned the page shell titled "Threads" with no posts, and
  `threads.com/robots.txt` returned the same HTML page instead of a robots file.

## Facebook

- **No route for groups.** Graph API v19.0 "Deprecated the following Groups API permissions and features:
  publish_to_groups, groups_access_member_info, Groups API", removed on 22 April 2024
  ([changelog](https://developers.facebook.com/documentation/development/graph-api/changelog/version19.0)). No current
  endpoint for reading group posts was found.
- **Meta Content Library** holds posts of Pages, groups and events and Threads posts of public profiles with 100 or more
  followers, but needs "Affiliation with an academic institution or other non-university organization", not-for-profit
  with research as its purpose, and runs in Meta's own environment
  ([Content Library](https://transparency.meta.com/researchtools/meta-content-library)).
- **Collecting without permission is forbidden.** "You will not engage in Automated Data Collection without first
  obtaining Meta's express written permission"; the definition covers "web scrapers, bots, robots, spiders, crawlers"
  ([Automated Data Collection Terms](https://www.facebook.com/legal/automated_data_collection_terms), effective
  7 October 2024).

## TikTok

- The Research API is for "Qualified researchers in the U.S., Europe, Canada, and Brazil": academic institutions there,
  some not-for-profits, "independent of commercial interests", with ethical review and a research proposal
  ([Research API](https://developers.tiktok.com/products/research-api/)).
- The Commercial Content API, also behind TikTok's approval, searches ads by keyword and commercial content by author or
  date ([getting started](https://developers.tiktok.com/docs/en/commercial-content-api-getting-started); CodeRabbit on
  #28); it does not cover ordinary videos and comments. Whether another TikTok API searches those was not read.

## Voz

- **Its rules.** The terms (version 1.1, from 5 October 2026) allow third-party applications, "kể cả ứng dụng di động",
  that connect "qua giao diện lập trình (API)", and forbid "thu thập dữ liệu trái phép" without saying what is
  authorised ([terms](https://voz.vn/help/terms/)). No public documentation of that API was found.
- **robots.txt** allows `/` and disallows `/search/`; its Cloudflare content signals are `search=yes`,
  `ai-train=no`, `use=reference`, and none for `ai-input`, which the file says "neither grants nor restricts"
  ([robots.txt](https://voz.vn/robots.txt)).
- Without logging in, a forum page (`/f/diem-bao.33/`) and its RSS feed (`/f/diem-bao.33/index.rss`) returned HTTP 200
  with posts; the site search returned HTTP 403, a Cloudflare challenge ("Just a moment...").

## Side by side

| Source | Official search of others' posts | Needs | Rules that matter |
| --- | --- | --- | --- |
| YouTube | yes, `search.list` and `commentThreads.list` | a Google API key; 100 searches a day | 30-day storage; no aggregating across content owners |
| Threads | yes, `keyword_search` | a Meta app approved for `threads_keyword_search`; the person's sign-in | 2,200 queries a day per user |
| Facebook | none for groups | Content Library: research organisations only | automated collection needs written permission |
| TikTok | Research API only | qualified researchers | not read further |
| Voz | no public search API found | | robots.txt disallows `/search/`; terms forbid unauthorised collection |
