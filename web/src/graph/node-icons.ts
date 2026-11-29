import * as Phosphor from "@phosphor-icons/react"
import type { Icon } from "@phosphor-icons/react"

// docs/design-system.md: "Graph node" is not a React component; each type maps to a Phosphor icon in the fill weight
// and an --icon-* colour that 3d-force-graph draws, with a hard shadow in the opposite token colour (Figma "Graph
// node", 6:472: Homestay is red on blue, Place blue on red). The model names each type's Phosphor icon in kebab-case
// (internal/runtime/prompts/extract.md); the colour is taken from the type's name, so a type keeps its colour.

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

const palette: IconColor[] = [
  "red",
  "blue",
  "orange",
  "sky",
  "magenta",
  "teal",
  "violet",
  "yellow",
  "cyan",
  "lime",
  "brown",
]

// Blue-ish fills take the primary (red) shadow, the rest the secondary (blue) one, as Homestay and Place do in Figma.
const coolColors = new Set<IconColor>(["blue", "sky", "violet", "cyan", "teal"])

export type NodeLook = { icon: Icon; color: IconColor; shadow: "primary" | "secondary" }

const pascal = (kebab: string) =>
  kebab
    .split("-")
    .filter(Boolean)
    .map((part) => part[0]!.toUpperCase() + part.slice(1))
    .join("")

const icons = Phosphor as unknown as Record<string, Icon | undefined>

/** The Phosphor icon for a kebab-case name, or a circle when the name is unknown. */
export function iconByName(name: string): Icon {
  return icons[pascal(name)] ?? icons[`${pascal(name)}Icon`] ?? Phosphor.Circle
}

function hash(s: string): number {
  let h = 0
  for (const c of s) h = (h * 31 + c.codePointAt(0)!) | 0
  return Math.abs(h)
}

/** How a node of the given type is drawn. Claims are a speech bubble; advertising claims are grey. */
export function nodeLook(type: string, icon: string, ad = false): NodeLook {
  if (type === "claim") {
    return { icon: Phosphor.ChatCenteredText, color: ad ? "grey" : "white", shadow: "primary" }
  }

  const color = palette[hash(type) % palette.length]!
  return { icon: iconByName(icon || "circle"), color, shadow: coolColors.has(color) ? "primary" : "secondary" }
}

/** The CSS colour of an --icon-* token. */
export function cssColor(color: IconColor): string {
  return `var(--icon-${color})`
}
