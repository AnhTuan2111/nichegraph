import * as Phosphor from "@phosphor-icons/react"
import type { Icon } from "@phosphor-icons/react"

// docs/design-system.md: "Graph node" is not a React component. Each Entity type is a Figma "Graph node" variant
// (internal/nodetype, exported from component set 6:472): a Phosphor icon in the fill weight, an --icon-* colour that
// 3d-force-graph draws, and a hard shadow in the primary (red) or secondary (blue) colour. The back end sends the three
// with every node, so the interface draws a type as Figma does without a list of its own.

export type IconColor =
  | "red"
  | "blue"
  | "sky"
  | "magenta"
  | "violet"
  | "cyan"
  | "teal"
  | "lime"
  | "yellow"
  | "orange"
  | "brown"
  | "grey"
  | "white"

export type NodeLook = { icon: Icon; color: IconColor; shadow: "primary" | "secondary" }

const pascal = (kebab: string) =>
  kebab
    .split("-")
    .filter(Boolean)
    .map((part) => part[0]!.toUpperCase() + part.slice(1))
    .join("")

const icons = Phosphor as unknown as Record<string, Icon | undefined>

/** The Phosphor icon for a kebab-case name, or a hexagon (Figma's Other) when the name is unknown. */
export function iconByName(name: string): Icon {
  return icons[pascal(name)] ?? icons[`${pascal(name)}Icon`] ?? Phosphor.Hexagon
}

/** What a node carries to be drawn: the Entity's look from the back end, or a Claim. */
export type NodeStyle = { type: string; icon: string; color: string; shadow: string; ad?: boolean }

/** How a node is drawn. Claims are a speech bubble, white with the primary shadow; advertising claims are grey. */
export function nodeLook(n: NodeStyle): NodeLook {
  if (n.type === "claim") {
    return { icon: Phosphor.ChatCenteredText, color: n.ad ? "grey" : "white", shadow: "primary" }
  }

  return {
    icon: iconByName(n.icon || "hexagon"),
    color: (n.color || "grey") as IconColor,
    shadow: n.shadow === "primary" ? "primary" : "secondary",
  }
}

/** The CSS colour of an --icon-* token. */
export function cssColor(color: IconColor): string {
  return `var(--icon-${color})`
}
