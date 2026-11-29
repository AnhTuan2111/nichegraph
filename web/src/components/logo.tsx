// Figma "Logo" (6:563): a speech bubble holding a small graph, with a hard primary shadow 2px right and down, and the
// wordmark in Unbounded SemiBold 19, letter spacing -1%. The bubble's paths are exported from Figma.
function Logo() {
  return (
    <div className="flex items-center gap-2.5">
      <svg width="32" height="32" viewBox="0 0 32 32" fill="none" aria-hidden="true">
        <path
          d="M5.6 3H26.4C28.65 3 30.4 4.75 30.4 7V19.4C30.4 21.65 28.65 23.4 26.4 23.4H14.4L8 29.8V23.4H5.6C3.35 23.4 1.6 21.65 1.6 19.4V7C1.6 4.75 3.35 3 5.6 3Z"
          className="fill-secondary stroke-black [filter:drop-shadow(2px_2px_0_var(--primary))]"
        />
        <path
          d="M19 18.5L23.5 12L14.5 8L8 16L19 18.5ZM14.5 8L19 18.5"
          strokeWidth="1.2"
          className="stroke-foreground"
        />
        <circle cx="8" cy="16" r="2" className="fill-foreground" />
        <circle cx="14.5" cy="8" r="2.5" className="fill-primary" />
        <circle cx="23.5" cy="12" r="2" className="fill-foreground" />
        <circle cx="19" cy="18.5" r="2" className="fill-foreground" />
      </svg>
      <span className="font-brand text-[19px] font-semibold tracking-[-0.01em] text-foreground">nichegraph</span>
    </div>
  )
}

export { Logo }
