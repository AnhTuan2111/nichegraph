import { X } from "@phosphor-icons/react"
import { Fragment, useState } from "react"

import { NodeIcon } from "@/components/node-icon"
import type { NodeStyle } from "@/graph/node-icons"
import { openLink, type Claim, type EntityDetail, type Post } from "@/data/api"
import { dayMonth, fullDate, useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

// Figma "Type chip" (26:2532): a pill, card, 1px border, padding 5 10 5 8, gap 6; a 14px node icon, the type Medium 13,
// the count Regular 12 in muted-foreground. Off, it is dimmed: the filter hides that type from the graph.
function TypeChip({
  node,
  label,
  count,
  on,
  onToggle,
}: {
  node: NodeStyle
  label: string
  count: number
  on: boolean
  onToggle: () => void
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onToggle}
      className={cn(
        "press-row flex cursor-pointer items-center gap-1.5 rounded-full border bg-card py-[5px] pr-2.5 pl-2",
        !on && "opacity-40",
      )}
    >
      <NodeIcon node={node} size={14} />
      <span className="text-[13px] font-medium">{label}</span>
      <span className="text-xs text-muted-foreground">{count}</span>
    </button>
  )
}

function Stat({ value, label }: { value: string; label: string }) {
  // Figma "Stat" (5:256): muted, radius 6, padding 10 12, gap 2; the value Space Grotesk Bold 22, the label Regular 12.
  return (
    <div className="flex flex-1 flex-col gap-0.5 rounded-md bg-muted px-3 py-2.5">
      <span className="font-heading text-[22px] font-bold">{value}</span>
      <span className="text-xs text-muted-foreground">{label}</span>
    </div>
  )
}

function ClaimRow({
  text,
  count,
  ad,
  selected,
  onSelect,
}: {
  text: string
  count: string
  ad: boolean
  selected: boolean
  onSelect: () => void
}) {
  const t = useStrings()

  // Figma "Claim row" (5:234): padding 11 12, gap 10, radius 6; Selected is accent with a primary dot and SemiBold text,
  // Default a chart-4 dot, Ad a hollow muted dot, muted text and the dashed "Quảng cáo" badge.
  return (
    <button
      type="button"
      aria-expanded={selected}
      onClick={onSelect}
      className={cn(
        "flex w-full cursor-pointer items-center gap-2.5 rounded-md px-3 py-[11px] text-left",
        selected ? "bg-accent" : "hover:bg-muted",
      )}
    >
      <span
        className={cn(
          "size-2.5 shrink-0 rounded-full",
          ad ? "border-[1.5px] border-muted-foreground" : selected ? "bg-primary" : "bg-chart-4",
        )}
      />
      <span className={cn("flex-1 text-sm", selected && "font-semibold", ad && "text-muted-foreground")}>{text}</span>
      {ad ? (
        <span className="rounded-md border border-dashed border-muted-foreground px-2 py-0.5 text-[11px] font-medium text-muted-foreground">
          {t.ad}
        </span>
      ) : (
        <span className={cn("text-[13px]", selected ? "font-semibold" : "text-muted-foreground")}>{count}</span>
      )}
    </button>
  )
}

function PostCard({ post, parent }: { post: Post; parent?: Post }) {
  const t = useStrings()
  const meta = parent ? t.replyTo(post.author, parent.author) : `u/${post.author}, ${fullDate(post.postedAt)}`

  // Figma "Post card" (5:247): card, 1px border, radius 6, padding 12 14 14, gap 8; the meta Regular 12 with "Mở bài gốc"
  // SemiBold 12 in secondary, the text Regular 14 at 150%.
  return (
    <article className={cn("flex flex-col gap-2 rounded-md border bg-card px-3.5 pt-3 pb-3.5", post.ad && "opacity-70")}>
      <div className="flex items-center gap-2">
        <span className="flex-1 truncate text-xs text-muted-foreground">{meta}</span>
        <button
          type="button"
          onClick={() => openLink(post.link)}
          className="cursor-pointer text-xs font-semibold text-secondary hover:underline"
        >
          {t.openPost}
        </button>
      </div>
      <p className="line-clamp-6 text-sm leading-[1.5] whitespace-pre-line">{post.text}</p>
    </article>
  )
}

// Figma "Entity panel" (26:2691): 380px, card, 1px border, radius 8, padding 22 24 24, gap 20.
function EntityPanel({
  entity,
  claimId,
  typeLabel,
  onClose,
}: {
  entity: EntityDetail
  /** The claim selected on the graph, which the panel opens on; the panel can still select another. */
  claimId?: number
  typeLabel: string
  onClose: () => void
}) {
  const t = useStrings()
  const claims = entity.claims ?? []
  const posts = entity.posts ?? []
  const [selectedClaim, setSelectedClaim] = useState<number | null>(claimId ?? claims[0]?.id ?? null)

  const byID = new Map(posts.map((p) => [p.id, p]))
  const postsOf = (c: Claim) => (c.postIds ?? []).map((id) => byID.get(id)).filter((p) => p !== undefined)

  return (
    <aside className="flex max-h-full w-[380px] flex-col gap-5 overflow-y-auto rounded-lg border bg-card px-6 pt-[22px] pb-6 [&>*]:shrink-0">
      <div className="flex items-center justify-between">
        <span className="flex items-center gap-1.5 rounded-full border border-primary py-1 pr-2.5 pl-2">
          <NodeIcon node={entity} />
          <span className="text-xs font-semibold">{typeLabel}</span>
        </span>
        <button
          type="button"
          aria-label={t.close}
          onClick={onClose}
          className="flex size-[30px] cursor-pointer items-center justify-center rounded-md border text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <X size={12} weight="bold" aria-hidden="true" />
        </button>
      </div>

      <h2 className="line-clamp-2 font-heading text-[28px] leading-[1.15] font-bold">{entity.name}</h2>
      {entity.description && <p className="-mt-2 text-[13px] text-muted-foreground">{entity.description}</p>}

      <div className="flex gap-2">
        <Stat value={String(entity.authors)} label={t.mentionedBy} />
        <Stat value={String(entity.postCount)} label={t.postsLabel} />
        <Stat value={entity.newest ? dayMonth(entity.newest) : "-"} label={t.newestPost} />
      </div>

      {/* Figma "Entity panel", Sources=Under claim (frame 04b): the selected Claim's Posts open right under it, behind a
          2px primary line and their count, so clicking a Claim shows its sources where the eye is; clicking it again
          closes them. As bl00d.money lists each record's sources under it (#41). */}
      {claims.length > 0 && (
        <div className="flex flex-col gap-0.5">
          <span className="text-xs font-medium text-muted-foreground">{t.claims}</span>
          {claims.map((c) => {
            const open = c.id === selectedClaim
            const sources = open ? postsOf(c) : []
            return (
              <Fragment key={c.id}>
                <ClaimRow
                  text={c.text}
                  count={t.people(c.authors)}
                  ad={c.ad}
                  selected={open}
                  onSelect={() => setSelectedClaim(open ? null : c.id)}
                />
                {open && (
                  <div className="flex flex-col gap-2 border-l-2 border-primary pt-2 pb-2.5 pl-3 motion-safe:animate-slide-in">
                    <span className="text-xs font-medium text-muted-foreground">{t.postCount(sources.length)}</span>
                    {sources.map((p) => (
                      <PostCard key={p.id} post={p} parent={p.parentId ? byID.get(p.parentId) : undefined} />
                    ))}
                  </div>
                )}
              </Fragment>
            )
          })}
        </div>
      )}

      {/* An Entity with no Claims still shows the Posts it rests on. */}
      {claims.length === 0 && posts.length > 0 && (
        <div className="flex flex-col gap-2.5">
          {posts.map((p) => (
            <PostCard key={p.id} post={p} parent={p.parentId ? byID.get(p.parentId) : undefined} />
          ))}
        </div>
      )}
    </aside>
  )
}

export { EntityPanel, TypeChip }
