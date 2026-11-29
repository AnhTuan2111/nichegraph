import { cssColor, nodeLook } from "@/graph/node-icons"

// A graph node's icon outside the graph (type chips, the node panel), drawn as Figma's "Graph node" variants: the type's
// Phosphor icon filled with its --icon-* colour, outlined in black, with a hard shadow 1.5px right and down.
function NodeIcon({ type, icon, ad, size = 13 }: { type: string; icon: string; ad?: boolean; size?: number }) {
  const look = nodeLook(type, icon, ad)
  const Icon = look.icon
  const shadow = look.shadow === "primary" ? "var(--primary)" : "var(--secondary)"

  return (
    <Icon
      weight="fill"
      size={size}
      aria-hidden="true"
      className="shrink-0"
      style={{
        color: cssColor(look.color),
        filter: `drop-shadow(0 0 0.5px black) drop-shadow(1.5px 1.5px 0 ${shadow})`,
      }}
    />
  )
}

export { NodeIcon }
