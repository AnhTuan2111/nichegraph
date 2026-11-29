import { createContext, useContext, type ReactNode } from "react"

import { viTypeLabels } from "@/graph/type-labels"

// The interface's words in Vietnamese and English (Settings, "Ngôn ngữ giao diện"). The Vietnamese is the Figma text.
const vi = {
  newTopic: "+ Chủ đề mới",
  recent: "Gần đây",
  settings: "Cài đặt",
  help: "Trợ giúp",
  reportBug: "Báo lỗi",
  askTitle: "Bạn muốn tìm hiểu gì?",
  askNew: "Hỏi một câu để mở chủ đề mới",
  askMore: "Hỏi thêm về chủ đề này",
  search: "Tìm",
  noPostsYet: "chưa có bài viết",
  graphSoon: "Graph hiện dần khi đọc xong những bài đầu tiên.",
  posts: (n: number) => `${n} bài viết`,
  people: (n: number) => `${n} người`,
  runLabel: (n: number, date: string) => `Lần ${n}, ${date}`,
  runShort: (n: number) => `Lần ${n}`,
  postsOf: (done: number, total: number) => `${done}/${total} bài`,
  postsCount: (n: number) => `${n} bài`,
  running: "đang chạy",
  stopped: "dừng",
  stoppedAt: (n: number, step: string) => `Lần ${n}: dừng ở bước ${step}`,
  waitingSource: (n: number) => `Lần ${n}: chờ Arctic Shift`,
  steps: {
    plan: "Lập kế hoạch",
    search: "Đọc Reddit",
    flag: "Đánh dấu quảng cáo",
    extract: "Rút ý từ bài viết",
    merge: "Gộp vào graph",
  },
  stepMeta: {
    plan: (subs: number, queries: number) => `${subs} subreddit, ${queries} truy vấn`,
    batch: (done: number, total: number) => `lô ${done}/${total}`,
    errorAt: (n: number, total: number) => `lỗi ở lô ${n}/${total}`,
  },
  sourceBusy: "Arctic Shift đang quá tải, nhiều lần tìm bị từ chối.",
  close: "Đóng",
  mentionedBy: "người nhắc tới",
  postsLabel: "bài viết",
  newestPost: "bài mới nhất",
  claims: "Ý kiến",
  // An Entity type's name: the Vietnamese one, or the Figma variant's English name for a type that has none.
  typeLabel: (key: string, name: string) => viTypeLabels[key] ?? name,
  postsAbout: (claim: string) => `Bài viết về “${claim}”`,
  openPost: "Mở bài gốc",
  replyTo: (who: string, to: string) => `u/${who} trả lời u/${to}`,
  ad: "Quảng cáo",
  adShort: "quảng cáo",
  firstRunTitle: "Chọn model để bắt đầu",
  firstRunLead: "Cần ít nhất một model dùng được. Sau này đổi lại trong Cài đặt.",
  settingsTitle: "Cài đặt",
  modelTitle: "Model",
  modelLead: "Mỗi lần tìm gọi model qua cách bạn chọn, bằng tài khoản và key của bạn trên máy này.",
  claudeLead: "Chạy lệnh claude trên máy này, dùng gói Claude bạn đang đăng nhập.",
  codexLead: "Chạy lệnh codex trên máy này, dùng gói ChatGPT bạn đang đăng nhập.",
  status: "Trạng thái",
  installed: "Đã cài",
  notInstalled: "Chưa cài",
  chosen: "Đã chọn",
  inUse: "Đang dùng",
  claudeNote: "Mỗi lần tìm dùng hạn mức của gói Claude.",
  codexNote: "Mỗi lần tìm dùng hạn mức của gói ChatGPT.",
  geminiLead: "Gọi Gemini qua API key tạo ở Google AI Studio.",
  minimise: "Thu nhỏ",
  maximise: "Phóng to",
  restore: "Thu về",
  closeWindow: "Đóng",
  noKey: "Chưa có key",
  keySaved: "Đã có key",
  keyRefused: "Key không dùng được",
  keyPlaceholder: "Dán key tạo ở Google AI Studio",
  saveKey: "Lưu",
  deleteKey: "Xoá key",
  getKey: "Lấy key ở Google AI Studio",
  installThenCheck: "Cài xong thì bấm Kiểm tra lại.",
  checkAgain: "Kiểm tra lại",
  copyCommand: "Chép lệnh",
  copied: "Đã chép",
  use: (name: string) => `Dùng ${name}`,
  startWith: (name: string) => `Bắt đầu với ${name}`,
  languageTitle: "Ngôn ngữ",
  languageRow: "Ngôn ngữ giao diện",
  modelSettings: "Cài đặt model",
  deleteTopic: "Xoá chủ đề",
  deleteTitle: "Xoá chủ đề này?",
  deleteBody: "Mọi bài viết, ý kiến và graph của chủ đề sẽ bị xoá khỏi máy này.",
  cancel: "Huỷ",
  delete: "Xoá",
  error: "Có lỗi",
}

type Strings = typeof vi

const en: Strings = {
  newTopic: "+ New topic",
  recent: "Recent",
  settings: "Settings",
  help: "Help",
  reportBug: "Report a bug",
  askTitle: "What do you want to know?",
  askNew: "Ask a question to start a topic",
  askMore: "Ask more about this topic",
  search: "Search",
  noPostsYet: "no posts yet",
  graphSoon: "The graph appears once the first posts are read.",
  posts: (n) => `${n} posts`,
  people: (n) => `${n} people`,
  runLabel: (n, date) => `Run ${n}, ${date}`,
  runShort: (n) => `Run ${n}`,
  postsOf: (done, total) => `${done}/${total} posts`,
  postsCount: (n) => `${n} posts`,
  running: "running",
  stopped: "stopped",
  stoppedAt: (n, step) => `Run ${n}: stopped at ${step}`,
  waitingSource: (n) => `Run ${n}: waiting for Arctic Shift`,
  steps: {
    plan: "Plan",
    search: "Read Reddit",
    flag: "Flag advertising",
    extract: "Take claims from posts",
    merge: "Merge into the graph",
  },
  stepMeta: {
    plan: (subs, queries) => `${subs} subreddits, ${queries} queries`,
    batch: (done, total) => `batch ${done}/${total}`,
    errorAt: (n, total) => `failed at batch ${n}/${total}`,
  },
  sourceBusy: "Arctic Shift is overloaded; many searches were refused.",
  close: "Close",
  mentionedBy: "people mention it",
  postsLabel: "posts",
  newestPost: "newest post",
  claims: "Claims",
  typeLabel: (_key, name) => name,
  postsAbout: (claim) => `Posts about “${claim}”`,
  openPost: "Open post",
  replyTo: (who, to) => `u/${who} replying to u/${to}`,
  ad: "Advertising",
  adShort: "advertising",
  firstRunTitle: "Choose a model to start",
  firstRunLead: "At least one model must work. You can change it later in Settings.",
  settingsTitle: "Settings",
  modelTitle: "Model",
  modelLead: "Each search calls the model the way you choose, with your own account and key on this machine.",
  claudeLead: "Runs claude on this machine, on the Claude plan you are signed in to.",
  codexLead: "Runs codex on this machine, on the ChatGPT plan you are signed in to.",
  status: "Status",
  installed: "Installed",
  notInstalled: "Not installed",
  chosen: "Chosen",
  inUse: "In use",
  claudeNote: "Each search uses your Claude plan's limits.",
  codexNote: "Each search uses your ChatGPT plan's limits.",
  geminiLead: "Calls Gemini with an API key made in Google AI Studio.",
  minimise: "Minimise",
  maximise: "Maximise",
  restore: "Restore",
  closeWindow: "Close",
  noKey: "No key",
  keySaved: "Key saved",
  keyRefused: "Key not accepted",
  keyPlaceholder: "Paste a key made in Google AI Studio",
  saveKey: "Save",
  deleteKey: "Delete key",
  getKey: "Get a key in Google AI Studio",
  installThenCheck: "Install it, then press Check again.",
  checkAgain: "Check again",
  copyCommand: "Copy",
  copied: "Copied",
  use: (name) => `Use ${name}`,
  startWith: (name) => `Start with ${name}`,
  languageTitle: "Language",
  languageRow: "Interface language",
  modelSettings: "Model settings",
  deleteTopic: "Delete topic",
  deleteTitle: "Delete this topic?",
  deleteBody: "Every post, claim and the graph of this topic will be deleted from this machine.",
  cancel: "Cancel",
  delete: "Delete",
  error: "Error",
}

export type Language = "vi" | "en"

const StringsContext = createContext<Strings>(vi)

export function StringsProvider({ language, children }: { language: Language; children: ReactNode }) {
  return <StringsContext value={language === "en" ? en : vi}>{children}</StringsContext>
}

export function useStrings(): Strings {
  return useContext(StringsContext)
}

/** Formats a Unix millisecond time as day/month, as the Figma screens show dates. */
export function dayMonth(ms: number): string {
  const d = new Date(ms)
  return `${d.getDate()}/${d.getMonth() + 1}`
}

/** Formats a Unix millisecond time as day/month/year. */
export function fullDate(ms: number): string {
  const d = new Date(ms)
  return `${d.getDate()}/${d.getMonth() + 1}/${d.getFullYear()}`
}
