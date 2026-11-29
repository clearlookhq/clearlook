import { forwardRef, useId, useLayoutEffect, useRef, useState, type InputHTMLAttributes, type ReactNode } from 'react'
import { cn } from './cn'

/* ─────────────────────────────────────────────────────────
 * CONTROLS
 * One size rule for every small control (from the control sheet):
 *   content 14 · container 16 · hit area 24 (40 on touch)
 * Unchecked controls are raised paper. Checked ones are solid
 * ink (checkbox, radio) or accent (switch). The glyph inside
 * fades and scales in, never pops.
 * ───────────────────────────────────────────────────────── */

const Check = () => (
  <svg viewBox="0 0 16 16" className="size-[11px]" fill="none" aria-hidden>
    <path d="M3.5 8.4 6.6 11.3 12.5 4.8" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
)

type ToggleProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'type' | 'size'> & { label?: ReactNode; hint?: ReactNode }

function Field({ id, label, hint, children }: { id: string; label?: ReactNode; hint?: ReactNode; children: ReactNode }) {
  if (!label) return <>{children}</>
  return (
    <div className="flex items-start gap-2.5">
      <span className="mt-[2px] flex">{children}</span>
      <label htmlFor={id} className="flex flex-col select-none">
        <span className="text-base text-fg-1">{label}</span>
        {hint && <span className="text-sm text-fg-3">{hint}</span>}
      </label>
    </div>
  )
}

export const Checkbox = forwardRef<HTMLInputElement, ToggleProps>(function Checkbox({ label, hint, className, id, ...rest }, ref) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <Field id={fid} label={label} hint={hint}>
      <span className={cn('hit relative inline-flex size-4 shrink-0', className)}>
        <input ref={ref} id={fid} type="checkbox" className="peer absolute inset-0 z-10 m-0 appearance-none rounded-[5px] focus-visible:outline-offset-2" {...rest} />
        <span
          aria-hidden
          className={cn(
            'pointer-events-none inline-flex size-4 items-center justify-center rounded-[5px] bg-raised text-fg-on-solid shadow-control',
            'transition-[background-color,box-shadow] duration-[var(--dur-1)] ease-[var(--ease-out)]',
            'peer-hover:peer-not-checked:shadow-[var(--shadow-control-hover)]',
            'peer-checked:bg-fg-1 peer-checked:shadow-solid dark:peer-checked:bg-fg-2',
            'peer-disabled:opacity-45',
            '[&>svg]:scale-25 [&>svg]:opacity-0 [&>svg]:[filter:blur(2px)] [&>svg]:transition-[scale,opacity,filter] [&>svg]:duration-[var(--dur-2)] [&>svg]:ease-[var(--ease-out)]',
            'peer-checked:[&>svg]:scale-100 peer-checked:[&>svg]:opacity-100 peer-checked:[&>svg]:[filter:blur(0)]',
          )}
        >
          <Check />
        </span>
      </span>
    </Field>
  )
})

export const Radio = forwardRef<HTMLInputElement, ToggleProps>(function Radio({ label, hint, className, id, ...rest }, ref) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <Field id={fid} label={label} hint={hint}>
      <span className={cn('hit relative inline-flex size-4 shrink-0', className)}>
        <input ref={ref} id={fid} type="radio" className="peer absolute inset-0 z-10 m-0 appearance-none rounded-full" {...rest} />
        <span
          aria-hidden
          className={cn(
            'pointer-events-none inline-flex size-4 items-center justify-center rounded-full bg-surface text-fg-on-solid shadow-control',
            'transition-[background-color,box-shadow] duration-[var(--dur-1)] ease-[var(--ease-out)]',
            'peer-hover:peer-not-checked:shadow-[var(--shadow-control-hover)]',
            'peer-checked:bg-fg-3 peer-checked:shadow-solid',
            'peer-disabled:opacity-45',
            '[&>svg]:scale-25 [&>svg]:opacity-0 [&>svg]:transition-[scale,opacity] [&>svg]:duration-[var(--dur-2)] [&>svg]:ease-[var(--ease-out)]',
            'peer-checked:[&>svg]:scale-100 peer-checked:[&>svg]:opacity-100',
          )}
        >
          <Check />
        </span>
      </span>
    </Field>
  )
})

/* ─────────────────────────────────────────────────────────
 * SWITCH (AlignUI 2.0 shape, our colours)
 * A 38 × 24 squircle track (radius 6) with a full-height
 * 19 × 24 knob (radius 6). The track has a 1px rim one shade
 * darker than its fill and a hairline inner shade at the
 * bottom; the knob carries six soft layered shadows.
 * sm is the same drawing at 16 high for dense rows.
 * ───────────────────────────────────────────────────────── */

const KNOB_SHADOW =
  '0 1px 3px -1.5px oklch(0.28 0 0/0.16),0 5px 5px -2.5px oklch(0.28 0 0/0.08),0 12px 6px -6px oklch(0.28 0 0/0.02),0 16px 8px -8px oklch(0.28 0 0/0.01),0 0 0 1px oklch(0.28 0 0/0.04),inset 0 -0.5px 0.5px oklch(0.28 0 0/0.08)'

export const Switch = forwardRef<HTMLInputElement, ToggleProps & { size?: 'sm' | 'md' }>(function Switch(
  { label, hint, className, id, size = 'md', ...rest },
  ref,
) {
  const auto = useId()
  const fid = id ?? auto
  const md = size === 'md'
  return (
    <Field id={fid} label={label} hint={hint}>
      <span className={cn('hit relative inline-flex shrink-0', md ? 'h-6 w-[38px]' : 'h-4 w-[26px]', className)}>
        <input ref={ref} id={fid} type="checkbox" role="switch" className={cn('peer absolute inset-0 z-10 m-0 appearance-none', md ? 'rounded-[6px]' : 'rounded-[4px]')} {...rest} />
        {/* track */}
        <span
          aria-hidden
          className={cn(
            'pointer-events-none absolute inset-0 bg-[var(--neutral-5)] dark:bg-[var(--neutral-6)]',
            md ? 'rounded-[6px]' : 'rounded-[4px]',
            'shadow-[0_0_0_1px_var(--neutral-7),inset_0_-0.5px_0.5px_oklch(0.28_0_0/0.08)] dark:shadow-[0_0_0_1px_var(--neutral-8)]',
            'transition-[background-color,box-shadow] duration-[var(--dur-2)] ease-[var(--ease-out)]',
            'peer-checked:bg-accent peer-checked:shadow-[0_0_0_1px_var(--accent-hover),inset_0_-0.5px_0.5px_oklch(0.28_0_0/0.08)]',
            'peer-hover:peer-not-checked:bg-[var(--neutral-6)] dark:peer-hover:peer-not-checked:bg-[var(--neutral-7)]',
            'peer-hover:peer-checked:bg-accent-hover',
            'peer-disabled:opacity-45',
          )}
        />
        {/* knob: full height, slides on a soft spring curve, stretches a touch while pressed */}
        <span
          aria-hidden
          style={{ boxShadow: KNOB_SHADOW }}
          className={cn(
            'pointer-events-none absolute top-0 left-0 h-full bg-[oklch(1_0_0)] dark:bg-[oklch(0.97_0_0)]',
            md ? 'w-[19px] rounded-[6px]' : 'w-[13px] rounded-[4px]',
            'origin-left transition-[translate,width] duration-[var(--dur-3)] ease-[cubic-bezier(0.32,0.72,0,1)] motion-reduce:transition-none',
            md ? 'peer-checked:translate-x-[19px] peer-active:w-[22px] peer-checked:peer-active:translate-x-[16px]' : 'peer-checked:translate-x-[13px] peer-active:w-[15px] peer-checked:peer-active:translate-x-[11px]',
          )}
        />
      </span>
    </Field>
  )
})

/* ─────────────────────────────────────────────────────────
 * SLIDER (AlignUI 2.0 shape, our colours)
 * A 40px bar (radius 8) with the label inside on the left and
 * the value on the right. The fill is one step darker and ends
 * in an 8 × 24 white handle. Faint 3px dots mark the steps.
 * The fill never covers less than the label, so the label
 * always sits on the fill. A native range input on top keeps
 * keyboard, screen readers and touch working.
 * ───────────────────────────────────────────────────────── */

export function Slider({
  label,
  value,
  onChange,
  min = 0,
  max = 100,
  step = 1,
  format = (n: number) => `${Math.round(n)}%`,
  dots = 8,
  className,
}: {
  label: string
  value: number
  onChange: (n: number) => void
  min?: number
  max?: number
  step?: number
  format?: (n: number) => string
  /** how many step dots to draw on the empty part */
  dots?: number
  className?: string
}) {
  const labelRef = useRef<HTMLSpanElement>(null)
  const [minFill, setMinFill] = useState(96)
  const [active, setActive] = useState(false)
  useLayoutEffect(() => {
    const el = labelRef.current
    if (!el) return
    const ro = new ResizeObserver(() => setMinFill(el.offsetWidth + 34))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const pct = (value - min) / (max - min)
  const inputRef = useRef<HTMLInputElement>(null)
  // pointer x → value, measured from where the fill can start (after the label)
  const fromPointer = (e: React.PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    const end = e.clientX - r.left + 6 // the handle sits 6px inside the fill end
    const t = Math.min(1, Math.max(0, (end - minFill) / (r.width - minFill)))
    const raw = min + t * (max - min)
    onChange(Math.min(max, Math.max(min, Math.round(raw / step) * step)))
  }
  const fill = `calc(${minFill}px + (100% - ${minFill}px) * ${pct})`
  return (
    <div
      className={cn('group/slider relative h-10 w-full cursor-ew-resize touch-none overflow-hidden rounded-[6px] bg-surface select-none', className)}
      style={{ ['--fill' as string]: fill }}
      onPointerDown={(e) => {
        e.preventDefault() // keep focus on the range input so arrow keys keep working
        e.currentTarget.setPointerCapture(e.pointerId)
        setActive(true)
        inputRef.current?.focus({ preventScroll: true })
        fromPointer(e)
      }}
      onPointerMove={(e) => active && fromPointer(e)}
      onPointerUp={() => setActive(false)}
      onPointerCancel={() => setActive(false)}
    >
      {/* step dots */}
      <div className="pointer-events-none absolute inset-x-4 top-1/2 flex -translate-y-1/2 justify-between">
        {Array.from({ length: dots + 1 }, (_, i) => (
          <span key={i} className="size-[3px] rounded-full bg-fg-1 opacity-[0.17]" />
        ))}
      </div>
      {/* fill */}
      <div
        className={cn(
          'pointer-events-none absolute inset-y-0 left-0 rounded-[6px] bg-pressed dark:bg-[var(--neutral-5)]',
          'transition-[background-color] duration-[var(--dur-1)] group-hover/slider:bg-[var(--neutral-5)] dark:group-hover/slider:bg-[var(--neutral-6)]',
          !active && 'transition-[width,background-color] duration-[var(--dur-2)] ease-[var(--ease-out)]',
        )}
        style={{ width: 'var(--fill)' }}
      >
        {/* handle */}
        <span
          className={cn(
            'absolute top-2 right-[4px] h-6 w-2 rounded-full bg-[oklch(1_0_0)] dark:bg-[oklch(0.97_0_0)]',
            'shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_1px_2px_oklch(0_0_0/0.06),0_2px_4px_-1px_oklch(0_0_0/0.08)]',
            'origin-center transition-[scale] duration-[var(--dur-1)] ease-[var(--ease-out)]',
            active && 'scale-y-[1.12]',
          )}
        />
      </div>
      <span ref={labelRef} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-base font-medium tracking-[-0.006em] text-fg-3 transition-colors group-focus-within/slider:text-fg-2">
        {label}
      </span>
      <span
        className={cn(
          'tabular pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-base font-medium tracking-[-0.006em] transition-colors',
          active ? 'text-fg-1' : 'text-fg-3',
        )}
      >
        {format(value)}
      </span>
      <input
        type="range"
        aria-label={label}
        aria-valuetext={format(value)}
        min={min}
        max={max}
        step={step}
        value={value}
        ref={inputRef}
        onChange={(e) => onChange(Number(e.target.value))}
        className="pointer-events-none absolute inset-0 m-0 h-full w-full appearance-none opacity-0"
      />
      <span className="pointer-events-none absolute inset-0 rounded-[6px] ring-focus ring-offset-0 group-has-[input:focus-visible]/slider:ring-2" />
    </div>
  )
}

/* ── Text input ─────────────────────────────────────────── */

export const Input = forwardRef<
  HTMLInputElement,
  InputHTMLAttributes<HTMLInputElement> & { leading?: ReactNode; trailing?: ReactNode; inputSize?: 'md' | 'lg' }
>(function Input({ leading, trailing, inputSize = 'md', className, ...rest }, ref) {
  return (
    <label
      className={cn(
        'group flex items-center gap-2 bg-raised text-fg-1 shadow-control',
        'transition-[box-shadow] duration-[var(--dur-1)] ease-[var(--ease-out)]',
        'hover-fine:not-focus-within:shadow-[var(--shadow-control-hover)]',
        'focus-within:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)]',
        inputSize === 'md' ? 'h-8 rounded-md px-2.5' : 'h-10 rounded-lg px-3',
        className,
      )}
    >
      {leading && <span className="flex text-fg-4 [&_svg]:size-4">{leading}</span>}
      <input
        ref={ref}
        className={cn(
          'min-w-0 flex-1 bg-transparent outline-none placeholder:text-fg-4',
          // 16px on touch so iOS never zooms
          'text-base [@media(pointer:coarse)]:text-[16px]',
        )}
        {...rest}
      />
      {trailing && <span className="flex text-fg-4">{trailing}</span>}
    </label>
  )
})

