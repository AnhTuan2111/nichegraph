import { CaretDown } from "@phosphor-icons/react"
import { useEffect, useRef, useState } from "react"

import type { AnswerSource, Run, RunEvent } from "@/data/api"
import { dayMonth, useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

type StepID = "search" | "answer" | "read" | "flag" | "extract" | "merge"
type StepStatus = "done" | "current" | "pending" | "error"

// The steps of Figma "Run item" on screen 04c (issue #52): the answer first, then the graph.
const order: StepID[] = ["search", "answer", "read", "flag", "extract", "merge"]

// Where a Run is, from its last event (internal/run, Event): which step it is on, the figures, and the answer as it is
// written. "Tìm thread" covers reading Voz's thread list and finding the answer's threads (issues #49, #52); "Chọn bài
// trả lời câu hỏi" the graph's own search and the threads it reads.
export type Progress = {
  step: StepID | "done"
  failed: boolean
  answer: string
  sources: AnswerSource[]
  answered: boolean
  message: string
  posts: number
  index: [number, number]
  searches: [number, number]
  threads: [number, number]
  // Posts scored of posts read and posts kept, and the download of the model that scores them, in MB (issue #58).
  picked: [number, number, number]
  model: [number, number]
  batches: [number, number]
  sourceBusy: boolean
}

export function emptyProgress(): Progress {
  return {
    step: "search",
    failed: false,
    answer: "",
    sources: [],
    answered: false,
    message: "",
    posts: 0,
    index: [0, 0],
    searches: [0, 0],
    threads: [0, 0],
    picked: [0, 0, 0],
    model: [0, 0],
    batches: [0, 0],
    sourceBusy: false,
  }
}

export function advance(p: Progress, e: RunEvent): Progress {
  const next = { ...p }
  switch (e.step) {
    case "check":
    case "plan":
      break
    case "index":
      // The thread list is read while the model plans, so the step stays where it is.
      next.index = [e.done ?? 0, e.total ?? 0]
      break
    case "answer":
      next.step = "answer"
      if (e.sources)
        next.sources = e.sources.map((s) => ({
          number: s.number,
          threadId: s.thread_id,
          title: s.title,
          link: s.link,
          postedAt: s.posted_at,
        }))
      if (e.text) next.answer = p.answer + e.text
      break
    case "answered":
      next.step = "read"
      next.answered = true
      break
    case "search":
      next.step = "read"
      next.searches = [e.done ?? 0, e.total ?? 0]
      next.posts = e.posts ?? next.posts
      break
    case "read":
      next.step = "read"
      next.threads = [e.done ?? 0, e.total ?? 0]
      break
    case "pick":
      next.step = "read"
      next.picked = [e.done ?? 0, e.total ?? 0, e.posts ?? 0]
      break
    case "model":
      next.model = [e.done ?? 0, e.total ?? 0]
      break
    case "extract":
      next.step = "extract"
      next.batches = [e.done ?? 0, e.total ?? 0]
      next.posts = e.posts ?? next.posts
      break
    case "done":
      next.step = "done"
      next.posts = e.posts ?? next.posts
      next.sourceBusy = false
      break
    case "failed":
      next.failed = true
      next.message = e.message ?? ""
      next.sourceBusy = Boolean(e.message?.includes("busy"))
      break
  }
  return next
}

function statusOf(p: Progress, step: StepID): StepStatus {
  if (p.step === "done") return "done"
  const at = order.indexOf(p.step)
  const i = order.indexOf(step)
  if (i < at) return "done"
  if (i > at) return "pending"
  return p.failed ? "error" : "current"
}

function StepRow({ label, meta, status }: { label: string; meta: string; status: StepStatus }) {
  // Figma "Step row" (26:2531): a 7px dot, the step Regular 13 and a figure Regular 12 at the right; Done is muted,
  // Current and Error SemiBold with a primary dot and figure, Pending a hollow dot.
  return (
    <div className="flex items-center gap-2.5">
      <span
        className={cn(
          "size-[7px] shrink-0 rounded-full",
          status === "done" && "bg-muted-foreground",
          (status === "current" || status === "error") && "bg-primary",
          status === "pending" && "border border-muted-foreground",
        )}
      />
      <span
        className={cn(
          "flex-1 text-[13px]",
          status === "done" || status === "pending" ? "text-muted-foreground" : "font-semibold",
        )}
      >
        {label}
      </span>
      <span className={cn("text-xs", status === "current" || status === "error" ? "text-primary" : "text-muted-foreground")}>
        {meta}
      </span>
    </div>
  )
}

function RunItem({ run, number, progress }: { run: Run; number: number; progress?: Progress }) {
  const t = useStrings()
  const live = run.status === "running" || (progress && progress.failed && run.status !== "succeeded")
  const failed = run.status === "failed" || Boolean(progress?.failed)

  const meta = (step: StepID): string => {
    if (!progress) return ""
    const [iDone, iTotal] = progress.index
    const [sDone, sTotal] = progress.searches
    const [tDone, tTotal] = progress.threads
    const [bDone, bTotal] = progress.batches
    switch (step) {
      case "search":
        if (iTotal && iDone < iTotal) return t.stepMeta.index(iDone, iTotal)
        return ""
      case "answer":
        return progress.sources.length ? t.threadCount(progress.sources.length) : ""
      case "read": {
        const [mDone, mTotal] = progress.model
        const [, pTotal, kept] = progress.picked
        if (mTotal && !pTotal) return t.stepMeta.model(mDone, mTotal)
        if (tTotal && pTotal) return t.stepMeta.picked(tDone, tTotal, kept)
        if (tTotal) return t.threadsOf(tDone, tTotal)
        return sTotal ? `${sDone}/${sTotal}` : ""
      }
      case "flag":
        return ""
      case "extract":
        return progress.failed && progress.step === "extract" ? t.stepMeta.errorAt(bDone + 1, bTotal) : bTotal ? t.stepMeta.batch(bDone, bTotal) : ""
      case "merge":
        return ""
    }
  }

  // Figma "Run item" (26:2796): Running and Failed are accent with the five steps; Done shows the Run row and question in
  // muted-foreground. "Run row" padding 8 12; the label Medium 13, the state Medium 12 in primary.
  return (
    <div className={cn("flex flex-col rounded-md pb-3", (live || failed) && progress && "bg-accent")}>
      <div className="flex items-center gap-2 px-3 py-2">
        <span className={cn("flex-1 text-[13px]", live ? "font-medium" : "text-muted-foreground")}>
          {t.runLabel(number, dayMonth(run.startedAt))}
        </span>
        {run.status === "running" && !failed ? (
          <>
            <span className="size-[7px] rounded-full bg-primary" />
            <span className="text-xs font-medium text-primary">{t.running}</span>
          </>
        ) : failed ? (
          <>
            <span className="size-[7px] rounded-full bg-primary" />
            <span className="text-xs font-medium text-primary">{t.stopped}</span>
          </>
        ) : (
          <span className="text-xs text-muted-foreground">{run.status === "succeeded" ? "" : run.status}</span>
        )}
      </div>
      <p className={cn("px-3 text-[13px]", !(live || failed) && "text-muted-foreground")}>{run.question}</p>
      {progress && (live || failed) && (
        <div className="flex flex-col gap-3 px-3 pt-3">
          <div className="flex flex-col gap-2.5">
            {order.map((s) => (
              <StepRow key={s} label={t.steps[s]} meta={meta(s)} status={statusOf(progress, s)} />
            ))}
          </div>
          {progress.failed && <p className="text-[13px] text-muted-foreground">{progress.message || run.error}</p>}
        </div>
      )}
      {!progress && failed && run.error && <p className="px-3 pt-2 text-[13px] text-muted-foreground">{run.error}</p>}
    </div>
  )
}

// Figma "Runs trigger" (26:2533): card (accent when open), 1px border, radius 6, padding 8 12 8 14, gap 8; a 7px primary
// dot, the label SemiBold 14 and a caret that turns when open. The dropdown lists the Topic's Runs, newest first.
function RunsMenu({ runs, progress, label }: { runs: Run[]; progress: Map<number, Progress>; label: string }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false)
    }
    const escape = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false)
    document.addEventListener("mousedown", close)
    document.addEventListener("keydown", escape)
    return () => {
      document.removeEventListener("mousedown", close)
      document.removeEventListener("keydown", escape)
    }
  }, [open])

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={cn(
          "press-row flex cursor-pointer items-center gap-2 rounded-md border py-2 pr-3 pl-3.5",
          open ? "bg-accent" : "bg-card hover:bg-muted",
        )}
      >
        <span className="size-[7px] rounded-full bg-primary" />
        <span className="text-sm font-semibold whitespace-nowrap">{label}</span>
        <CaretDown
          weight="fill"
          size={14}
          aria-hidden="true"
          className={cn("text-muted-foreground transition-transform duration-[440ms] ease-spring", open && "rotate-180")}
        />
      </button>
      {open && (
        <div className="absolute top-[calc(100%+8px)] right-0 z-20 flex max-h-[70vh] w-[400px] origin-top-right flex-col gap-1 overflow-y-auto rounded-lg border bg-card p-1.5 motion-safe:animate-pop-down">
          {runs.map((run, i) => (
            <RunItem key={run.id} run={run} number={runs.length - i} progress={progress.get(run.id)} />
          ))}
        </div>
      )}
    </div>
  )
}

export { RunsMenu }
