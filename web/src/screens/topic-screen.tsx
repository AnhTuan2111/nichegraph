import { useEffect, useMemo, useState } from "react"

import { AnswerPanel } from "@/components/answer-panel"
import { Composer, type RuntimeID } from "@/components/composer"
import { EntityPanel, TypeChip } from "@/components/entity-panel"
import { RunsMenu, type Progress } from "@/components/runs-menu"
import * as api from "@/data/api"
import { GraphView } from "@/graph/graph-view"
import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

// Screens 03 to 08 (Figma section "2 Topic" and "4 Run errors"): the header with the Topic's title and figures, the
// type filters, the Runs menu at the right, the graph filling the pane over a dotted background, the node panel at the
// right when a node is selected, a banner when Voz does not answer, and the composer floating at the bottom. The latest
// Run's answer stands at the left over the graph (screens 03c and 04c, issue #52).
function TopicScreen({
  topicID,
  version,
  progress,
  runtime,
  setup,
  onAsk,
  onRuntime,
  onSettings,
}: {
  topicID: number
  version: number
  progress: Map<number, Progress>
  runtime: string
  setup: api.Setup | null
  onAsk: (question: string) => Promise<boolean>
  onRuntime: (id: RuntimeID) => void
  onSettings: () => void
}) {
  const t = useStrings()
  const [topic, setTopic] = useState<api.TopicDetail | null>(null)
  const [graph, setGraph] = useState<api.Graph>({ nodes: [], links: [] })
  const [selected, setSelected] = useState<api.Node | null>(null)
  // The entity whose claims are in the graph's data. Deselecting keeps it, so the claims are hidden rather than removed
  // and the layout does not reheat (#37); selecting another entity replaces it.
  const [expanded, setExpanded] = useState<string | null>(null)
  const selectedEntity =
    selected?.kind === "entity"
      ? selected.id
      : selected
        ? (graph.links?.find((l) => l.source === selected.id)?.target ?? null)
        : null
  if (selectedEntity && selectedEntity !== expanded) setExpanded(selectedEntity)
  const [entity, setEntity] = useState<api.EntityDetail | null>(null)
  // Claims start hidden as a type: the graph draws only the selected entity's claims until the "Ý kiến" chip is on.
  const [hidden, setHidden] = useState<Set<string>>(new Set(["claim"]))

  // version grows with every Run event, so the figures and the graph follow a Run as it stores batches.
  useEffect(() => {
    let live = true
    void api.getTopic(topicID).then((d) => live && setTopic(d))
    void api.graph(topicID).then((g) => live && setGraph(g))
    return () => {
      live = false
    }
  }, [topicID, version])

  // The entity the selection belongs to: the selected entity, or the entity of the selected claim.
  const entityRef = !selected
    ? undefined
    : selected.kind === "entity"
      ? selected.ref
      : graph.nodes?.find((n) => n.id === graph.links?.find((l) => l.source === selected.id)?.target)?.ref

  useEffect(() => {
    if (entityRef === undefined) return
    let live = true
    void api.entity(entityRef).then((e) => live && setEntity(e))
    return () => {
      live = false
    }
  }, [entityRef, version])

  const types = useMemo(() => {
    const counts = new Map<string, { node: api.Node; count: number }>()
    for (const n of graph.nodes ?? []) {
      const c = counts.get(n.type) ?? { node: n, count: 0 }
      c.count++
      counts.set(n.type, c)
    }
    return [...counts.entries()]
  }, [graph])

  const runs = topic?.runs ?? []
  const latest = runs[0]
  const latestProgress = latest ? progress.get(latest.id) : undefined
  const runNumber = runs.length

  // The answer: the stored one once the Run has written it, the pieces sent so far while it is being written.
  const answered = Boolean(latest?.answered || latestProgress?.answered)
  const answerText = latest?.answered ? latest.answer : (latestProgress?.answer ?? "")
  const answerSources = latest?.answered ? (latest.sources ?? []) : (latestProgress?.sources ?? [])
  const answerStopped = !answered && (latest?.status === "failed" || Boolean(latestProgress?.failed))
  const writing = !answered && !answerStopped && latest?.status === "running"
  const showAnswer = Boolean(latest) && (answered || answerSources.length > 0 || answerText !== "")
  let answerStatus = writing ? t.writing : answerStopped ? t.stopped : ""
  if (latest?.answered) {
    answerStatus = t.answerMeta(answerSources.length, Math.max(1, Math.round((latest.answeredAt - latest.startedAt) / 1000)))
  }

  let runLabel = ""
  if (latest) {
    if (latestProgress?.failed && latestProgress.sourceBusy) runLabel = t.sourceDown(runNumber)
    else if (latest.status === "running" && latestProgress && !answered) runLabel = `${t.runShort(runNumber)}: ${t.answering}`
    else if (latest.status === "running" && latestProgress) {
      const [tDone, tTotal] = latestProgress.threads
      runLabel = `${t.runShort(runNumber)}: ${tTotal ? t.buildingGraph(tDone, tTotal) : t.postsCount(latestProgress.posts)}`
    } else if (latest.status === "failed") runLabel = `${t.runShort(runNumber)}: ${t.stopped}`
    else runLabel = `${t.runShort(runNumber)}: ${t.postsCount(topic?.posts ?? 0)}`
  }

  const empty = (graph.nodes ?? []).length === 0
  const typeName = (node: api.Node) => (node.type === "claim" ? t.claims : t.typeLabel(node.type, node.typeName))

  return (
    <section className="relative flex min-w-0 flex-1 flex-col overflow-hidden bg-background bg-[radial-gradient(circle,var(--border)_1px,transparent_1px)] bg-size-[16px_16px]">
      <header className="relative z-10 flex items-start justify-between gap-4 px-5 pt-10">
        <div className="flex min-w-0 flex-col gap-3">
          <div className="flex min-w-0 items-baseline gap-2">
            <h1 className="truncate text-[15px] font-semibold">{topic?.title}</h1>
            <span className="shrink-0 text-xs text-muted-foreground">
              {topic && topic.posts > 0 ? t.posts(topic.posts) : t.noPostsYet}
            </span>
            {topic && topic.authors > 0 && (
              <span className="shrink-0 text-xs text-muted-foreground">{t.people(topic.authors)}</span>
            )}
          </div>
          {!empty && (
            <div className="flex flex-wrap gap-2">
              {types.map(([type, { node, count }]) => (
                <TypeChip
                  key={type}
                  node={node}
                  label={typeName(node)}
                  count={count}
                  on={!hidden.has(type)}
                  onToggle={() =>
                    setHidden((h) => {
                      const next = new Set(h)
                      if (next.has(type)) next.delete(type)
                      else next.add(type)
                      return next
                    })
                  }
                />
              ))}
            </div>
          )}
          {latestProgress?.sourceBusy && (
            <div className="flex w-fit items-center gap-2 rounded-md border border-primary bg-card px-3 py-2 text-[13px]">
              <span className="size-[7px] rounded-full bg-primary" />
              {t.sourceBusy}
            </div>
          )}
        </div>
        {latest && <RunsMenu runs={runs} progress={progress} label={runLabel} />}
      </header>

      <div className="relative min-h-0 flex-1">
        {empty ? (
          <p
            className={cn(
              "absolute inset-0 flex items-center justify-center text-[13px] text-muted-foreground",
              showAnswer && "pl-[440px]",
            )}
          >
            {showAnswer ? t.graphAfterAnswer : t.graphSoon}
          </p>
        ) : (
          <GraphView
            graph={graph}
            hiddenTypes={hidden}
            selected={selected?.id ?? null}
            expanded={expanded}
            adLabel={t.adShort}
            onSelect={setSelected}
          />
        )}
        {showAnswer && latest && (
          <div className="pointer-events-none absolute top-3 bottom-24 left-5 z-10 flex">
            <div className="pointer-events-auto flex max-h-full">
              <AnswerPanel
                question={latest.question}
                text={answerText}
                sources={answerSources}
                status={answerStatus}
                live={writing}
                empty={answered && answerText.trim() === ""}
              />
            </div>
          </div>
        )}
        {/* Only the loaded entity that matches the selection is shown, never the one before it (CodeRabbit on #17). */}
        {selected && entity && entity.id === entityRef && (
          <div className="absolute top-10 right-5 bottom-24 z-10 flex motion-safe:animate-slide-in">
            <EntityPanel
              // The panel opens its first Claim when it mounts, so it mounts again once the Entity's first Claims arrive
              // during a Run (CodeRabbit on #42).
              key={`${entity.id}:${selected.kind === "claim" ? selected.ref : ""}:${(entity.claims ?? []).length > 0}`}
              entity={entity}
              claimId={selected.kind === "claim" ? selected.ref : undefined}
              typeLabel={t.typeLabel(entity.type, entity.typeName)}
              onClose={() => setSelected(null)}
            />
          </div>
        )}
      </div>

      <div className="pointer-events-none absolute right-0 bottom-6 left-0 z-10 flex justify-center px-6">
        <div className="pointer-events-auto w-full max-w-[640px]">
          <Composer
            placeholder={t.askMore}
            runtime={runtime}
            setup={setup}
            disabled={topic?.going}
            onSubmit={onAsk}
            onRuntime={onRuntime}
            onSettings={onSettings}
          />
        </div>
      </div>
    </section>
  )
}

export { TopicScreen }
