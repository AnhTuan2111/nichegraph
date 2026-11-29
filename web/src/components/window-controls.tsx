import { Events, Window } from "@wailsio/runtime"
import { useEffect, useState, type CSSProperties, type ReactNode } from "react"

import { useStrings } from "@/i18n"
import { cn } from "@/lib/utils"

// The window has no system title bar (issue #31), so the app draws what it took away: a 32 px strip along the top that
// drags the window (Wails' `--wails-draggable: drag`, examples/frameless) and the minimise, maximise or restore, and
// close buttons in the top-right corner, 46 × 32 each with 10 px glyphs as Windows draws its own. Microsoft's title bar
// guidance asks for 32 px and for title bar elements to be "semi-transparent when the window is inactive"
// (learn.microsoft.com/windows/apps/design/basics/titlebar-design).

const drag = { "--wails-draggable": "drag" } as CSSProperties

function Glyph({ children }: { children: ReactNode }) {
  return (
    <svg width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" aria-hidden="true">
      {children}
    </svg>
  )
}

function CaptionButton({
  label,
  danger,
  onClick,
  children,
}: {
  label: string
  danger?: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className={cn(
        "flex h-8 w-[46px] items-center justify-center text-foreground transition-colors duration-100",
        danger ? "hover:bg-primary hover:text-primary-foreground" : "hover:bg-border",
      )}
    >
      {children}
    </button>
  )
}

function WindowControls() {
  const t = useStrings()
  const [maximised, setMaximised] = useState(false)
  const [focused, setFocused] = useState(true)

  useEffect(() => {
    // Queries and events come back on different channels, so a query's answer is kept only if no event came after it
    // was asked, and none after unmounting (CodeRabbit on #32).
    let maxEvents = 0
    let focusEvents = 0
    let live = true
    const askMaximised = () => {
      const asked = maxEvents
      void Window.IsMaximised().then((m) => live && asked === maxEvents && setMaximised(m))
    }
    const offs = [
      Events.On(Events.Types.Common.WindowMaximise, () => {
        maxEvents++
        setMaximised(true)
      }),
      Events.On(Events.Types.Common.WindowUnMaximise, () => {
        maxEvents++
        setMaximised(false)
      }),
      Events.On(Events.Types.Common.WindowRestore, () => {
        maxEvents++
        askMaximised()
      }),
      Events.On(Events.Types.Common.WindowFocus, () => {
        focusEvents++
        setFocused(true)
      }),
      Events.On(Events.Types.Common.WindowLostFocus, () => {
        focusEvents++
        setFocused(false)
      }),
    ]
    // The window may have lost focus before the listeners were set.
    askMaximised()
    const askedFocus = focusEvents
    void Window.IsFocused().then((f) => live && askedFocus === focusEvents && setFocused(f))
    return () => {
      live = false
      offs.forEach((off) => off())
    }
  }, [])

  return (
    <>
      <div aria-hidden="true" className="fixed inset-x-0 top-0 z-40 h-8" style={drag} />
      <div className={cn("fixed top-0 right-0 z-50 flex", !focused && "opacity-50")}>
        <CaptionButton label={t.minimise} onClick={() => void Window.Minimise()}>
          <Glyph>
            <path d="M0 5.5H10" />
          </Glyph>
        </CaptionButton>
        <CaptionButton label={maximised ? t.restore : t.maximise} onClick={() => void Window.ToggleMaximise()}>
          <Glyph>
            {maximised ? (
              <>
                <rect x="0.5" y="2.5" width="7" height="7" rx="1" />
                <path d="M2.5 2.5V1.5C2.5 0.95 2.95 0.5 3.5 0.5H8.5C9.05 0.5 9.5 0.95 9.5 1.5V6.5C9.5 7.05 9.05 7.5 8.5 7.5H7.5" />
              </>
            ) : (
              <rect x="0.5" y="0.5" width="9" height="9" rx="1" />
            )}
          </Glyph>
        </CaptionButton>
        <CaptionButton label={t.closeWindow} danger onClick={() => void Window.Close()}>
          <Glyph>
            <path d="M0.5 0.5L9.5 9.5M9.5 0.5L0.5 9.5" />
          </Glyph>
        </CaptionButton>
      </div>
    </>
  )
}

export { WindowControls }
