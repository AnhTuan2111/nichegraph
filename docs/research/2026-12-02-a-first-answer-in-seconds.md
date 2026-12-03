# A first answer in seconds

Date: 2 December 2026. The owner, on hearing that a Run takes tens of minutes: "bình thường tôi có gì thì hỏi google
hoặc claude thì mất có 5-10s là ra kết quả rất ngon r ... không thì khả năng ko có nguòi dùng thật". This note looks
at where a Run's time goes, how fast each step can be, and how an open-source answer engine stays fast. The scripts
are in `.tmp/sources` (git-ignored): `fast_answer.py` and its results `voz/fast_<question>.json`, and
`voz/ddg_reddit.json`. Every request was sent from the owner's machine, logged out.

## Where a Run's time went

The two real Runs in `.tmp/preview.db`, both with Claude Code:

| Run | Question | Whole Run | Searches finished | Searches refused | After the searches |
| --- | --- | --- | --- | --- | --- |
| 1 | Homestay nào ở Tam Đảo rẻ mà được khen? | 2,152 s | at 2,007 s | 8 of 18 | 145 s |
| 2 | nên mua xe xr150 hay là crf150 | 3,096 s | at 2,939 s | 13 of 20 | 157 s |

Searching Arctic Shift took 93% and 95% of the two Runs. Reading the comments, flagging advertising, extracting and
merging the graph took the remaining 145 and 157 seconds. The searches column is `searches.searched_at`; the table
holds no time for the later steps, so they are not split further.

## How fast each step can be

- **Arctic Shift by id.** `api/posts/ids` returned 12 posts in 1.09 s; `api/comments/tree` took 1.05 to 1.75 s, median
  1.14 s, over six threads. The same minute, a title search in r/VietNam answered HTTP 422 "Timeout. Maybe slow down
  a bit" after 0.52 s. Reading by id is fast and answers; searching is what fails.
- **DuckDuckGo `site:reddit.com`**, in an Edge window placed off the screen, read as soon as results appear: 0.9 to
  1.9 s a query over 16 queries, 2 to 16 Reddit threads each (`voz/ddg_reddit.json`). English names find good
  threads ("Ha Giang loop", Grab, XR150); Vietnamese words find little on Reddit, and "khách sạn Đà Nẵng" returned
  unrelated adult threads.
- **DuckDuckGo `site:voz.vn`**: the same speed. The earlier figure of about 6.5 s came from a script that waited a
  fixed 6.2 s on every page ([Reading Voz](2026-12-02-reading-voz.md)).
- **Voz** title index 0.1 to 1.0 s for a question's keywords; a thread page 0.3 to 1.5 s.
- **One Claude Code call** with the flags NicheGraph uses (`internal/runtime/cli.go`) and the plan prompt: 4.9 s with
  the default model (Claude Opus 5.5, 2.5 s of it in the API) and 5.8 s with `--model haiku`.

## A quick answer, measured end to end

`fast_answer.py` runs, for one question: the plan (one Claude Code call); the Voz title index; DuckDuckGo
`site:voz.vn` and `site:reddit.com` for the first two keywords; reading the best four Voz threads and four Reddit
threads, four at a time (Voz page 1, Arctic Shift by id); then one Claude Code call, streamed, asking for a short
answer in Vietnamese that uses only the threads and cites each point by thread number. The Edge window opens once,
in about 1 s.

| Question | Plan | Index | DuckDuckGo | Read 8 threads | First words | Whole answer |
| --- | --- | --- | --- | --- | --- | --- |
| Laptop nào dưới 20 triệu hợp cho sinh viên học lập trình? | 5.1 s | 1.0 s | 4.1 s | 3.2 s | at 18.4 s | at 28.2 s |
| Homestay nào ở Tam Đảo rẻ mà được khen? | 4.6 s | 0.1 s | 4.3 s | 3.7 s | at 16.1 s | at 20.4 s |
| Grab hay Be, app gọi xe nào rẻ và ổn hơn ở Sài Gòn? | 4.6 s | 0.4 s | 3.7 s | 3.5 s | at 15.8 s | at 21.5 s |
| Thủ tục sang tên xe máy khác tỉnh thế nào? | 5.0 s | 0.2 s | 3.8 s | 3.1 s | at 19.8 s | at 28.6 s |

- The laptop answer named models with prices and who said them, and noted that many replies came from shops. The
  paperwork answer listed the steps, the papers and the fees people reported, and said the threads date from 2021
  and 2023.
- On Tam Đảo and Grab or Be the answers said plainly that no thread answers the question, gave the few facts there
  were, and named the threads they left out: three Reddit threads about a perfume called Tam Dao, one about a gun
  shop.
- A second version (`fast_answer2.py`) sends the question itself to DuckDuckGo (both sites in two tabs) and to the
  Voz index (its words OR-ed, BM25), reads the eight threads at once, and starts the plan call in the background
  without waiting for it: first words at 12.5 s (laptops) and 8.4 s (Tam Đảo), whole answer at 21.1 s and 12.9 s.
  The question itself found closer threads: four Voz threads about laptops "dưới 20 triệu".
- A third version (`fast_answer3.py`) reads no Reddit thread and gives the model DuckDuckGo's Reddit results
  (title, link, snippet): first words at 9.0 s (Grab or Be) and 9.7 s (Hà Giang), whole answer at 16.0 s and 19.0 s.
- The answer prompt, given to `claude -p` once a process was already running (`--input-format stream-json`),
  streamed its first words 1.6 and 2.6 s after the prompt, against 2.8 and 3.6 s for a fresh process; Sonnet took
  4.5 s and Haiku 6.5 s to the first words.
- The four steps before the answer are sequential in the first script. The plan call alone is 4.6 to 5.1 s, and the
  answer call shows its first words 3.3 to 7.7 s after it starts.

## How an open-source answer engine stays fast

Perplexica (MIT, 38,393 stars, pushed 2026-12-01) answers in three modes
(`src/lib/agents/search/researcher/index.ts`, `actions/search/baseSearch.ts`, `actions/plan.ts`):

- **speed**: at most 2 researcher iterations and one web search call; the plan preamble is turned off; results are
  the search engine's snippets, kept when their embedding is more than 0.5 similar to the query, and no page is read.
- **balanced**: at most 6 iterations, the same snippets.
- **quality**: at most 25 iterations; the model picks at most 3 results to read in full.
- The answer is streamed as it is written.

GraphRAG separates building the graph from asking it: two commands, `index` and `query`
(`packages/graphrag/graphrag/cli/main.py`). The README warns that indexing "can be an expensive operation"; a query
reads the graph built before it.
