# Local models for search

Date: 5 December 2026. Issue #57 asks for two self-hosted models: one that turns the person's question into the
keywords to search Voz with, and one that keeps only what matches. This note looks at how two open-source search
tools use such models, then measures the candidates on the questions in the owner's data. The scripts and their
outputs are in `.tmp/research57` (git-ignored). Every timing is on the owner's laptop, a Ryzen 5 7535HS (6 cores) with
an RTX 4050 Laptop GPU, with llama.cpp b12887 and ONNX Runtime 1.32.

## How others do it

- **QMD** ([tobi/qmd](https://github.com/tobi/qmd), MIT, read at `8be0c42`) is a local search engine with both
  models. A Qwen3 1.7B fine-tuned for it rewrites the query into `lex:` lines for BM25, `vec:` lines and a `hyde:`
  passage for vector search (`src/llm.ts`, `expandQueryOnContext`). The lists are fused by Reciprocal Rank Fusion,
  `score = Σ 1/(60 + rank + 1)`, with a bonus for the first ranks; Qwen3-Reranker 0.6B then scores the best 30, and
  its score is blended with the fused rank (75% fused rank for the first three, 40% from the eleventh). Models are
  GGUF files run through node-llama-cpp. The fine-tune was trained on English queries only (`finetune/README.md`).
- **Perplexica** ([ItzCrazyKns/Perplexica](https://github.com/ItzCrazyKns/Perplexica), read at `81b04e8`) lets the
  person's main model write the search queries, then embeds each result and keeps those with a cosine similarity to
  the query above 0.5, dropping near duplicates above 0.75
  (`src/lib/agents/search/researcher/actions/search/baseSearch.ts`).
- **hugot** ([knights-analytics/hugot](https://github.com/knights-analytics/hugot), Apache 2.0, read at `b0da3de`)
  runs ONNX models inside a Go program, with `featureExtraction` (embeddings) and `crossEncoder` (rerankers)
  pipelines; its pure Go backend is meant for small models, ONNX Runtime needs cgo.

## The questions

The eight distinct questions of the Runs in `.tmp/preview.db`, from "Laptop lập trình tầm 20 triệu nên mua máy nào?"
to "mua email ở đâu uy tín có 2FA" and "trang web mua mail số lượng lớn". For each, every method's first 10 thread
titles were pooled and graded by hand by the agent that wrote this note: would this thread answer the question (229 titles
graded; the grades are in `grades.json`). The titles are the ones the app keeps, taken from Voz's URLs: lower case and
without diacritics.

## Keywords from a local model

Each model got NicheGraph's own plan prompt (`internal/runtime/prompts/plan.md`), unchanged, through llama-server on
the CPU, 6 threads, thinking off; its keywords were searched as the app searches them (`work.search`).

| Model (GGUF) | Size | Seconds a question | Useful threads in the first 10, 8 questions |
| --- | --- | --- | --- |
| Qwen3.5 0.8B Q4_K_M | 0.5 GB | 2.7 to 3.9 | not searched: it returned the prompt's own examples ("xe ga cho nữ", "Grab hay Be") for every question |
| Qwen3.5 2B Q4_K_M | 1.3 GB | 4.5 to 8.1 | 17 |
| Qwen3.5 4B Q4_K_M | 2.7 GB | 8.9 to 17.2 | 27 |
| Gemma 4 E2B Q4_0 | 2.8 GB | 3.1 to 5.1 | 39 |
| Claude Code, the Runs' own plan | | about 5 (2026-12-02 note) | 46 |
| No model: any word of the question, BM25 (the answer's search, #52) | | 0.3 | 44 |

The small models wrote narrower keywords than Claude Code: none gave "mua gmail" or "xác thực 2 bước" for the email
question; Qwen3.5 2B read "mua mail" as "máy in"; Gemma 4 E2B mixed in words from the prompt's examples ("xr150",
"homestay").

Fusing two lists by RRF (k = 60, as QMD) did better than either list:

| Method | Useful threads in the first 10 |
| --- | --- |
| RRF of the any-word search and Claude Code's plan | 53 |
| RRF of the any-word search and Gemma 4 E2B's keywords | 47 |

## Searching titles by meaning

Every one of the 826,553 titles was embedded once, and each question searched by cosine similarity.

- **embeddinggemma-2** (Q8_0, 310 MB, Apache 2.0): 34 to 40 titles a second on the CPU, which is six to seven hours for
  the index; 456 a second on the GPU (Vulkan), 30 minutes. The index at 256 dimensions in float16 is 423 MB; a search
  takes 0.04 s, embedding the question 0.16 s on the GPU. Useful threads in the first 10: **21** of 80. It found what
  BM25 missed on the two email questions ("tim noi mua mail us uy tin", "mua tai khoan mail goc ao": 4 and 3 useful)
  and failed elsewhere: for the air purifier it returned Hà Nội weather threads (0 of 10). Fused with the
  keyword search it lowered the total (38 to 43).
- **multilingual-e5-small** (int8 ONNX, 118 MB, MIT): 275 titles a second on the CPU, 50 minutes for the index; the
  run was stopped at 409,728 titles once the reordering below showed the model weak on these titles.
- **No index, reorder BM25's candidates**: the 300 best titles for any word of the question, reordered by
  multilingual-e5-small (2.1 s a question) or gte-multilingual-reranker-base (10.4 s): 24 and 28 useful threads, worse
  than BM25's own order (44).

The likely cause, not measured: these models read Vietnamese with diacritics, and the titles have none.

## Keeping the posts that answer

120 posts, 60 drawn at random from each of the Topics "Laptop lập trình dưới 20 triệu" and "trang web mua mail số
lượng lớn", graded by hand against each Topic's latest question ("Laptop lập trình tầm 20 triệu nên mua máy nào?", "mua email ở đâu uy tín có 2FA"): 13 and 4 answer it. Each reranker scored a post at a time on the CPU,
6 threads.

| Reranker | Size | Seconds a post | AUC, all | Laptop | Email |
| --- | --- | --- | --- | --- | --- |
| bge-reranker-v2-m3 Q8_0, llama-server | 636 MB, Apache 2.0 | 0.113 | 0.821 | 0.755 | 0.848 |
| gte-multilingual-reranker-base int8, ONNX Runtime | 341 MB, Apache 2.0 | 0.231 | 0.786 | 0.751 | 0.696 |
| Qwen3-Reranker 0.6B Q8_0 (QMD's), llama-server | 639 MB, Apache 2.0 | 0.416 | 0.766 | 0.668 | 0.728 |

With the threshold set after the grades were known, so the figures are the best case: bge-reranker-v2-m3 keeps every
useful post while dropping 12 of 60 laptop posts and 35 of 60 email posts; keeping three quarters of the useful ones,
it drops 31 and 48. A Run reads up to 40 threads; at about 30 posts a thread, scoring them takes about two minutes on
this CPU.

## Limits

Eight questions and 120 posts, graded by one reader; the thresholds above were chosen after grading. The keyword
models got the plan prompt written for Claude Code, not a prompt or a fine-tune made for them. Some CPU timings ran
beside another job and are slower than alone: the e5 index ran at 225 to 240 titles a second while the GPU index ran.
