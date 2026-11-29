import { forwardRef, type ButtonHTMLAttributes, type HTMLAttributes, type ReactNode } from 'react'
import { UserRound } from 'lucide-react'
import { cn } from './cn'

/* ── Button ─────────────────────────────────────────────── */

type ButtonVariant = 'primary' | 'accent' | 'secondary' | 'ghost' | 'inverse' | 'danger'
type ButtonSize = 'sm' | 'md' | 'lg'

const variants: Record<ButtonVariant, string> = {
  // blue solid: a lighter top, a darker rim, a lit inner edge (the "Execute workflow" button)
  primary: 'btn-solid btn-accent',
  // green solid with a darker rim and a tinted drop
  accent: 'btn-solid btn-accent',
  // paper: near white, hairline rim, bottom shade
  secondary: 'btn-paper',
  ghost: 'text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1',
  // the "Plan a convo" pill on the dark popover
  inverse: 'bg-inverse-raised text-inverse-fg shadow-[inset_0_0_0_1px_var(--inverse-line),inset_0_1px_0_oklch(1_0_0/0.05)] hover-fine:bg-inverse-hover',
  // orange to red solid
  danger: 'btn-solid btn-danger',
}
const sizes: Record<ButtonSize, string> = {
  sm: 'h-7 px-2.5 gap-1.5 text-sm rounded-[7px]',
  md: 'h-8 px-3.5 gap-2 text-base rounded-[6px]',
  lg: 'h-10 px-4 gap-2 text-md rounded-[8px]',
}

export type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant
  size?: ButtonSize
  pill?: boolean
  /** square icon-only button, same height as its size */
  square?: boolean
  /** turns off the press scale where motion would distract */
  static?: boolean
  leading?: ReactNode
  trailing?: ReactNode
}

/** our button's look, for an <a> that must look like a Button (a download, an outside link) */
export function buttonClass({ variant = 'secondary', size = 'md', leading = false, className }: { variant?: ButtonVariant; size?: ButtonSize; leading?: boolean; className?: string } = {}) {
  return cn(
    'press inline-flex shrink-0 items-center justify-center font-medium whitespace-nowrap select-none',
    variants[variant],
    sizes[size],
    leading && (size === 'sm' ? 'pl-2' : size === 'md' ? 'pl-2.5' : 'pl-3.5'),
    '[&>svg]:size-4 [&>svg]:opacity-80',
    className,
  )
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'secondary', size = 'md', pill, square, static: isStatic, leading, trailing, className, children, ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      className={cn(
        'inline-flex shrink-0 items-center justify-center font-medium whitespace-nowrap select-none',
        // solid and paper buttons go grey when disabled (index.css); the quiet ones fade
        'disabled:pointer-events-none',
        (variant === 'ghost' || variant === 'inverse') && 'disabled:opacity-45',
        !isStatic && 'press',
        variants[variant],
        sizes[size],
        pill && 'rounded-full',
        square && (size === 'sm' ? 'w-7 !px-0' : size === 'md' ? 'w-8 !px-0' : 'w-10 !px-0'),
        square && '[&_svg]:size-[18px] [&_svg]:shrink-0',
        // optical: icon side gets a little less padding
        leading && (size === 'sm' ? 'pl-2' : size === 'md' ? 'pl-2.5' : 'pl-3.5'),
        trailing && (size === 'sm' ? 'pr-2' : size === 'md' ? 'pr-2.5' : 'pr-3.5'),
        className,
      )}
      {...rest}
    >
      {leading && <span className="-my-1 inline-flex opacity-80 [&_svg]:size-4">{leading}</span>}
      {children}
      {trailing && <span className="-my-1 inline-flex opacity-70 [&_svg]:size-4">{trailing}</span>}
    </button>
  )
})

/* ── IconButton: label is required ─────────────────────── */

export const IconButton = forwardRef<
  HTMLButtonElement,
  ButtonHTMLAttributes<HTMLButtonElement> & { label: string; size?: 'sm' | 'md'; tone?: 'default' | 'inverse' }
>(function IconButton({ label, size = 'md', tone = 'default', className, children, ...rest }, ref) {
  return (
    <button
      ref={ref}
      aria-label={label}
      title={label}
      className={cn(
        'hit press inline-flex shrink-0 items-center justify-center rounded-sm',
        size === 'sm' ? 'size-6 [&_svg]:size-4' : 'size-8 [&_svg]:size-[18px]',
        tone === 'default' && 'text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1',
        tone === 'inverse' && 'text-inverse-fg-2 hover-fine:bg-inverse-hover hover-fine:text-inverse-fg',
        className,
      )}
      {...rest}
    >
      {children}
    </button>
  )
})

/* ── Small text things ──────────────────────────────────── */

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        'inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-2xs px-1',
        'bg-surface font-sans text-2xs font-medium text-fg-3 shadow-xs',
        className,
      )}
    >
      {children}
    </kbd>
  )
}

/** "Tasks 10": a quiet count that sits after a label */
export function Count({ children, className }: { children: ReactNode; className?: string }) {
  return <span className={cn('tabular font-normal text-fg-4', className)}>{children}</span>
}

type BadgeTone = 'neutral' | 'accent' | 'positive' | 'commit' | 'forecast' | 'danger'
const badgeTones: Record<BadgeTone, string> = {
  neutral: 'bg-surface text-fg-2 shadow-xs',
  accent: 'bg-accent-soft text-accent-text',
  positive: 'bg-positive-soft text-positive-text',
  commit: 'bg-commit-soft text-commit-text',
  forecast: 'bg-forecast-soft text-forecast-text',
  danger: 'bg-danger-soft text-danger-text',
}
export function Badge({
  tone = 'neutral',
  dot,
  children,
  className,
}: {
  tone?: BadgeTone
  dot?: boolean
  children: ReactNode
  className?: string
}) {
  return (
    <span
      className={cn(
        'inline-flex h-5 items-center gap-1.5 rounded-xs px-1.5 text-xs font-medium whitespace-nowrap',
        badgeTones[tone],
        className,
      )}
    >
      {dot && <span className="size-1.5 rounded-full bg-current" />}
      {children}
    </span>
  )
}

/** Live dot: pulses gently, still when motion is reduced */
export function LiveDot({ className }: { className?: string }) {
  return (
    <span className={cn('relative inline-flex size-2', className)}>
      <span className="absolute inset-0 animate-ping rounded-full bg-positive opacity-40 motion-reduce:hidden" />
      <span className="relative size-2 rounded-full bg-positive" />
    </span>
  )
}

/* ── Avatar ─────────────────────────────────────────────── */

const avatarSizes = { xs: 'size-4 text-[8px]', sm: 'size-5 text-[10px]', md: 'size-6 text-xs', lg: 'size-8 text-sm', xl: 'size-10 text-base' }

export function Avatar({
  src,
  name,
  size = 'md',
  square,
  anonymous,
  className,
}: {
  src?: string
  name: string
  size?: keyof typeof avatarSizes
  square?: boolean
  /** someone with no name yet: a neutral person shape instead of letters */
  anonymous?: boolean
  className?: string
}) {
  const initials = name
    .split(' ')
    .map((p) => p[0])
    .slice(0, 2)
    .join('')
  // an id is not a name: "0f3a..." would read as a "0"
  const faceless = anonymous || (!square && !/^\p{L}/u.test(initials))
  return (
    <span
      className={cn(
        'relative inline-flex shrink-0 items-center justify-center overflow-hidden bg-surface font-medium text-fg-2',
        square ? 'rounded-[28%]' : 'rounded-full',
        avatarSizes[size],
        // image outline: pure black / white at 10%, never tinted
        'after:pointer-events-none after:absolute after:inset-0 after:rounded-[inherit] after:outline after:outline-1 after:-outline-offset-1 after:outline-black/10 dark:after:outline-white/10',
        className,
      )}
      title={name}
    >
      {src ? <img src={src} alt="" className="size-full object-cover" draggable={false} /> : faceless ? <UserRound aria-hidden className="size-[62%] text-fg-3" strokeWidth={1.75} /> : initials}
    </span>
  )
}

export function AvatarStack({
  people,
  size = 'sm',
  max = 4,
}: {
  people: { name: string; src?: string }[]
  size?: keyof typeof avatarSizes
  max?: number
}) {
  const shown = people.slice(0, max)
  const rest = people.length - shown.length
  return (
    <span className="inline-flex items-center">
      {shown.map((p, i) => (
        <Avatar
          key={p.name}
          {...p}
          size={size}
          className={cn('ring-2 ring-[var(--stack-ring,var(--panel))]', i > 0 && '-ml-1.5')}
        />
      ))}
      {rest > 0 && <span className="tabular ml-1.5 text-xs text-fg-3">+{rest}</span>}
    </span>
  )
}

/** Letter tile, like the "E" in the control sheet */
export function Monogram({ letter, className }: { letter: string; className?: string }) {
  return (
    <span
      className={cn(
        'inline-flex size-4 items-center justify-center rounded-[5px] bg-pressed text-[11px] leading-none font-semibold text-fg-2',
        className,
      )}
    >
      {letter}
    </span>
  )
}

/* ── Spinner: the dotted tail from the control sheet ────── */

export function Spinner({ size = 16, className }: { size?: number; className?: string }) {
  const r = 6.25
  const dots = [0.18, 0.3, 0.45] // trailing dots fade in before the arc
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      role="status"
      aria-label="Loading"
      className={cn('animate-spin text-positive [animation-duration:900ms]', className)}
    >
      <circle
        cx="8"
        cy="8"
        r={r}
        fill="none"
        stroke="currentColor"
        strokeWidth="1.75"
        strokeLinecap="round"
        strokeDasharray={`${2 * Math.PI * r * 0.68} ${2 * Math.PI * r}`}
        transform="rotate(-20 8 8)"
      />
      {dots.map((o, i) => {
        const a = ((-20 - 24 - i * 26) * Math.PI) / 180
        return <circle key={i} cx={8 + r * Math.cos(a)} cy={8 + r * Math.sin(a)} r={0.95 - i * 0.12} fill="currentColor" opacity={1 - o} />
      })}
    </svg>
  )
}

/* ── Divider and section label ──────────────────────────── */

export function Divider({ className }: { className?: string }) {
  return <hr className={cn('h-px border-0 bg-line', className)} />
}

export function Eyebrow({ children, className, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={cn('text-sm text-fg-3', className)} {...rest}>
      {children}
    </div>
  )
}
