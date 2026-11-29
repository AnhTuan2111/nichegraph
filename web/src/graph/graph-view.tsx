import ForceGraph3D, { type ForceGraph3DInstance, type LinkObject, type NodeObject } from "3d-force-graph"
import { createElement, useEffect, useLayoutEffect, useRef } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { forceCollide, forceX, forceY, forceZ } from "d3-force-3d"
import * as THREE from "three"

import type { Graph, Link, Node } from "@/data/api"
import { nodeLook } from "@/graph/node-icons"

// The Topic's graph, drawn as the approved draft (.tmp/preview-3d/source/src/app.js, owner, 2026-11-28): each node an
// icon sprite in its type's colour with a black outline and a hard shadow, its name under it, the selected node in a
// blue ring, everything but the selected entity and its claims dimmed, claim labels only
// around the selected entity, advertising claims linked by a dashed line, no particles on the links. Labels grow with
// the zoom up to a set size and fade out when too small.

const BG = "#0A0A0F"
const LABEL_MAX_PX = { entity: 18, claim: 15 }
const LABEL_FADE_PX: [number, number] = [7, 10]
const MAX_CLAIM_LABELS = 6
// How much of a node, its label and its links is left when it is not linked to the selection (Figma screen 04: 15%).
const DIM = 0.15
// A link's colour at DIM over the background, since 3d-force-graph gives every link one opacity.
const DIM_LINK = "#1B1B25"

type GraphNode = Node & {
  x?: number
  y?: number
  z?: number
  entityId?: string
  __icon?: THREE.Sprite
  __ring?: THREE.Sprite
  __label?: THREE.Sprite
  __labelOn?: boolean
  __dim?: boolean
  // The icon's opacity fades towards this every frame (#37).
  __alpha?: number
  fx?: number
  fy?: number
  fz?: number
}

type GraphLink = Omit<Link, "source" | "target"> & {
  source: string | GraphNode
  target: string | GraphNode
  __mat?: THREE.LineDashedMaterial
}

// An ad link joins a claim to its entity, so it stays lit only when that claim is in the focus (the selected entity and
// its claims), and fades like the nodes otherwise.
const adLinkOpacity = (l: GraphLink, focus: Set<string> | null) => {
  const source = typeof l.source === "string" ? l.source : l.source.id
  return !focus || focus.has(source) ? 0.9 : DIM
}

const cssVar = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim() || "#9A9AB0"

const textures = new Map<string, THREE.Texture>()

// Draws the node's Phosphor icon into a canvas: the shadow offset right and down, a black outline made by stamping the
// icon in black around its edge, then the icon in its colour.
function iconTexture(n: GraphNode): THREE.Texture {
  const look = nodeLook(n)
  const key = `${n.type}|${n.icon}|${n.color}|${n.shadow}|${n.ad}`
  const cached = textures.get(key)
  if (cached) return cached

  const canvas = document.createElement("canvas")
  canvas.width = canvas.height = 160
  const ctx = canvas.getContext("2d")!
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  textures.set(key, texture)

  const svg = (color: string) =>
    renderToStaticMarkup(createElement(look.icon, { weight: "fill", size: 120, color }))
  const image = (color: string) =>
    new Promise<HTMLImageElement>((resolve) => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg(color))}`
    })

  void Promise.all([
    image(cssVar(look.shadow === "primary" ? "--primary" : "--secondary")),
    image("#000000"),
    image(cssVar(`--icon-${look.color}`)),
  ]).then(([shadow, ink, fill]) => {
    ctx.drawImage(shadow, 21, 21)
    for (let a = 0; a < Math.PI * 2; a += Math.PI / 8) ctx.drawImage(ink, 14 + Math.cos(a) * 3, 14 + Math.sin(a) * 3)
    ctx.drawImage(fill, 14, 14)
    texture.needsUpdate = true
  })

  return texture
}

function ringTexture(): THREE.Texture {
  const cached = textures.get("ring")
  if (cached) return cached
  const canvas = document.createElement("canvas")
  canvas.width = canvas.height = 128
  const ctx = canvas.getContext("2d")!
  ctx.strokeStyle = cssVar("--secondary")
  ctx.lineWidth = 6
  ctx.beginPath()
  ctx.arc(64, 64, 58, 0, Math.PI * 2)
  ctx.stroke()
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  textures.set("ring", texture)
  return texture
}

function labelSprite(text: string, weight: number, color: string, height: number): THREE.Sprite {
  const px = 56
  const font = `${weight} ${px}px "Be Vietnam Pro"`
  const canvas = document.createElement("canvas")
  const ctx = canvas.getContext("2d")!
  ctx.font = font
  canvas.width = Math.ceil(ctx.measureText(text).width) + 28
  canvas.height = px + 30
  ctx.font = font
  ctx.textBaseline = "middle"
  ctx.lineJoin = "round"
  ctx.lineWidth = 12
  ctx.strokeStyle = BG
  ctx.strokeText(text, 14, canvas.height / 2)
  ctx.fillStyle = color
  ctx.fillText(text, 14, canvas.height / 2)
  const texture = new THREE.CanvasTexture(canvas)
  texture.colorSpace = THREE.SRGBColorSpace
  const sprite = new THREE.Sprite(new THREE.SpriteMaterial({ map: texture, depthWrite: false, transparent: true }))
  sprite.userData = { aspect: canvas.width / canvas.height, base: height }
  sprite.scale.set((canvas.width / canvas.height) * height, height, 1)
  return sprite
}

// Sizes are twice the draft's: a real Topic has many more nodes than the draft's dozen, so the frame is wider and the
// draft's sizes drew icons a few pixels across (seen on the first real Run, 2026-11-29).
function nodeSize(n: GraphNode): number {
  if (n.kind === "claim") return 4.4 + Math.min(n.authors, 20) * 0.24
  return 9.6 + Math.min(n.posts, 40) * 0.16
}

// Entities linked to nothing stay near but apart, so the frame and the centre are set by the linked nodes.
function linkedNodes(all: GraphNode[], links: GraphLink[]): GraphNode[] {
  const linked = new Set<string>()
  for (const l of links) {
    linked.add(typeof l.source === "string" ? l.source : l.source.id)
    linked.add(typeof l.target === "string" ? l.target : l.target.id)
  }
  return (linked.size > 0 ? all.filter((n) => linked.has(n.id)) : all).filter((n) => n.x !== undefined)
}

// The centre of the graph: the mean position of its linked nodes, the point the view turns around (#34).
function graphCentre(all: GraphNode[], links: GraphLink[]): THREE.Vector3 {
  const nodes = linkedNodes(all, links)
  const c = new THREE.Vector3()
  for (const n of nodes) c.add(new THREE.Vector3(n.x ?? 0, n.y ?? 0, n.z ?? 0))
  return nodes.length > 0 ? c.divideScalar(nodes.length) : c
}

// How long the camera takes to travel, and its ease: bl00d.money's fitTo, a 1,100 ms d3-zoom transition with
// d3.easeCubicInOut (#37).
const FLY_MS = 1100
const easeCubicInOut = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2)

// How fast a node's opacity follows its target: bl00d.money's `n.al += (tg - n.al) * Math.min(1, dt * 4)` (#37).
const FADE_PER_SECOND = 4

type CameraGoal = { position: THREE.Vector3; target: THREE.Vector3 }

// The whole graph in view, from the direction the camera looks from: the linked nodes within the 95th percentile of
// their distance from the centre, since a real Topic has a few nodes far out and framing them all left the rest a few
// pixels across (first real Run, 2026-11-29).
// Only the nodes in sight count: the claims kept in the data but hidden after deselecting would pull the centre towards
// their entity and push the others out of the frame (CodeRabbit on #38).
function overview(fg: ForceGraph3DInstance, shown: (n: GraphNode) => boolean): CameraGoal | null {
  const all = (fg.graphData().nodes as GraphNode[]).filter(shown)
  const ids = new Set(all.map((n) => n.id))
  const id = (e: string | GraphNode) => (typeof e === "string" ? e : e.id)
  const links = (fg.graphData().links as GraphLink[]).filter((l) => ids.has(id(l.source)) && ids.has(id(l.target)))
  const nodes = linkedNodes(all, links)
  if (nodes.length === 0) return null
  const c = graphCentre(all, links)
  const reach = nodes
    .map((n) => c.distanceTo(new THREE.Vector3(n.x ?? 0, n.y ?? 0, n.z ?? 0)))
    .sort((a, b) => a - b)[Math.floor((nodes.length - 1) * 0.95)]!
  const camera = fg.camera() as THREE.PerspectiveCamera
  const fov = (camera.fov * Math.PI) / 180
  const d = Math.max((reach / Math.tan(fov / 2)) * 0.9, 80)
  const dir = camera.position.clone().sub(c).normalize()
  return { position: c.clone().addScaledVector(dir, d), target: c }
}

export type GraphViewProps = {
  graph: Graph
  hiddenTypes: Set<string>
  selected: string | null
  /** The entity whose claims are drawn; the others' claims are left out unless the claim type is shown. */
  expanded: string | null
  adLabel: string
  onSelect: (node: Node | null) => void
}

function GraphView({ graph, hiddenTypes, selected, expanded, adLabel, onSelect }: GraphViewProps) {
  const element = useRef<HTMLDivElement>(null)
  const instance = useRef<ForceGraph3DInstance | null>(null)
  const pendingFit = useRef(false)
  // Starts a camera move; set once the graph exists (#37).
  const fly = useRef<(goal: CameraGoal, ms?: number) => void>(() => undefined)
  const wasSelected = useRef(false)
  // Which nodes are in sight, as the last restyle set them; the overview frames only those.
  const inSight = useRef<(n: GraphNode) => boolean>(() => true)
  // The claims that carry a label; read again when a claim's object is made after the selection changed.
  const labelled = useRef<Set<string>>(new Set())
  // The selection as last styled: an object made after it (a claim of a newly expanded entity) starts ringed or dimmed
  // as the rest (CodeRabbit on #17).
  const styled = useRef<{ ringed: Set<string>; focus: Set<string> | null }>({ ringed: new Set(), focus: null })
  const state = useRef({ selected, hiddenTypes, onSelect, adLabel })
  useLayoutEffect(() => {
    state.current = { ...state.current, selected, hiddenTypes, onSelect, adLabel }
  })

  // The graph is made once; data, filters and the selection are pushed into it.
  useEffect(() => {
    const el = element.current!
    const fg = new ForceGraph3D(el, { controlType: "orbit" })
      .backgroundColor("rgba(0,0,0,0)")
      .showNavInfo(false)
      .nodeId("id")
      .linkOpacity(0.7)
      .nodeLabel((n: NodeObject) => {
        const g = n as GraphNode
        return g.kind === "claim" && !g.__labelOn ? `${g.name} · ${g.ad ? state.current.adLabel : g.authors}` : ""
      })
      .onNodeHover((n) => {
        el.style.cursor = n ? "pointer" : "default"
      })
      .onNodeClick((n) => state.current.onSelect(n as GraphNode))
      .onBackgroundClick(() => state.current.onSelect(null))
    instance.current = fg

    fg.cameraPosition({ x: 0, y: 0, z: 230 })

    // Frames the graph once its first layout settles, keeping the direction the camera looks from (the draft's
    // fitView).
    fg.onEngineStop(() => {
      if (!pendingFit.current) return
      pendingFit.current = false
      const goal = overview(fg, inSight.current)
      if (goal) fly.current(goal)
    })

    // The camera's moves are the app's own rather than three-render-objects' tween, which turns the view in a third of
    // the time it takes to travel: position and the point looked at go together on bl00d.money's ease. The orbit
    // controls look at their target, so leaving it there keeps the view turning around it afterwards. Grabbing the
    // view stops the move (#37).
    const controls = fg.controls() as unknown as {
      target: THREE.Vector3
      addEventListener: (type: string, listener: () => void) => void
    }
    let move: { from: CameraGoal; to: CameraGoal; start: number; ms: number } | null = null
    controls.addEventListener("start", () => {
      move = null
    })
    fly.current = (goal, ms = FLY_MS) => {
      const camera = fg.camera() as THREE.PerspectiveCamera
      move = {
        from: { position: camera.position.clone(), target: controls.target.clone() },
        to: goal,
        start: performance.now(),
        ms,
      }
    }


    // A Claim pushes the others away gently: clicking an Entity adds its Claims, and with an Entity's full charge they
    // shoved the whole graph aside (owner, 2026-11-30: "bớt nhạy đi"; #29).
    const charge = fg.d3Force("charge") as unknown as { strength: (f: (n: GraphNode) => number) => void } | undefined
    charge?.strength((n) => (n.kind === "claim" ? -20 : -110))
    // Keeps icons and the labels under them from landing on one another (the draft's d3-force collide); the radius
    // makes room for a label as wide as a few icons.
    fg.d3Force("collide", forceCollide((n: GraphNode) => nodeSize(n) * 2.4))
    // A gentle pull to the centre keeps entities linked to nothing near the rest instead of flung out by the charge,
    // as the "center force" of Obsidian's graph view does.
    fg.d3Force("x", forceX(0).strength(0.1))
    fg.d3Force("y", forceY(0).strength(0.1))
    fg.d3Force("z", forceZ(0).strength(0.1))
    fg.cooldownTime(3500)
    // More friction and a quicker cool-down than d3's defaults (0.4 and 0.0228, about 300 ticks), so a change settles
    // in about 135 ticks with less swing; measured on the Tam Đảo Topic, the nodes already there move half as far when
    // an Entity is clicked (#29).
    fg.d3VelocityDecay(0.7).d3AlphaDecay(0.05)
    const link = fg.d3Force("link") as unknown as { distance: (f: (l: GraphLink) => number) => void } | undefined
    link?.distance((l) => (l.kind === "claim" ? 22 : 60))

    const resize = () => fg.width(el.clientWidth).height(el.clientHeight)
    const observer = new ResizeObserver(resize)
    observer.observe(el)

    let frame = 0
    let last = performance.now()
    const position = new THREE.Vector3()
    const updateLabels = (now: number) => {
      const camera = fg.camera() as THREE.PerspectiveCamera
      const dt = Math.min(0.1, (now - last) / 1000)
      last = now

      if (move) {
        const t = Math.min(1, (now - move.start) / move.ms)
        const e = easeCubicInOut(t)
        camera.position.lerpVectors(move.from.position, move.to.position, e)
        controls.target.lerpVectors(move.from.target, move.to.target, e)
        camera.lookAt(controls.target)
        if (t === 1) move = null
      }

      const k = el.clientHeight / (2 * Math.tan((camera.fov * Math.PI) / 360))
      for (const n of fg.graphData().nodes as GraphNode[]) {
        if (n.__icon) {
          const goal = n.__dim ? DIM : 1
          n.__alpha = (n.__alpha ?? goal) + (goal - (n.__alpha ?? goal)) * Math.min(1, dt * FADE_PER_SECOND)
          n.__icon.material.opacity = n.__alpha
        }
        const label = n.__label
        if (!label) continue
        label.getWorldPosition(position)
        const d = position.distanceTo(camera.position) || 1
        const natural = (label.userData.base * k) / d
        const h = (Math.min(natural, LABEL_MAX_PX[n.kind === "claim" ? "claim" : "entity"]) * d) / k
        label.scale.set(label.userData.aspect * h, h, 1)
        const [lo, hi] = LABEL_FADE_PX
        const alpha = Math.max(0, Math.min(1, (natural - lo) / (hi - lo))) * (n.__alpha ?? 1)
        label.material.opacity = alpha
        label.visible = Boolean(n.__labelOn) && alpha > 0
      }
      frame = requestAnimationFrame(updateLabels)
    }
    frame = requestAnimationFrame(updateLabels)

    return () => {
      cancelAnimationFrame(frame)
      observer.disconnect()
      fg._destructor()
      instance.current = null
    }
  }, [])

  // Filters, selection and dimming, also applied when new data arrives (the claims of a newly expanded entity come in
  // after the selection changed).
  const restyle = useRef<(fg: ForceGraph3DInstance) => GraphNode | undefined>(() => undefined)
  useLayoutEffect(() => {
    restyle.current = (fg) => {
      const nodes = fg.graphData().nodes as GraphNode[]
      const byId = new Map(nodes.map((n) => [n.id, n]))
      const end = (e: string | GraphNode) => (typeof e === "string" ? byId.get(e) : e)
      // Claims are already left out of the data unless shown (above), so the type filter hides only entity types.
      const typeKey = (n?: GraphNode) => (n && n.kind !== "claim" ? n.type : "")
      const selectedNode = selected ? byId.get(selected) : undefined
      const focusEntity = selectedNode?.kind === "claim" ? selectedNode.entityId : selectedNode?.id

      // Only the selected entity and its claims stay lit; every other node fades, the entities linked to it too: Tam
      // Đảo is linked to most of a Topic about it, so keeping its neighbours lit dimmed almost nothing (owner,
      // 2026-11-29).
      const focus = new Set<string>()
      if (focusEntity) {
        focus.add(focusEntity)
        for (const n of nodes) if (n.kind === "claim" && n.entityId === focusEntity) focus.add(n.id)
      }

      // Only the selected entity's most backed claims are labelled: a place with dozens of claims would bury the graph
      // under their words (first real Run, 2026-11-29); the rest show their text on hover.
      const topClaims = new Set(
        nodes
          .filter((n) => n.kind === "claim" && focusEntity !== undefined && n.entityId === focusEntity)
          .sort((a, b) => b.authors - a.authors)
          .slice(0, MAX_CLAIM_LABELS)
          .map((n) => n.id),
      )
      if (selected) topClaims.add(selected)
      labelled.current = topClaims
      styled.current = {
        ringed: new Set([selected, focusEntity].filter((id): id is string => Boolean(id))),
        focus: focusEntity ? focus : null,
      }

      for (const n of nodes) {
        if (!n.__icon) continue
        const isSelected = n.id === selected || n.id === focusEntity
        n.__ring!.visible = isSelected
        if (n.kind === "claim") n.__labelOn = topClaims.has(n.id) || n.id === selected
        n.__dim = focusEntity ? !focus.has(n.id) : false
        n.__label!.material.depthTest = !isSelected
        n.__label!.renderOrder = isSelected ? 10 : 0
      }
      // Ad links are drawn by linkThreeObject (below), which replaces the default line, so linkColor never reaches them.
      for (const l of fg.graphData().links as GraphLink[]) {
        if (l.__mat) l.__mat.opacity = adLinkOpacity(l, styled.current.focus)
      }

      // With nothing selected, the last expanded entity's claims stay in the data but out of sight: removing them would
      // change the data and reheat the whole layout, which pushed every node about on deselecting (owner, 2026-11-30;
      // #37).
      const claimsHidden = !selectedNode && hiddenTypes.has("claim")
      const shown = (n?: GraphNode) => !hiddenTypes.has(typeKey(n)) && !(claimsHidden && n?.kind === "claim")
      inSight.current = shown
      fg.nodeVisibility((n: NodeObject) => shown(n as GraphNode))
        .linkVisibility((l: LinkObject) => {
          const gl = l as GraphLink
          return shown(end(gl.source)) && shown(end(gl.target))
        })
        .linkColor((l: LinkObject) => {
          const gl = l as GraphLink
          // Only the selected entity's claim links stay lit; the rest fade with the nodes they join (Figma screen 04).
          if (focusEntity && !(gl.kind === "claim" && end(gl.target)?.id === focusEntity)) return DIM_LINK
          if (gl.kind === "claim") {
            const claim = end(gl.source)
            if (claim?.id === selected) return "#E8192C"
            if (claim?.ad) return "#4A4A5A"
            return claim?.entityId === focusEntity ? "#C8C8D2" : "#5A5A6E"
          }
          return "#6A6A80"
        })
        .linkWidth((l: LinkObject) => {
          const gl = l as GraphLink
          return gl.kind === "claim" && end(gl.source)?.id === selected ? 0.6 : 0
        })

      // The selected entity is pinned where it is, so it stays in the middle of the view while its claims bloom and the
      // layout moves around it (d3-force's fixed positions, fx/fy/fz, as 3d-force-graph's fix-dragged-nodes example
      // pins a node); the one pinned before is let go.
      for (const n of nodes) {
        const pin = n.id === focusEntity
        if (pin && n.fx === undefined) {
          n.fx = n.x
          n.fy = n.y
          n.fz = n.z
        } else if (!pin && n.fx !== undefined) {
          n.fx = n.fy = n.fz = undefined
        }
      }

      return selectedNode
    }
  })

  const showAllClaims = !hiddenTypes.has("claim")

  // New data replaces the graph; nodes keep their positions when they are still there. Claims are drawn only around the
  // expanded entity, unless the claim type is shown: a real Topic has a few dozen claims, most hung on the place the
  // question is about, and drawing them all piled them into one spot (owner, 2026-11-29). Leaving them out of the data,
  // not only hiding them, keeps them out of the layout too, as 3d-force-graph's expandable-nodes example prunes
  // collapsed subtrees (example/expandable-nodes/index.html).
  useEffect(() => {
    const fg = instance.current
    if (!fg) return
    const previous = new Map((fg.graphData().nodes as GraphNode[]).map((n) => [n.id, n]))
    const entityOfClaim = new Map<string, string>()
    for (const l of graph.links ?? []) if (l.kind === "claim") entityOfClaim.set(l.source, l.target)

    const shown = (n: Node) => n.kind !== "claim" || showAllClaims || entityOfClaim.get(n.id) === expanded
    const nodes: GraphNode[] = (graph.nodes ?? []).filter(shown).map((n) => {
      // A claim that appears blooms out of its entity rather than from the origin.
      const old = previous.get(n.id) ?? previous.get(entityOfClaim.get(n.id) ?? "")
      const jitter = previous.has(n.id) ? 0 : 4
      return {
        ...n,
        x: old?.x === undefined ? undefined : old.x + (Math.random() - 0.5) * jitter,
        y: old?.y === undefined ? undefined : old.y + (Math.random() - 0.5) * jitter,
        z: old?.z === undefined ? undefined : old.z + (Math.random() - 0.5) * jitter,
        entityId: entityOfClaim.get(n.id),
        // A node that was already drawn keeps its opacity, so its fade carries on (CodeRabbit on #38).
        __alpha: previous.get(n.id)?.__alpha,
      }
    })
    const ids = new Set(nodes.map((n) => n.id))
    const links: GraphLink[] = (graph.links ?? [])
      .filter((l) => ids.has(l.source) && ids.has(l.target))
      .map((l) => ({ ...l }))
    const claimsById = new Map(nodes.filter((n) => n.kind === "claim").map((n) => [n.id, n]))
    const isAdLink = (l: GraphLink) => {
      const s = typeof l.source === "string" ? l.source : l.source.id
      return l.kind === "claim" && Boolean(claimsById.get(s)?.ad)
    }

    fg.nodeThreeObject((obj: NodeObject) => {
      const n = obj as GraphNode
      const size = nodeSize(n)
      const group = new THREE.Group()
      const icon = new THREE.Sprite(new THREE.SpriteMaterial({ map: iconTexture(n), transparent: true }))
      icon.scale.set(size, size, 1)
      group.add(icon)
      const ring = new THREE.Sprite(new THREE.SpriteMaterial({ map: ringTexture(), transparent: true, depthWrite: false }))
      ring.scale.set(size * 1.45, size * 1.45, 1)
      ring.visible = styled.current.ringed.has(n.id)
      n.__dim = styled.current.focus ? !styled.current.focus.has(n.id) : false
      n.__alpha ??= n.__dim ? DIM : 1
      icon.material.opacity = n.__alpha
      group.add(ring)
      const isClaim = n.kind === "claim"
      const text = isClaim ? `${n.name} · ${n.ad ? state.current.adLabel : n.authors}` : n.name
      const label = labelSprite(text, isClaim ? 500 : 700, n.ad ? "#9A9AB0" : "#F5F5F7", isClaim ? 6.4 : 8.8)
      label.center.set(0.5, 1)
      label.position.set(0, -size * 0.62, 0)
      group.add(label)
      n.__icon = icon
      n.__ring = ring
      n.__label = label
      n.__labelOn = !isClaim || labelled.current.has(n.id)
      return group
    })
      .linkThreeObject((obj: LinkObject) => {
        const l = obj as GraphLink
        if (!isAdLink(l)) return null as unknown as THREE.Object3D
        const material = new THREE.LineDashedMaterial({
          color: "#9A9AB0",
          dashSize: 1.6,
          gapSize: 1.4,
          transparent: true,
          opacity: adLinkOpacity(l, styled.current.focus),
        })
        l.__mat = material
        return new THREE.Line(new THREE.BufferGeometry(), material)
      })
      .linkPositionUpdate((line: THREE.Object3D, { start, end }: { start: THREE.Vector3Like; end: THREE.Vector3Like }, obj: LinkObject) => {
        if (!isAdLink(obj as GraphLink)) return false
        const l = line as THREE.Line
        l.geometry.setFromPoints([new THREE.Vector3(start.x, start.y, start.z), new THREE.Vector3(end.x, end.y, end.z)])
        l.computeLineDistances()
        return true
      })
    // Labels are drawn into canvases, so the font must be loaded first or the canvas falls back to a serif.
    let live = true
    void document.fonts.load('700 56px "Be Vietnam Pro"').then(() => {
      if (!live) return
      fg.graphData({ nodes, links })

      // The first data is framed once its layout settles (onEngineStop, above). The layout runs on animation frames,
      // which the system web view pauses while the window is hidden, so a timer would frame nodes not yet placed.
      restyle.current(fg)
      if (previous.size === 0 && nodes.length > 0) pendingFit.current = true
    })
    return () => {
      live = false
    }
  }, [graph, expanded, showAllClaims])

  useEffect(() => {
    const fg = instance.current
    if (!fg) return
    const selectedNode = restyle.current(fg)

    // Flies towards the selection, far enough to see its claims bloom around it, but keeps looking at the centre of the
    // graph, so the view still turns around that centre afterwards rather than around the node: the orbit controls take
    // the point looked at as their target (three-render-objects, cameraPosition). The camera goes to the far side of the
    // node from the centre, which puts the node in front of it in the middle of the view (owner, 2026-11-30; #34).
    if (selectedNode && selectedNode.x !== undefined) {
      const camera = fg.camera() as THREE.PerspectiveCamera
      const node = new THREE.Vector3(selectedNode.x, selectedNode.y ?? 0, selectedNode.z ?? 0)
      const centre = graphCentre(fg.graphData().nodes as GraphNode[], fg.graphData().links as GraphLink[])
      const distance = 170
      // A node at the centre (the place a Topic is about often is) keeps the direction the camera looks from.
      const away = node.distanceTo(centre) > 1 ? node.clone().sub(centre) : camera.position.clone().sub(centre)
      fly.current({ position: node.clone().addScaledVector(away.normalize(), distance), target: centre })
    } else if (!selectedNode && wasSelected.current) {
      // Deselecting only pulls the camera back to the whole graph, as bl00d.money's fitTo does when the focus is
      // cleared (#37).
      const goal = overview(fg, inSight.current)
      if (goal) fly.current(goal)
    }
    wasSelected.current = Boolean(selectedNode)
  }, [selected, hiddenTypes, graph, expanded])

  return <div ref={element} className="absolute inset-0" />
}

export { GraphView }
