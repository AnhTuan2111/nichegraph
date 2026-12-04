// The one data layer (issue #6, "The front end"): every screen reads and writes through these functions. In the desktop
// app they call the Wails bindings of internal/app (generated into src/bindings by `wails3 generate bindings`); a
// website version would put another implementation behind the same functions.
import { Browser, Events } from "@wailsio/runtime"

import * as service from "@/bindings/github.com/AnhTuan2111/nichegraph/internal/app/service"
import type {
  EntityDetail,
  GeminiKey,
  Graph,
  Search,
  Settings,
  Setup,
  Topic,
  TopicDetail,
} from "@/bindings/github.com/AnhTuan2111/nichegraph/internal/app/models"

export type { EntityDetail, GeminiKey, Graph, Search, Settings, Setup, Topic, TopicDetail }
export type { AnswerSource, Claim, Link, Node, Post, Run } from "@/bindings/github.com/AnhTuan2111/nichegraph/internal/app/models"

/** A Run's progress, as internal/run sends it (run.Event). */
export type RunEvent = {
  topic_id: number
  run_id: number
  step:
    | "check"
    | "plan"
    | "index"
    | "answer"
    | "answered"
    | "search"
    | "read"
    | "pick"
    | "model"
    | "extract"
    | "done"
    | "failed"
  done?: number
  total?: number
  posts?: number
  message?: string
  /** A piece of the answer as the model writes it (step "answer"). */
  text?: string
  /** The threads the answer cites, sent once before its text (step "answer"). */
  sources?: { number: number; thread_id: number; title: string; link: string; posted_at: number }[]
}

export const listTopics = async (): Promise<Topic[]> => (await service.ListTopics()) ?? []
export const startTopic = (question: string): Promise<Topic> => service.StartTopic(question)
export const getTopic = (id: number): Promise<TopicDetail> => service.GetTopic(id)
export const deleteTopic = (id: number): Promise<void> => service.DeleteTopic(id)
export const ask = (topicID: number, question: string): Promise<void> => service.Ask(topicID, question)
export const graph = (topicID: number): Promise<Graph> => service.Graph(topicID)
export const entity = (id: number): Promise<EntityDetail> => service.Entity(id)
export const searches = async (runID: number): Promise<Search[]> => (await service.Searches(runID)) ?? []
export const setup = (): Promise<Setup> => service.Setup()
export const settings = (): Promise<Settings> => service.Settings()
export const saveSettings = (s: Settings): Promise<void> => service.SaveSettings(s)
export const saveGeminiKey = (key: string): Promise<GeminiKey> => service.SaveGeminiKey(key)
export const deleteGeminiKey = (): Promise<void> => service.DeleteGeminiKey()

/** Calls back with every Run event until the returned function is called. */
export function onRunEvent(callback: (e: RunEvent) => void): () => void {
  return Events.On("run", (event) => callback(event.data as RunEvent))
}

/** Opens a link in the person's browser, not in the app's window. */
export function openLink(url: string): void {
  void Browser.OpenURL(url)
}
