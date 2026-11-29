import { CaretDown, Key, TerminalWindow, type Icon } from "@phosphor-icons/react"
import { useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type RefObject } from "react"

import { AppIcon } from "@/components/app-icon"
import { useMenu } from "@/components/use-menu"
import { Button } from "@/components/ui/button"
import type { Setup } from "@/data/api"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

export const runtimes = [
  { id: "claude-code", name: "Claude Code" },
  { id: "codex", name: "Codex" },
  { id: "gemini-api", name: "Gemini API" },
] as const

export type RuntimeID = (typeof runtimes)[number]["id"]

export const runtimeName = (id: string) => runtimes.find((r) => r.id === id)?.name ?? id

/** Whether a Runtime can be used: its CLI is installed, or for the Gemini API, a key is saved. Unknown until Setup
 * answers, and then taken as usable so the menu does not flash "Chưa cài". */
export function runtimeReady(id: string, setup: Setup | null): boolean {
  if (!setup) return true
  if (id === "codex") return setup.codex.found
  if (id === "gemini-api") return setup.gemini.saved
  return setup.claudeCode.found
}

/** The Figma icon of a Runtime: Icon/terminal-window for the agent CLIs, Icon/key in blue with a red shadow for the
 * Gemini API. */
export function RuntimeIcon({ id, size, className }: { id: string; size: number; className?: string }) {
  const icon: Icon = id === "gemini-api" ? Key : TerminalWindow
  return id === "gemini-api" ? (
    <AppIcon icon={icon} size={size} shadowTone="primary" className={cn("text-secondary", className)} />
  ) : (
    <AppIcon icon={icon} size={size} className={className} />
  )
}

function ModelMenu({
  menuRef,
  onKeyDown,
  current,
  setup,
  onPick,
  onSettings,
}: {
  menuRef: RefObject<HTMLDivElement | null>
  onKeyDown: (e: ReactKeyboardEvent) => void
  current: string
  setup: Setup | null
  onPick: (id: RuntimeID) => void
  onSettings: () => void
}) {
  const t = useStrings()

  // Figma "Model menu" (32:1469): 300px, muted, 1px border, radius 8, padding 6, gap 2; "Model option" rows padding 9 10,
  // gap 10, a 22px icon, the name Medium 14 and a Regular 12 note: muted for "Đang dùng", destructive for "Chưa cài"
  // or, for the Gemini API, "Chưa có key", the row at 45% when unavailable; a divider, then "Cài đặt model".
  return (
    <div
      ref={menuRef}
      role="menu"
      tabIndex={-1}
      onKeyDown={onKeyDown}
      className="absolute right-0 bottom-[calc(100%+8px)] z-20 flex w-[300px] origin-bottom-right flex-col gap-0.5 rounded-lg border bg-muted p-1.5 motion-safe:animate-pop-up"
    >
      {runtimes.map((r) => {
        const selected = r.id === current
        const available = runtimeReady(r.id, setup)
        return (
          <button
            key={r.id}
            type="button"
            role="menuitemradio"
            aria-checked={selected}
            disabled={!available}
            onClick={() => onPick(r.id)}
            className={cn(
              "press-row flex w-full cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-[9px] text-left",
              selected ? "bg-accent" : "hover:bg-accent",
              !available && "cursor-default hover:bg-transparent",
            )}
          >
            <RuntimeIcon id={r.id} size={22} className={cn(!available && "opacity-45")} />
            <span className={cn("flex-1 text-sm font-medium", !available && "opacity-45")}>{r.name}</span>
            <span className={cn("text-xs", available ? "text-muted-foreground" : "text-destructive")}>
              {!available ? (r.id === "gemini-api" ? t.noKey : t.notInstalled) : selected ? t.inUse : ""}
            </span>
          </button>
        )
      })}
      <div className="h-px bg-border" />
      <button
        type="button"
        role="menuitem"
        onClick={onSettings}
        className="press-row w-full cursor-pointer rounded-md px-2.5 py-[9px] text-left text-sm font-medium hover:bg-accent"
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
  /** Sends the question and resolves to whether it was accepted; the draft is kept when it was not. */
  onSubmit: (question: string) => Promise<boolean>
  onRuntime: (id: RuntimeID) => void
  onSettings: () => void
  className?: string
}) {
  const t = useStrings()
  const [question, setQuestion] = useState("")
  const { open, setOpen, root, button, menu, onMenuKeyDown } = useMenu<HTMLFormElement>()
  const [sending, setSending] = useState(false)

  // The draft is cleared only once the question was accepted, and only if it was not edited meanwhile (CodeRabbit on
  // #17).
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = question.trim()
    if (!q || disabled || sending) return
    setSending(true)
    void onSubmit(q).then((ok) => {
      setSending(false)
      if (ok) setQuestion((current) => (current.trim() === q ? "" : current))
    })
  }

  return (
    <form
      ref={root}
      onSubmit={submit}
      className={cn(
        "relative flex h-14 w-full max-w-[720px] items-center gap-3 rounded-md border bg-card pr-1.5 pl-4",
        // The question field shows keyboard focus on the whole composer, which Figma draws as one field.
        "has-[input:focus-visible]:border-ring",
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
          menuRef={menu}
          onKeyDown={onMenuKeyDown}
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
        ref={button}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="press-row flex h-9 cursor-pointer items-center gap-1.5 rounded-md px-2 hover:bg-muted"
      >
        <RuntimeIcon id={runtime} size={18} />
        <span className="text-[13px] font-medium">{runtimeName(runtime)}</span>
        <CaretDown weight="fill" size={14} className="text-muted-foreground" aria-hidden="true" />
      </button>
      <Button type="submit" disabled={disabled || sending || !question.trim()}>
        {t.search}
      </Button>
    </form>
  )
}

export { Composer }
