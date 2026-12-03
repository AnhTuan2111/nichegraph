# Reading Voz

Date: 2 December 2026. The owner chose Voz as the next source after Reddit on 2 December 2026 and asked for long
research over many cases ("research lâu và thử nhiều trường hợp vào"). This note looks at how a program finds the
Voz threads that answer a question, how it reads a thread, how fast that is, what goes wrong, and what the rules
say. It follows [Reading public posts on each source](2026-11-30-reading-public-posts.md). Every request was sent
from the owner's machine, logged out, on 2 December 2026, unless a line says otherwise. The scripts, raw results and
grades are in `.tmp/sources` (git-ignored): `voz_index.py`, `voz_eval_local.py`, `voz_eval_web.py`, `voz_thread.py`,
`voz_deep.py`, `voz/questions.json`, `voz/grades_title.json`.

## The test set

- Thirty practical questions in Vietnamese: the five topics already tried on Reddit and twenty-five new ones on
  travel, vehicles, phones and laptops, local services (air conditioner repair, dentists), salaries, savings,
  housing, family and health, paperwork (passport, transferring a motorbike), food and study.
- Each question has two or three keywords written the way the planner writes them for Reddit
  (`internal/runtime/prompts/plan.md`): short phrases a person would put in a title.
- Grading was done by the assistant in the session, as the owner asked on 1 December 2026. Titles were graded for
  all thirty questions: a thread counts as useful when it asks or answers the question or a close variant. For
  fourteen questions the first page of the top five threads was read and graded on its content.

## Finding threads

### Voz's own search

`voz.vn/search/` answers with a Cloudflare challenge ("Just a moment...", HTTP 403), in a plain request and in a real
browser window. robots.txt disallows `/search/`.

### The sitemap

- robots.txt names `https://voz.vn/sitemap.xml`, an index of 17 parts with one `lastmod` (2026-12-02T05:39:28Z).
  The parts list 826,553 thread URLs, `https://voz.vn/t/<slug>.<id>/`, with ids from 1 to 1,304,330, plus forum
  pages. The slug is the title without diacritics, cut at no fixed length (median 44 characters, longest 261).
- Downloading every part took 11.0 seconds: 115.5 MB of XML, 30.6 MB on the wire with gzip.
- The newest thread on two busy forums was 1,304,539, so the sitemap lagged about 209 threads behind the live site
  that day.
- In ids 1,100,000 to 1,100,400, 84 of 400 are absent from the sitemap, and the 8 of them sampled all return 404 to
  a logged-out reader. That every missing id is a thread such a reader cannot see is inferred from those 8; the other
  76 were not checked.
- Sixteen threads sampled across the id range date the ids: id 1 was posted on 2020-03-09, id 600,003 on
  2022-08-08, id 1,000,000 on 2024-08-19 and id 1,300,000 on 2026-11-19. Voz as it is now started in March 2020.
- Voz runs XenForo 2.3 (`<html id="XF" data-xf="2.3">`), which writes the sitemap from what guests may see.
- Finding pages through a site's sitemaps is what trafilatura (Apache-2.0) does: `sitemap_search` in
  `trafilatura/sitemaps.py` reads the sitemaps that robots.txt lists, follows sitemap indexes and can skip entries by
  `lastmod`.

### A title index on the machine

- The slugs went into an SQLite FTS5 table searched with BM25. In `modernc.org/sqlite` v1.63.0, the driver
  NicheGraph uses, building it took 8.4 seconds and 89.0 MB; a query took 3 to 10 ms. `detail=column` saved 0.2 MB
  and rejected phrase queries ("phrase queries are not supported (detail!=full)").
- Each keyword was folded (lower case, no diacritics, `đ` to `d`) and searched as a phrase, then as all its words
  when the phrase found fewer than 20 threads; the ten best threads of a question were kept.

### A web search engine with `site:voz.vn`

- DuckDuckGo in a real browser window with a fresh profile answered 41 queries that day without a challenge. The
  test script waited a fixed 6.2 seconds on every page, so it took about 6.5 seconds a query; read as soon as the
  results appear, a query took 0.9 to 1.9 seconds (see
  [A first answer in seconds](2026-12-02-a-first-answer-in-seconds.md)). A plain request to `html.duckduckgo.com`
  got HTTP 202 and no results, and a headless browser got the page "Unfortunately, bots use DuckDuckGo too".
- Google showed a captcha on the first query and Bing a challenge from the second.
- Cốc Cốc returned Voz threads, but each result is a redirect (`coccoc.com/composer/goto?url=...`) with the slug cut
  short, so the thread id needs one more request per result.
- The first keyword of each question was searched with `site:voz.vn`.

### What each way found

| | Top-10 threads | Useful by title | Useful in both |
| --- | --- | --- | --- |
| Title index on the machine | 295 | 202 (68%) | 41 |
| DuckDuckGo, `site:voz.vn` | 277 | 197 (71%) | 41 |
| Either | | 358 | |

- The two ways mostly find different threads: they share 41 useful ones. Together they give 3 (Grab or Be) to 19
  (insomnia) useful threads per question.
- DuckDuckGo matches the body too. It found the thread "Tư vấn mua máy lọc không khí" (id 12109, 143 pages, from
  2020-03-26 to 2026-11-05), which the title index ranked below shorter threads with the same title.
- Where the title index went wrong:
  - Folding removes the difference between words: "phở" and "phố" are both `pho`, so "phở Hà Nội" found "Nhà phố Hà
    Nội" in the property forum; "cào cào" and "cao cao" are both `cao cao`, so it found "SSD NVMe tốc cao cao xíu".
  - Words the question uses are not in titles: `xr150` is in no slug and `crf150` in two.
  - News reposted in Điểm báo matches place names ("Đảo Bali tạm ngừng xây thêm khách sạn" for Tam Đảo).
  - A thread can be about another place than the one asked ("Niềng răng" asks about Đà Nẵng, the question about Sài
    Gòn).
- Phrasing changes what the title index finds: "chọn crf hay wr", "nên mua nhà hay thuê nhà" and "xin list các quán
  phở gà ngon ở hn" found useful threads, "be hay grab" found none while "grab hay be" found one, and "thuê nhà Sài
  Gòn" found nothing as a phrase.

## Reading a thread

- `https://voz.vn/t/<id>/` opens a thread whatever the slug: XenForo looks only at the id
  (`/t/can-tu-van-laptop-lap-trinh.919034/` opened thread 919034, a news repost). Later pages are `page-<n>`.
- About 170 thread pages were read that day. Every one answered 200 except the ids that are gone. Most took 0.3 to
  1.5 seconds; for about ten requests in a row it rose to 2 to 6 seconds, then fell back. Twenty-nine pages of one
  thread read two a second took 0.49 seconds each at the median and 0.62 at most, with no error.
- A request naming itself (`research-probe/0.1`, `Forum-dl 0.3.0`, the python-requests default) or sending no
  User-Agent got the same page as a browser. A page is about 220 KB of HTML and holds 20 posts.
- What a page holds, and the selectors, which are those of forum-dl's XenForo extractor
  (`forum_dl/extractors/xenforo.py`, MIT):
  - a post: `article.message--post`, its id in `data-content="post-<n>"`, its author in `data-author`, its time in
    `time[datetime]` of `.message-attribution-main`, its text in `.message-body .bbWrapper`;
  - the post it answers: a quote, `blockquote.bbCodeBlock--quote`, with `data-source="post: <n>"`;
  - reactions: `.reactionsBar-link`, "A, B và N người khác";
  - the forum: the breadcrumbs `ul.p-breadcrumbs`, for example "Khu vui chơi giải trí / Điểm báo";
  - the prefix: `h1 .label` ("thảo luận", "thắc mắc", "tin tức", "tìm việc", a city for sales);
  - link previews of other sites: `.bbCodeBlock--unfurl` with `data-url`.
- forum-dl reads a thread by following `a.pageNav-jump--next` page after page, retries a failed request four times
  with a random exponential wait starting at 1 second and doubling (`forum_dl/session.py`), and names itself
  `Forum-dl <version>`.
- Across 703 posts on the first pages of 70 threads: 333 (47%) quote another post, 214 (30%) have reactions, 72
  (10%) end with an app's footer ("via theNEXTvoz for iPhone", "Gửi từ ... bằng vozFApp", "Sent from ... via
  nextVOZ"), and 11 (1.6%) are images with no text.
- Threads are small or very large. The median first page held 9 posts and 18 of 70 threads had more than one page.
  Thread 12109 has 143 pages and "Hội Adventure bike" (322028) 313; the last 30 pages of 12109 cover 2025-06-30 to
  2026-11-05.

## What the threads say

- Of the 70 threads read (top five for 14 questions), 34 hold at least one reply with a specific answer, and 10 hold
  only the opening post. Laptops for students had 5 of 5; Tam Đảo homestays, Grab or Be, and phở in Hà Nội had 1 of 5
  each.
- Examples of specific answers: a hotel in Đà Nẵng at 150k a night found on Booking; renting an AB scooter in Đà Lạt
  for 100k to 120k a day through the hotel; braces for 30 million paid by the month; 8 to 10 million a month called
  fair for a fresher Java developer; dentists named by place (Bệnh viện Răng Hàm Mặt Trung ương, the faculty at Đại
  học Y Dược).
- What gets in the way:
  - shops answering in threads, with phone numbers, Shopee links and link previews of their pages;
  - answers moved to private messages ("inbox", "ib mình");
  - chat threads with a question as title ("Khó ngủ quá" is a roll call of who is awake);
  - old threads: laptop advice from 2020 to 2022 names models no longer sold;
  - profanity, common in Chuyện trò linh tinh.
- The 70 threads came from Khu vui chơi giải trí (43: Chuyện trò linh tinh 15, Điểm báo 8, Ẩm thực & Du lịch 6),
  Học tập & Sự nghiệp (10), Máy tính (7), Sản phẩm công nghệ (7) and the market, Khu thương mại (3).
- On Reddit, the same Tam Đảo question had 1 of 22 useful threads and the Đà Nẵng question 13 of 25, both graded in
  the session on whole threads; Voz was graded on top-five first pages, so only the gap is comparable.

## Rules

- **robots.txt**, read on 2 December 2026:
  - for every agent, `Content-Signal: search=yes,ai-train=no,use=reference`, with no `ai-input` signal, which the
    file says "neither grants nor restricts";
  - for every agent, `Allow: /`, and disallowed `/search/`, `/whats-new/`, `/p/`, `/u/`, `/misc/`, `/t/*/post-`,
    `/t/*/latest`, `/t/*/reply`, `/t/*/unread`, `/t/*/tags` and some others;
  - by name, AI crawlers are disallowed everywhere: ClaudeBot, anthropic-ai, GPTBot, CCBot, Google-Extended, cohere-ai,
    meta-externalagent and others;
  - `Sitemap: https://voz.vn/sitemap.xml`.
- The session sent one request to `/whats-new/posts/` in the same run that first read robots.txt that day, and a
  few to `/search/` on 30 November and 2 December to see whether search answers; every later request stayed on
  allowed paths.
- **The `use` signal.** Cloudflare's changelog of 31 August 2026 lists its values "from least to most permissive" as
  `reference` and `full`; no definition of `reference` was found
  ([changelog](https://developers.cloudflare.com/changelog/post/2026-08-31-crawl-content-use/)).
- **Voz's terms** (version 1.1, 5 October 2026) allow third-party applications, "kể cả ứng dụng di động", that
  connect "qua giao diện lập trình (API)", and forbid "thu thập dữ liệu trái phép" without saying what is authorised
  ([terms](https://voz.vn/help/terms/)).
- **`ai-train=no`** covers any model the owner trains: Voz posts are not training data.
- **DuckDuckGo's** acceptable use policy forbids to "Frame, inline link, or similarly display any portion of the
  services within another service" and to "Interfere with or disrupt the integrity or performance of the services";
  neither it nor the terms names automated queries ([acceptable use](https://duckduckgo.com/acceptable-use),
  [terms](https://duckduckgo.com/terms)).
- **A paid search API** is the route with written terms. Brave Search API replaced its free tier with a monthly
  credit of about $5 in 2026 according to secondary sources; its own pricing page was not read
  ([pricing](https://api-dashboard.search.brave.com/documentation/pricing)).

## Other Vietnamese forums with a sitemap

- Otofun: robots.txt lists `https://www.otofun.net.vn/sitemap.php`, an index of 11 parts; the first holds 12,909
  thread URLs.
- Tinhte: robots.txt names no sitemap.
- Điện tử Việt Nam: a sitemap whose first part holds no thread URL.
- phuot.vn: robots.txt behind a Cloudflare challenge (403).
- Làm cha mẹ: robots.txt gives its sitemap as a relative path, which was not followed.
- forum.gamevn.com, vn-zoom.org, diendan.hocmai.vn and webtretho: no answer from the machine (timeout or no DNS).

## Side by side

| Way to find threads | Needs | Per query | Found useful (top 10) | Weak spot | Rules |
| --- | --- | --- | --- | --- | --- |
| Voz search | | | blocked | Cloudflare | `/search/` disallowed |
| Title index from the sitemap | 30.6 MB download, 89 MB on disk | 3-10 ms | 202 of 295 | titles only, folded words collide | sitemap listed in robots.txt; `search=yes` |
| DuckDuckGo `site:voz.vn` | a browser window | 0.9-1.9 s | 197 of 277 | may start challenging | no line on automated queries |
| Cốc Cốc `site:voz.vn` | a browser window and a redirect per result | not timed | not graded | ids hidden behind redirects | not read |
| Paid search API | the person's key and money | not measured | not measured | cost | written terms |
