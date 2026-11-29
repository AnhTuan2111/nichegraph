// d3-force-3d ships no types; the graph view uses its collide force (the draft's .tmp/preview-3d/source/src/app.js) and
// its positioning forces.
declare module "d3-force-3d" {
  import type { ForceFn, NodeObject } from "3d-force-graph"

  export function forceCollide<N extends NodeObject>(radius: (node: N) => number): ForceFn<NodeObject>

  type Positioning = ForceFn<NodeObject> & { strength: (s: number) => Positioning }

  export function forceX(x?: number): Positioning
  export function forceY(y?: number): Positioning
  export function forceZ(z?: number): Positioning
}
