import { CaretDown, TerminalWindow } from "@phosphor-icons/react"
import { useEffect, useRef, useState, type FormEvent } from "react"

import { AppIcon } from "@/components/app-icon"
import { Button } from "@/components/ui/button"
import type { Setup } from "@/data/api"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

export const runtimes = [
  { id: "claude-code", name: "Claude Code" },
  { id: "codex", name: "Codex" },
] as const

export type RuntimeID = (typeof runtimes)[number]["id"]

export const runtimeName = (id: string) => runtimes.find((r) => r.id === id)?.name ?? id

function ModelMenu({
  current,
  setup,
  onPick,
  onSettings,
}: {
  current: string
  setup: Setup | null
  onPick: (id: RuntimeID) => void
  onSettings: () => void
}) {
  const t = useStrings()
  const found: Record<RuntimeID, boolean> = {
    "claude-code": setup?.claudeCode.found ?? true,
    codex: setup?.codex.found ?? true,
  }

  // Figma "Model menu" (32:1469): 300px, muted, 1px border, radius 8, padding 6, gap 2; "Model option" rows padding 9 10,
  // gap 10, a 22px icon, the name Medium 14 and a Regular 12 note: muted for "Đang dùng", destructive for "Chưa cài",
  // the row at 45% when unavailable; a divider, then "Cài đặt model".
  return (
    <div
      role="menu"
      className="absolute right-0 bottom-[calc(100%+8px)] z-20 flex w-[300px] flex-col gap-0.5 rounded-lg border bg-muted p-1.5"
    >
      {runtimes.map((r) => {
        const selected = r.id === current
        const available = found[r.id]
        return (
          <button
            key={r.id}
            type="button"
            role="menuitemradio"
            aria-checked={selected}
            disabled={!available}
            onClick={() => onPick(r.id)}
            className={cn(
              "flex w-full cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-[9px] text-left",
              selected ? "bg-accent" : "hover:bg-accent",
              !available && "cursor-default hover:bg-transparent",
            )}
          >
            <AppIcon icon={TerminalWindow} size={22} className={cn(!available && "opacity-45")} />
            <span className={cn("flex-1 text-sm font-medium", !available && "opacity-45")}>{r.name}</span>
            <span className={cn("text-xs", available ? "text-muted-foreground" : "text-destructive")}>
              {!available ? t.notInstalled : selected ? t.inUse : ""}
            </span>
          </button>
        )
      })}
      <div className="h-px bg-border" />
      <button
        type="button"
        role="menuitem"
        onClick={onSettings}
        className="w-full cursor-pointer rounded-md px-2.5 py-[9px] text-left text-sm font-medium hover:bg-accent"
      >
        {t.modelSettings}
      </button>
    </div>
  )
}

// Figma "Composer" (26:2459): 720×56, card, 1px border, radius 6, padding 0 6 0 16, gap 12; the question Regular 14,
// the "Model picker" (an 18px icon, the model Medium 13, a caret) and the Default button "Tìm".
function Composer({
  placeholder,
  runtime,
  setup,
  disabled,
  onSubmit,
  onRuntime,
  onSettings,
  className,
}: {
  placeholder: string
  runtime: string
  setup: Setup | null
  disabled?: boolean
  onSubmit: (question: string) => void
  onRuntime: (id: RuntimeID) => void
  onSettings: () => void
  className?: string
}) {
  const t = useStrings()
  const [question, setQuestion] = useState("")
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLFormElement>(null)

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

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = question.trim()
    if (!q || disabled) return
    onSubmit(q)
    setQuestion("")
  }

  return (
    <form
      ref={ref}
      onSubmit={submit}
      className={cn(
        "relative flex h-14 w-full max-w-[720px] items-center gap-3 rounded-md border bg-card pr-1.5 pl-4",
        className,
      )}
    >
      <input
        value={question}
        onChange={(e) => setQuestion(e.target.value)}
        placeholder={placeholder}
        aria-label={placeholder}
        className="min-w-0 flex-1 bg-transparent text-sm text-foreground outline-none"
      />
      {open && (
        <ModelMenu
          current={runtime}
          setup={setup}
          onPick={(id) => {
            setOpen(false)
            onRuntime(id)
          }}
          onSettings={() => {
            setOpen(false)
            onSettings()
          }}
        />
      )}
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex h-9 cursor-pointer items-center gap-1.5 rounded-md px-2 hover:bg-muted"
      >
        <AppIcon icon={TerminalWindow} size={18} />
        <span className="text-[13px] font-medium">{runtimeName(runtime)}</span>
        <CaretDown weight="fill" size={14} className="text-muted-foreground" aria-hidden="true" />
      </button>
      <Button type="submit" disabled={disabled || !question.trim()}>
        {t.search}
      </Button>
    </form>
  )
}

export { Composer }
