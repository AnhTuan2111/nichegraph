import type { AnswerSource } from "@/data/api"
import { openLink } from "@/data/api"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

/** A thread's month and year, as the Figma "Source row" shows it: 10/2022. */
function monthYear(ms: number): string {
  const d = new Date(ms)
  return `${String(d.getMonth() + 1).padStart(2, "0")}/${d.getFullYear()}`
}

// Figma "Source row" (section "7 Fast answer"): padding 6, gap 10, radius 6; the number in a 22px accent box, radius 4,
// SemiBold 11; the title Medium 13 on one line and the meta Regular 12 in muted-foreground, 2 apart. A row opens the
// thread in the person's browser.
function SourceRow({ source }: { source: AnswerSource }) {
  return (
    <button
      type="button"
      onClick={() => openLink(source.link)}
      className="press-row flex w-full cursor-pointer items-center gap-2.5 rounded-md p-1.5 text-left hover:bg-muted"
    >
      <span className="flex size-[22px] shrink-0 items-center justify-center rounded-[4px] bg-accent text-[11px] font-semibold">
        {source.number}
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-[13px] font-medium">{source.title}</span>
        <span className="text-xs text-muted-foreground">
          {source.postedAt > 0 ? `Voz · ${monthYear(source.postedAt)}` : "Voz"}
        </span>
      </span>
    </button>
  )
}

// Figma "Answer panel" (section "7 Fast answer", variants Writing and Done): card, 1px border, radius 8, padding 16, gap
// 12, 420 wide. The head is "Câu trả lời" in Space Grotesk Bold 16 with the state at the right, Medium 12: "đang viết"
// in primary while the answer is written, then how many threads and seconds it took in muted-foreground. The question
// Regular 13 muted, the answer Regular 14 at 150% with 6 between paragraphs, a divider, "Nguồn" Medium 12 muted and the
// Source rows, 2 apart. The answer's "- " points are shown as paragraphs, as the Figma text is.
function AnswerPanel({
  question,
  text,
  sources,
  status,
  live,
  empty,
}: {
  question: string
  text: string
  sources: AnswerSource[]
  status: string
  live: boolean
  empty: boolean
}) {
  const t = useStrings()
  const paragraphs = text
    .split("\n")
    .map((line) => line.trim().replace(/^- /, ""))
    .filter((line) => line !== "")

  return (
    <div className="flex max-h-full w-[420px] flex-col gap-3 overflow-y-auto rounded-lg border bg-card p-4">
      <div className="flex items-center justify-between gap-3">
        <h2 className="font-heading text-base font-bold">{t.answerTitle}</h2>
        <span className={cn("text-xs font-medium", live ? "text-primary" : "text-muted-foreground")}>{status}</span>
      </div>
      <p className="text-[13px] text-muted-foreground">{question}</p>
      {(paragraphs.length > 0 || empty) && (
        <div className="flex flex-col gap-1.5 text-sm leading-[1.5]">
          {empty ? <p className="text-muted-foreground">{t.noThreads}</p> : paragraphs.map((p, i) => <p key={i}>{p}</p>)}
        </div>
      )}
      {sources.length > 0 && (
        <>
          <div className="h-px shrink-0 bg-border" />
          <p className="text-xs font-medium text-muted-foreground">{t.sources}</p>
          <div className="flex flex-col gap-0.5">
            {sources.map((s) => (
              <SourceRow key={s.number} source={s} />
            ))}
          </div>
        </>
      )}
    </div>
  )
}

export { AnswerPanel }
