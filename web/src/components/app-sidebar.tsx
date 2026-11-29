import { useEffect, useRef, useState } from "react"

import { Logo } from "@/components/logo"
import { Button } from "@/components/ui/button"
import type { Topic } from "@/data/api"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

// Figma "App sidebar" (26:2690): 260px wide, card background, a 1px border on the right, padding 16 12 12, gap 4; the
// logo, "+ Chủ đề mới", a gap, the recent Topics, a spacer, then the User row with its menu opening above it.

function NavItem({ label, active, onClick }: { label: string; active: boolean; onClick: () => void }) {
  // Figma "Nav item" (5:208): padding 10 12; Active is accent with a 3px primary bar on the left and SemiBold text.
  return (
    <button
      type="button"
      onClick={onClick}
      title={label}
      className={cn(
        "flex w-full cursor-pointer items-center px-3 py-2.5 text-left text-sm",
        active
          ? "border-l-[3px] border-primary bg-accent pl-[9px] font-semibold text-foreground"
          : "text-muted-foreground hover:bg-muted hover:text-foreground",
      )}
    >
      <span className="truncate">{label}</span>
    </button>
  )
}

function UserMenu({ onSettings, onHelp }: { onSettings: () => void; onHelp: () => void }) {
  const t = useStrings()

  // Figma "User menu" (26:2464): muted, 1px border, radius 8, padding 6, gap 2; items Medium 14, padding 9 10.
  const item = "flex w-full cursor-pointer items-center rounded-md px-2.5 py-[9px] text-left text-sm font-medium"

  return (
    <div
      role="menu"
      className="absolute right-0 bottom-[calc(100%+8px)] left-0 flex flex-col gap-0.5 rounded-lg border bg-muted p-1.5"
    >
      <button type="button" role="menuitem" className={cn(item, "hover:bg-accent")} onClick={onSettings}>
        {t.settings}
      </button>
      <button type="button" role="menuitem" className={cn(item, "hover:bg-accent")} onClick={onHelp}>
        {t.help}
      </button>
    </div>
  )
}

function UserRow({ name, runtime, onSettings, onHelp }: {
  name: string
  runtime: string
  onSettings: () => void
  onHelp: () => void
}) {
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

  // Figma "User row" (26:2463): muted, radius 6, padding 8, gap 10; a 32px secondary avatar with a Bold initial, the
  // name SemiBold 14 and the Runtime Regular 12 in muted-foreground.
  return (
    <div ref={ref} className="relative">
      {open && (
        <UserMenu
          onSettings={() => {
            setOpen(false)
            onSettings()
          }}
          onHelp={() => {
            setOpen(false)
            onHelp()
          }}
        />
      )}
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex w-full cursor-pointer items-center gap-2.5 rounded-md bg-muted p-2 text-left hover:bg-accent"
      >
        <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-secondary text-sm font-bold text-primary-foreground">
          {name.slice(0, 1).toUpperCase()}
        </span>
        <span className="flex min-w-0 flex-col gap-px">
          <span className="truncate text-sm font-semibold">{name}</span>
          <span className="truncate text-xs text-muted-foreground">{runtime}</span>
        </span>
      </button>
    </div>
  )
}

function AppSidebar({
  topics,
  activeTopic,
  runtimeLabel,
  showTopics,
  onNewTopic,
  onOpenTopic,
  onSettings,
  onHelp,
}: {
  topics: Topic[]
  activeTopic: number | null
  runtimeLabel: string
  showTopics: boolean
  onNewTopic: () => void
  onOpenTopic: (id: number) => void
  onSettings: () => void
  onHelp: () => void
}) {
  const t = useStrings()

  return (
    <aside className="flex h-full w-[260px] shrink-0 flex-col gap-1 border-r bg-card px-3 pt-4 pb-3">
      <div className="pb-3.5 pl-1.5">
        <Logo />
      </div>
      <Button variant="ghost" className="justify-start" onClick={onNewTopic}>
        {t.newTopic}
      </Button>
      <div className="h-[18px] shrink-0" />
      {showTopics && topics.length > 0 && (
        <nav className="flex min-h-0 flex-col gap-0.5 overflow-y-auto">
          <span className="text-xs font-medium text-muted-foreground">{t.recent}</span>
          {topics.map((topic) => (
            <NavItem
              key={topic.id}
              label={topic.title}
              active={topic.id === activeTopic}
              onClick={() => onOpenTopic(topic.id)}
            />
          ))}
        </nav>
      )}
      <div className="flex-1" />
      <UserRow name="NicheGraph" runtime={runtimeLabel} onSettings={onSettings} onHelp={onHelp} />
    </aside>
  )
}

export { AppSidebar }
