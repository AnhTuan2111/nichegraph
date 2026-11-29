import { TerminalWindow } from "@phosphor-icons/react"
import { useState } from "react"

import { AppIcon } from "@/components/app-icon"
import { runtimes, type RuntimeID } from "@/components/composer"
import { Button } from "@/components/ui/button"
import type { Setup } from "@/data/api"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

// The model blocks of screens 01 First run and 06 Settings (Figma "Model provider" 26:2887, "Status chip" 26:2466,
// "Command block" 26:2461): a heading with the provider's icon and a chip, a lead, and a card with the status row and a
// footer. The chosen provider's card has a secondary border and a hard primary shadow. The Gemini API block is left out
// until its Runtime exists (#4).

const install: Record<RuntimeID, string> = {
  "claude-code": "npm install -g @anthropic-ai/claude-code\nclaude",
  codex: "npm install -g @openai/codex\ncodex login",
}

function StatusChip({ tone, children }: { tone: "ok" | "error"; children: string }) {
  return (
    <span
      className={cn(
        "rounded-full px-2 py-0.5 text-[11px] font-medium",
        tone === "ok" ? "bg-accent text-foreground" : "border border-destructive text-destructive",
      )}
    >
      {children}
    </span>
  )
}

function CommandBlock({ command }: { command: string }) {
  const t = useStrings()
  const [copied, setCopied] = useState(false)

  return (
    <div className="flex items-center gap-2.5">
      <pre className="flex-1 rounded-md border bg-background px-3 py-2.5 font-mono text-xs leading-[1.6]">{command}</pre>
      <Button
        variant="outline"
        onClick={() => {
          void navigator.clipboard.writeText(command).then(() => setCopied(true))
        }}
      >
        {copied ? t.copied : t.copyCommand}
      </Button>
    </div>
  )
}

function ModelBlock({
  id,
  name,
  lead,
  note,
  found,
  chosen,
  chosenLabel,
  onChoose,
  onCheck,
}: {
  id: RuntimeID
  name: string
  lead: string
  note: string
  found: boolean
  chosen: boolean
  chosenLabel: string
  onChoose: () => void
  onCheck: () => void
}) {
  const t = useStrings()

  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center gap-2.5">
        <AppIcon icon={TerminalWindow} size={22} />
        <h3 className="text-base font-semibold">{name}</h3>
        {chosen && (
          <span className="rounded-full bg-secondary px-2 py-0.5 text-[11px] font-semibold text-secondary-foreground">
            {chosenLabel}
          </span>
        )}
      </div>
      <p className="text-[13px] text-muted-foreground">{lead}</p>
      <div
        className={cn(
          "flex flex-col rounded-md border bg-card",
          chosen && "border-secondary shadow-offset-card",
        )}
      >
        <div className="flex items-center justify-between border-b px-4 py-3">
          <span className="text-[13px] font-medium">{t.status}</span>
          <StatusChip tone={found ? "ok" : "error"}>{found ? t.installed : t.notInstalled}</StatusChip>
        </div>
        {!found && (
          <div className="border-b px-4 py-3">
            <CommandBlock command={install[id]} />
          </div>
        )}
        <div className="flex items-center gap-3 px-4 py-2.5">
          <span className="flex-1 text-xs text-muted-foreground">{found ? note : t.installThenCheck}</span>
          <Button variant="ghost" onClick={onCheck}>
            {t.checkAgain}
          </Button>
          {!chosen && (
            <Button variant="outline" disabled={!found} onClick={onChoose}>
              {t.use(name)}
            </Button>
          )}
        </div>
      </div>
    </section>
  )
}

function ModelSetup({
  setup,
  runtime,
  chosenLabel,
  onChoose,
  onCheck,
}: {
  setup: Setup | null
  runtime: string
  chosenLabel: string
  onChoose: (id: RuntimeID) => void
  onCheck: () => void
}) {
  const t = useStrings()
  const lead: Record<RuntimeID, [string, string]> = {
    "claude-code": [t.claudeLead, t.claudeNote],
    codex: [t.codexLead, t.codexNote],
  }
  const found: Record<RuntimeID, boolean> = {
    "claude-code": setup?.claudeCode.found ?? false,
    codex: setup?.codex.found ?? false,
  }

  return (
    <div className="flex flex-col gap-6">
      {runtimes.map((r) => (
        <ModelBlock
          key={r.id}
          id={r.id}
          name={r.name}
          lead={lead[r.id][0]}
          note={lead[r.id][1]}
          found={found[r.id]}
          chosen={r.id === runtime}
          chosenLabel={chosenLabel}
          onChoose={() => onChoose(r.id)}
          onCheck={onCheck}
        />
      ))}
    </div>
  )
}

export { ModelSetup }
