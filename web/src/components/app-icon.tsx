import type { Icon } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

// The Figma icons (Icon/terminal-window, Icon/key, ...) are Phosphor's fill weight in a token colour, outlined in black
// and cast as a hard shadow 1.5px right and down in another token colour (docs/design-system.md, icon-style memory).
type Tone = "primary" | "secondary"

const shadow: Record<Tone, string> = {
  primary: "[filter:drop-shadow(0_0_0.5px_black)_drop-shadow(1.5px_1.5px_0_var(--primary))]",
  secondary: "[filter:drop-shadow(0_0_0.5px_black)_drop-shadow(1.5px_1.5px_0_var(--secondary))]",
}

function AppIcon({
  icon: IconComponent,
  size = 18,
  shadowTone = "secondary",
  className,
}: {
  icon: Icon
  size?: number
  shadowTone?: Tone
  className?: string
}) {
  return (
    <IconComponent
      weight="fill"
      size={size}
      aria-hidden="true"
      className={cn("shrink-0 text-primary", shadow[shadowTone], className)}
    />
  )
}

export { AppIcon }
