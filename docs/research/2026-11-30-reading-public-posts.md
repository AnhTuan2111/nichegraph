# Reading public posts on each source

Date: 30 November 2026. Follows [Sources after Reddit](2026-11-30-sources-after-reddit.md), which covered the official
routes. The owner, on 30 November 2026: the posts are public and anyone can open them; NicheGraph helps a person
research faster and does not collect data for itself. This note looks at how mature open-source tools read each
source without an official API, what worked from the owner's machine, and what each platform's terms say, so that the
risk of each route is known. Requests were sent once, logged out, on 30 November 2026.

## YouTube

- **[yt-dlp](https://github.com/yt-dlp/yt-dlp)** (Unlicense, 211,600 stars, pushed 24 November 2026) searches with
  `ytsearchN:<query>` and reads a video's comments with `getcomments` and `max_comments`, through YouTube's own web
  endpoints, with no key and no login. From the owner's machine, yt-dlp 2026.11.23 returned five videos for
  "homestay Tam Đảo" and the comments of the first one (3 of 3), with a warning that extraction without a JavaScript
  runtime "has been deprecated" (it matters for video formats, not for search or comments).
- **[youtube-comment-downloader](https://github.com/egbertbouman/youtube-comment-downloader)** (MIT, 1,281 stars,
  pushed 15 October 2026): "Simple script for downloading Youtube comments without using the Youtube API", one video at
  a time, popular or recent first.
- **YouTube's terms** ([Terms of Service](https://www.youtube.com/t/terms)): users may not "access the Service using any
  automated means (such as robots, botnets or scrapers) except (a) in the case of public search engines, in accordance
  with YouTube's robots.txt file; or (b) with YouTube's prior written permission", nor "collect or harvest any
  information that might identify a person (for example, usernames or faces), unless permitted by that person". No login
  is involved, so there is no account to lose; the request comes from the person's own address.

## Facebook

- **[facebook-gql-scraper](https://github.com/XD-MHLOO/facebook-gql-scraper)** (MIT, 115 stars, pushed 27 November
  2026) reads Facebook's GraphQL as the web page does: profiles, posts, comments, groups (`Group.get_posts()`), and
  search over profiles, pages, posts and groups. It has an "Anonymous mode: No account required. Limited to public data
  with strict rate limits; results may be incomplete", and an "Authenticated mode" that "Requires a valid Facebook
  session cookie file".
- **[facebook-scraper](https://github.com/kevinzg/facebook-scraper)** (MIT, 3,343 stars) was last pushed on 22 June
  2024.
- From the owner's machine, a logged-out request for a public group page (`facebook.com/groups/workingmemes`) returned
  HTTP 400 with the title "Error", so a plain request is not enough. Whether a logged-out browser or the GraphQL route
  reads that group was not tried; the scraper's own README warns that anonymous results "may be incomplete"
  (CodeRabbit on #28).
- **Meta's terms**: "You will not engage in Automated Data Collection without first obtaining Meta's express written
  permission"
  ([Automated Data Collection Terms](https://www.facebook.com/legal/automated_data_collection_terms)). In authenticated
  mode the person's own Facebook account is what Meta can restrict.

## Threads

- Logged out, `threads.com/search` returned the page shell with no posts (the earlier note), and a public profile page
  (`threads.com/@zuck`) returned HTTP 200 with no post text in its HTML: posts are drawn by JavaScript, so a browser is
  needed.
- **[Threads-Scraper](https://github.com/Zeeshanahmad4/Threads-Scraper)** (licence not stated, 147 stars, pushed
  21 August 2026) uses Playwright and says it works "without login using public endpoints" on profiles, timelines and
  "keyword-based filtering". Older clients that called Threads' private API ([junhoyeo/threads-api](https://github.com/junhoyeo/threads-api),
  Danie1/threads-api) are archived since 2023.
- Searching others' posts by keyword needs a login on the web, or Meta's approval of `threads_keyword_search` through
  the official API (earlier note). Meta's automated collection terms apply to Threads too.

## TikTok

- **[TikTok-Api](https://github.com/davidteather/TikTok-Api)** (MIT, 6,773 stars, pushed 28 November 2026) drives
  Playwright with an `ms_token` "from your cookies on tiktok.com"; its README warns of `EmptyResponseException`, "TikTok
  is blocking the request and detects you're a bot". Comment-only scrapers exist (RomySaputraSihananda/tiktok-comment-scrapper,
  pushed December 2025).
- **TikTok's terms** for the rest of the world (which would cover Vietnam; inferred from the page's name) forbid to "use automated scripts to collect
  information from or otherwise interact with the Services"
  ([Terms of Service](https://www.tiktok.com/legal/page/row/terms-of-service/en)); the US terms forbid to "scrape,
  crawl, export or otherwise extract any data or content in any form, for any purpose, from the Platform using any
  automated system or software ... except as approved in writing"
  ([US terms](https://www.tiktok.com/legal/page/us/terms-of-service/en); CodeRabbit on #28).

## Voz

- Forum pages and their RSS feeds answer logged out (the earlier note). **[forum-dl](https://github.com/mikwielgus/forum-dl)**
  (MIT, pushed 1 August 2026) archives whole threads and boards of XenForo forums, which Voz runs on, into JSONL.
- What a forum page does not give is search: `voz.vn/search/` returned a Cloudflare challenge and robots.txt disallows
  it. A route through a web search engine (`site:voz.vn`) was not studied.
- Voz's terms allow third-party applications through an API and forbid "thu thập dữ liệu trái phép" without defining
  it ([terms](https://voz.vn/help/terms/)).

## Driving a browser from Go

The vision's first open question is which Go library drives a browser once a source needs one. Two are maintained:
[chromedp](https://github.com/chromedp/chromedp) (MIT, 13,388 stars, pushed 18 November 2026, "Drive Chrome from Go over
the Chrome DevTools Protocol") and [rod](https://github.com/go-rod/rod) (MIT, 7,161 stars, pushed 11 August 2026). The
Python tools above use Playwright, whose Go port is a community project,
[playwright-go](https://github.com/mxschmitt/playwright-go) (MIT, 3,549 stars, pushed 5 November 2026).

## Side by side

| Source | Works logged out today | What it needs | The platform's terms on automation | What can be lost |
| --- | --- | --- | --- | --- |
| YouTube | search and comments (yt-dlp) | nothing | forbidden without permission | nothing tied to the person; requests can be throttled |
| Facebook | partly, rate-limited (facebook-gql-scraper's anonymous mode) | a browser, or the person's session for more | written permission required | the person's Facebook account, when logged in |
| Threads | profiles in a browser; no search | the person's login for search | Meta's terms | the person's account, when logged in |
| TikTok | through a browser with a token from cookies | Playwright | forbidden ("automated scripts") | the person's account, when its token is used |
| Voz | pages and RSS; no search | a way to find threads | "unauthorised collection" undefined | nothing tied to the person |
