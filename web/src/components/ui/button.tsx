import { cva, type VariantProps } from "class-variance-authority"
import type { ComponentProps } from "react"

import { cn } from "@/lib/utils"

// Figma "Button" (5:195): Default is primary with a hard secondary shadow 3px right and down, Outline and Destructive
// a 1.5px border, Ghost muted text. Padding 9px 18px (12px for Ghost), radius --radius, Be Vietnam Pro 14.
const buttonVariants = cva(
  "inline-flex shrink-0 cursor-pointer items-center justify-center gap-2 rounded-md text-sm whitespace-nowrap " +
    // Pressed, a button reacts at once and comes back on Apple's spring (#33): Default sinks into its shadow, the others
    // shrink a little, unless the system asks for reduced motion.
    "transition-[background-color,color,box-shadow,opacity,transform,scale,translate,filter] duration-[440ms] ease-spring " +
    "active:duration-75 disabled:pointer-events-none disabled:opacity-40",
  {
    variants: {
      variant: {
        default:
          "bg-primary px-[18px] py-[9px] font-semibold text-primary-foreground shadow-offset " +
          "hover:brightness-110 motion-safe:active:translate-x-px motion-safe:active:translate-y-px active:shadow-offset-sm",
        outline:
          "border-[1.5px] border-foreground px-[18px] py-[9px] font-semibold text-foreground hover:bg-muted " +
          "motion-safe:active:scale-[0.97]",
        ghost:
          "px-3 py-[9px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground " +
          "motion-safe:active:scale-[0.97]",
        destructive:
          "border-[1.5px] border-destructive px-[18px] py-[9px] font-semibold text-destructive hover:bg-muted " +
          "motion-safe:active:scale-[0.97]",
      },
    },
    defaultVariants: { variant: "default" },
  },
)

function Button({
  className,
  variant,
  type = "button",
  ...props
}: ComponentProps<"button"> & VariantProps<typeof buttonVariants>) {
  return <button type={type} className={cn(buttonVariants({ variant }), className)} {...props} />
}

export { Button, buttonVariants }
