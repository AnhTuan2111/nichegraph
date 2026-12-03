import { useCallback, useEffect, useState } from "react"

import { AppSidebar } from "@/components/app-sidebar"
import { Composer, runtimeName, runtimeReady, type RuntimeID } from "@/components/composer"
import { advance, emptyProgress, type Progress } from "@/components/runs-menu"
import { Button } from "@/components/ui/button"
import { WindowControls } from "@/components/window-controls"
import * as api from "@/data/api"
import { StringsProvider, useStrings, type Language } from "@/i18n"
import { ModelSetup } from "@/screens/model-setup"
import { TopicScreen } from "@/screens/topic-screen"

type View = { kind: "first-run" } | { kind: "new" } | { kind: "topic"; id: number } | { kind: "settings" }

const issues = "https://github.com/AnhTuan2111/nichegraph/issues"

function Shell({ language, onLanguage }: { language: Language; onLanguage: (l: Language) => void }) {
  const t = useStrings()
  const [view, setView] = useState<View>({ kind: "new" })
  const [topics, setTopics] = useState<api.Topic[]>([])
  const [settings, setSettings] = useState<api.Settings>({ runtime: "claude-code", language })
  const [setup, setSetup] = useState<api.Setup | null>(null)
  const [progress, setProgress] = useState<Map<number, Progress>>(new Map())
  const [version, setVersion] = useState(0)
  const [error, setError] = useState("")

  const refreshTopics = useCallback(() => void api.listTopics().then(setTopics), [])

  useEffect(() => {
    refreshTopics()
    void api.settings().then(setSettings)
    void api.setup().then((s) => {
      setSetup(s)
      // Screen 01 First run when no agent CLI is found on the machine and no Gemini API key is saved.
      if (!s.claudeCode.found && !s.codex.found && !s.gemini.saved) setView({ kind: "first-run" })
    })
  }, [refreshTopics])

  useEffect(
    () =>
      api.onRunEvent((e) => {
        setProgress((p) => new Map(p).set(e.run_id, advance(p.get(e.run_id) ?? emptyProgress(), e)))
        // The answer's pieces come many a second and change nothing stored; the page reads them from the progress.
        if (e.step !== "answer") setVersion((v) => v + 1)
        if (e.step === "done" || e.step === "failed") refreshTopics()
      }),
    [refreshTopics],
  )

  const fail = (e: unknown) => setError(e instanceof Error ? e.message : String(e))

  const startTopic = (question: string): Promise<boolean> => {
    setError("")
    return api
      .startTopic(question)
      .then((topic) => {
        refreshTopics()
        setView({ kind: "topic", id: topic.id })
        return true
      })
      .catch((e: unknown) => {
        fail(e)
        return false
      })
  }

  const ask = (topicID: number, question: string): Promise<boolean> => {
    setError("")
    return api
      .ask(topicID, question)
      .then(() => {
        setVersion((v) => v + 1)
        return true
      })
      .catch((e: unknown) => {
        fail(e)
        return false
      })
  }

  const chooseRuntime = (id: RuntimeID) => {
    const next = { ...settings, runtime: id }
    setSettings(next)
    void api.saveSettings(next).catch(fail)
  }

  const chooseLanguage = (l: Language) => {
    const next = { ...settings, language: l }
    setSettings(next)
    onLanguage(l)
    void api.saveSettings(next).catch(fail)
  }

  const checkAgain = () => void api.setup().then(setSetup)

  return (
    <div className="flex h-full">
      <WindowControls />
      <AppSidebar
        topics={topics}
        activeTopic={view.kind === "topic" ? view.id : null}
        runtimeLabel={runtimeName(settings.runtime)}
        showTopics={view.kind !== "first-run"}
        onNewTopic={() => setView({ kind: "new" })}
        onOpenTopic={(id) => setView({ kind: "topic", id })}
        onSettings={() => setView({ kind: "settings" })}
        onHelp={() => api.openLink(issues)}
      />

      {view.kind === "topic" ? (
        <TopicScreen
          key={view.id}
          topicID={view.id}
          version={version}
          progress={progress}
          runtime={settings.runtime}
          setup={setup}
          onAsk={(q) => ask(view.id, q)}
          onRuntime={chooseRuntime}
          onSettings={() => setView({ kind: "settings" })}
        />
      ) : view.kind === "new" ? (
        // Screen 02 New topic: the heading Space Grotesk Bold 36 over the composer, centred, 28px apart.
        <section className="flex flex-1 flex-col items-center justify-center gap-7 px-6 pb-20">
          <h1 className="font-heading text-4xl font-bold">{t.askTitle}</h1>
          <Composer
            placeholder={t.askNew}
            runtime={settings.runtime}
            setup={setup}
            onSubmit={startTopic}
            onRuntime={chooseRuntime}
            onSettings={() => setView({ kind: "settings" })}
          />
        </section>
      ) : (
        // Screens 01 First run and 06 Settings share the model blocks.
        <section className="flex-1 overflow-y-auto">
          <div className="mx-auto flex w-full max-w-[720px] flex-col gap-8 px-6 py-12">
            <h1 className="font-heading text-[32px] font-bold">
              {view.kind === "first-run" ? t.firstRunTitle : t.settingsTitle}
            </h1>
            {view.kind === "first-run" ? (
              <p className="-mt-4 text-[13px] text-muted-foreground">{t.firstRunLead}</p>
            ) : (
              <div className="-mb-2 flex flex-col gap-1">
                <h2 className="text-lg font-semibold">{t.modelTitle}</h2>
                <p className="text-[13px] text-muted-foreground">{t.modelLead}</p>
              </div>
            )}
            <ModelSetup
              setup={setup}
              runtime={settings.runtime}
              chosenLabel={view.kind === "first-run" ? t.chosen : t.inUse}
              onChoose={chooseRuntime}
              onCheck={checkAgain}
              onError={setError}
            />
            {view.kind === "first-run" ? (
              // The button starts the Runtime the settings hold, so it is on only when that one is installed, or for the
              // Gemini API has a key; "Dùng Codex" in its block changes which one (CodeRabbit on #17).
              <Button
                className="w-fit"
                disabled={!setup || !runtimeReady(settings.runtime, setup)}
                onClick={() => setView({ kind: "new" })}
              >
                {t.startWith(runtimeName(settings.runtime))}
              </Button>
            ) : (
              <div className="flex flex-col gap-3">
                <h2 className="text-lg font-semibold">{t.languageTitle}</h2>
                <div className="flex items-center justify-between rounded-md border bg-card px-4 py-3">
                  <span className="text-[13px] font-medium">{t.languageRow}</span>
                  <div className="flex rounded-md border p-0.5">
                    {(["vi", "en"] as const).map((l) => (
                      <button
                        key={l}
                        type="button"
                        aria-pressed={settings.language === l}
                        onClick={() => chooseLanguage(l)}
                        className={
                          settings.language === l
                            ? "cursor-pointer rounded-sm bg-foreground px-2.5 py-1 text-xs font-semibold text-background"
                            : "cursor-pointer rounded-sm px-2.5 py-1 text-xs text-muted-foreground"
                        }
                      >
                        {l.toUpperCase()}
                      </button>
                    ))}
                  </div>
                </div>
              </div>
            )}
          </div>
        </section>
      )}

      {error && (
        <div
          role="alert"
          className="fixed bottom-5 left-1/2 z-50 -translate-x-1/2 rounded-md border border-destructive bg-card px-4 py-2.5 text-[13px]"
        >
          <span className="font-semibold text-destructive">{t.error}: </span>
          {error}
          <button type="button" className="ml-3 cursor-pointer text-muted-foreground" onClick={() => setError("")}>
            {t.close}
          </button>
        </div>
      )}
    </div>
  )
}

function App() {
  // The saved language is read before anything is shown, so a choice made on screen is never overwritten by the first
  // read (CodeRabbit on #17).
  const [language, setLanguage] = useState<Language | null>(null)

  useEffect(() => {
    void api
      .settings()
      .then((s) => setLanguage(s.language === "en" ? "en" : "vi"))
      .catch(() => setLanguage("vi"))
  }, [])

  if (!language) return null

  return (
    <StringsProvider language={language}>
      <Shell language={language} onLanguage={setLanguage} />
    </StringsProvider>
  )
}

export { App }
