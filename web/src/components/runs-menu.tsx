import { CaretDown } from "@phosphor-icons/react"
import { useEffect, useRef, useState } from "react"

import type { Run, RunEvent } from "@/data/api"
import { dayMonth, useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

type StepID = "plan" | "search" | "flag" | "extract" | "merge"
type StepStatus = "done" | "current" | "pending" | "error"

const order: StepID[] = ["plan", "search", "flag", "extract", "merge"]

// Where a Run is, from its last event (internal/run, Event): which of the five steps of #1 it is on, and the figures.
// "Tìm thread" covers Voz's steps (issue #49): reading the thread list, searching it, reading the threads found.
export type Progress = {
  step: StepID | "done"
  failed: boolean
  message: string
  posts: number
  index: [number, number]
  searches: [number, number]
  threads: [number, number]
  batches: [number, number]
  sourceBusy: boolean
}

export function emptyProgress(): Progress {
  return {
    step: "plan",
    failed: false,
    message: "",
    posts: 0,
    index: [0, 0],
    searches: [0, 0],
    threads: [0, 0],
    batches: [0, 0],
    sourceBusy: false,
  }
}

export function advance(p: Progress, e: RunEvent): Progress {
  const next = { ...p }
  switch (e.step) {
    case "check":
    case "plan":
      next.step = "plan"
      break
    case "index":
      // The thread list is read while the model plans, so the step stays where it is.
      next.index = [e.done ?? 0, e.total ?? 0]
      break
    case "search":
      next.step = "search"
      next.searches = [e.done ?? 0, e.total ?? 0]
      next.posts = e.posts ?? next.posts
      break
    case "read":
      next.step = "search"
      next.threads = [e.done ?? 0, e.total ?? 0]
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
      case "plan":
        return ""
      case "search":
        if (tTotal) return t.threadsOf(tDone, tTotal)
        if (iTotal && iDone < iTotal) return t.stepMeta.index(iDone, iTotal)
        return sTotal ? `${sDone}/${sTotal}` : ""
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
