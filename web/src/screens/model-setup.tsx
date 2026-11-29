import { TerminalWindow } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { AppIcon } from "@/components/app-icon"
import { RuntimeIcon, runtimes, type RuntimeID } from "@/components/composer"
import { Button } from "@/components/ui/button"
import * as api from "@/data/api"
import type { Setup } from "@/data/api"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

// The model blocks of screens 01 First run and 06 Settings (Figma "Model provider" 26:2887, "Status chip" 26:2466,
// "Command block" 26:2461): a heading with the provider's icon and a chip, a lead, and a card with the status row and a
// footer. The chosen provider's card has a secondary border and a hard primary shadow. The Gemini API block has the key
// row instead of the install command, in three states (06 no key, 06b key saved, 06c key refused).

type CLI = Exclude<RuntimeID, "gemini-api">

const install: Record<CLI, string> = {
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
  id: CLI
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

// Google AI Studio's page for making an API key.
const geminiKeyPage = "https://aistudio.google.com/apikey"

// Figma "Model provider", Provider=Gemini API (26:2886) and "Key input" (State=Empty, State=Saved): the status chip, the
// key row (an input with "Lưu", or the key's last four characters with "Xoá key"), and the action row with the link to
// Google AI Studio and "Dùng Gemini". The key is checked with Google before it is kept (issue #4, "The key"); the window
// never holds more of a saved key than its last four characters.
function GeminiBlock({
  setup,
  chosen,
  chosenLabel,
  onChoose,
  onChange,
  onError,
}: {
  setup: Setup | null
  chosen: boolean
  chosenLabel: string
  onChoose: () => void
  onChange: () => void
  onError: (message: string) => void
}) {
  const t = useStrings()
  const [key, setKey] = useState("")
  const [refused, setRefused] = useState(false)
  const [busy, setBusy] = useState(false)
  const saved = setup?.gemini.saved ?? false

  const save = (e: FormEvent) => {
    e.preventDefault()
    if (!key.trim() || busy) return
    setBusy(true)
    api
      .saveGeminiKey(key)
      .then((result) => {
        // Either way the field empties, as screens 06b and 06c show it: a refused key is not kept.
        setRefused(result.refused)
        setKey("")
        if (result.saved) onChange()
      })
      .catch((err: unknown) => onError(String(err)))
      .finally(() => setBusy(false))
  }

  const remove = () => {
    setBusy(true)
    api
      .deleteGeminiKey()
      .then(onChange)
      .catch((err: unknown) => onError(String(err)))
      .finally(() => setBusy(false))
  }

  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center gap-2.5">
        <RuntimeIcon id="gemini-api" size={22} />
        <h3 className="text-base font-semibold">Gemini API</h3>
        {chosen && (
          <span className="rounded-full bg-secondary px-2 py-0.5 text-[11px] font-semibold text-secondary-foreground">
            {chosenLabel}
          </span>
        )}
      </div>
      <p className="text-[13px] text-muted-foreground">{t.geminiLead}</p>
      <div className={cn("flex flex-col rounded-md border bg-card", chosen && "border-secondary shadow-offset-card")}>
        <div className="flex items-center justify-between px-4 py-3">
          <span className="text-[13px] font-medium">{t.status}</span>
          {saved ? (
            <StatusChip tone="ok">{t.keySaved}</StatusChip>
          ) : (
            <StatusChip tone="error">{refused ? t.keyRefused : t.noKey}</StatusChip>
          )}
        </div>
        <div className="px-4 pb-3">
          {saved ? (
            <div className="flex h-[41px] items-center gap-3 rounded-md border bg-background pr-1.5 pl-4">
              <span className="flex-1 truncate text-sm">
                {"•".repeat(16)}
                {setup?.gemini.last4}
              </span>
              <Button variant="outline" disabled={busy} onClick={remove}>
                {t.deleteKey}
              </Button>
            </div>
          ) : (
            <form onSubmit={save} className="flex h-[41px] items-center gap-3 rounded-md border bg-background pr-1.5 pl-4">
              <input
                type="password"
                // Locked while the key is checked, so the answer for one key never empties another typed meanwhile
                // (CodeRabbit on #26).
                disabled={busy}
                autoComplete="off"
                spellCheck={false}
                aria-label={t.keyPlaceholder}
                placeholder={t.keyPlaceholder}
                value={key}
                onChange={(e) => {
                  setKey(e.target.value)
                  setRefused(false)
                }}
                className="min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground disabled:opacity-60"
              />
              <Button type="submit" variant="outline" disabled={busy || !key.trim()}>
                {t.saveKey}
              </Button>
            </form>
          )}
        </div>
        <div className="flex items-center justify-between gap-3 border-t py-2.5 pr-2.5 pl-4">
          <button
            type="button"
            onClick={() => api.openLink(geminiKeyPage)}
            className="cursor-pointer text-[13px] font-medium text-secondary hover:underline"
          >
            {t.getKey}
          </button>
          {!chosen && (
            <Button variant="outline" disabled={!saved} onClick={onChoose}>
              {t.use("Gemini")}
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
  onError,
}: {
  setup: Setup | null
  runtime: string
  chosenLabel: string
  onChoose: (id: RuntimeID) => void
  onCheck: () => void
  onError: (message: string) => void
}) {
  const t = useStrings()
  const lead: Record<CLI, [string, string]> = {
    "claude-code": [t.claudeLead, t.claudeNote],
    codex: [t.codexLead, t.codexNote],
  }
  const found: Record<CLI, boolean> = {
    "claude-code": setup?.claudeCode.found ?? false,
    codex: setup?.codex.found ?? false,
  }

  return (
    <div className="flex flex-col gap-6">
      {runtimes.map((r) =>
        r.id === "gemini-api" ? (
          <GeminiBlock
            key={r.id}
            setup={setup}
            chosen={r.id === runtime}
            chosenLabel={chosenLabel}
            onChoose={() => onChoose(r.id)}
            onChange={onCheck}
            onError={onError}
          />
        ) : (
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
        ),
      )}
    </div>
  )
}

export { ModelSetup }
