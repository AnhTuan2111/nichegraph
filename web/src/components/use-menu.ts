import { useEffect, useRef, useState, type KeyboardEvent } from "react"

// A menu button as the WAI-ARIA menu-button pattern describes it (https://www.w3.org/WAI/ARIA/apg/patterns/menu-button/):
// opening moves focus to the first item that can be used, the arrow keys move between items, Escape closes the menu and
// gives focus back to the button, and a click outside closes it (CodeRabbit on #17).
export function useMenu<T extends HTMLElement>() {
  const [open, setOpen] = useState(false)
  const root = useRef<T>(null)
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)

  const items = () =>
    [...(menu.current?.querySelectorAll<HTMLButtonElement>('[role^="menuitem"]') ?? [])].filter((b) => !b.disabled)

  useEffect(() => {
    if (!open) return
    items()[0]?.focus()

    const outside = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    // Escape closes the menu wherever focus is, the composer's text box included, and gives focus back to the button.
    const escape = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape") return
      e.preventDefault()
      setOpen(false)
      button.current?.focus()
    }
    document.addEventListener("mousedown", outside)
    document.addEventListener("keydown", escape)
    return () => {
      document.removeEventListener("mousedown", outside)
      document.removeEventListener("keydown", escape)
    }
  }, [open])

  const onMenuKeyDown = (e: KeyboardEvent) => {
    const list = items()
    const at = list.indexOf(document.activeElement as HTMLButtonElement)
    if (e.key === "ArrowDown") {
      e.preventDefault()
      list[(at + 1) % list.length]?.focus()
    } else if (e.key === "ArrowUp") {
      e.preventDefault()
      list[(at - 1 + list.length) % list.length]?.focus()
    } else if (e.key === "Home") {
      e.preventDefault()
      list[0]?.focus()
    } else if (e.key === "End") {
      e.preventDefault()
      list[list.length - 1]?.focus()
    }
  }

  return { open, setOpen, root, button, menu, onMenuKeyDown }
}
