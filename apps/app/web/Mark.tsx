/** Placeholder mark until the product has a name: a lens over a dot. */
export function Mark({ size = 28 }: { size?: number }) {
  return (
    <span
      aria-label="Home"
      className="inline-flex shrink-0 items-center justify-center rounded-[6px] bg-fg-1 text-panel shadow-solid"
      style={{ width: size, height: size }}
    >
      <svg viewBox="0 0 20 20" width={size * 0.62} height={size * 0.62} aria-hidden>
        <rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="currentColor" strokeWidth="2.4" />
        <circle cx="12.5" cy="10" r="1.6" fill="currentColor" />
      </svg>
    </span>
  )
}
