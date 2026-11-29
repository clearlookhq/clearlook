/* ─────────────────────────────────────────────────────────
 * THEME GENERATOR
 *
 * Linear's idea, in OKLCH: a whole theme comes from three
 * inputs. base hue (the tint in every grey), accent hue,
 * and contrast. Everything else is derived, so light and
 * dark always agree and no colour is hand-picked.
 *
 * Every scale has 12 steps with fixed jobs:
 *   1  app background        7  border
 *   2  subtle surface        8  strong border, focus
 *   3  hover                 9  solid (fills, bars)
 *   4  pressed / selected   10  solid hover
 *   5  selected hover       11  low-contrast text
 *   6  subtle border        12  high-contrast text
 *
 * Chroma is set as a share of the most the sRGB gamut allows
 * at that lightness and hue, so green, violet and orange read
 * equally vivid and nothing clips.
 * ───────────────────────────────────────────────────────── */

import { clampChroma } from 'culori'

export type Mode = 'light' | 'dark'

export type ThemeInput = {
  /** hue of the greys (255 = a cool blue tint) */
  base: number
  /** how tinted the greys are, 0 to 0.04 */
  baseChroma: number
  /** accent hue (255 = our blue) */
  accent: number
  /** 0 to 100, 50 is the default */
  contrast: number
}

export const DEFAULT_THEME: ThemeInput = {
  base: 255,
  baseChroma: 0.022,
  accent: 255,
  contrast: 50,
}

/** Fixed hues for meaning. Only the accent moves with the theme. */
export const HUES = {
  green: 150, // booked, positive, live
  violet: 285, // commit, second series
  orange: 55, // best case, third series, warnings
  blue: 260, // links
  red: 25, // errors, destructive
  yellow: 90, // highlights, sun
} as const

export type HueName = keyof typeof HUES | 'accent'


/* Lightness ladders. Light runs paper to ink, dark runs ink to paper. */
const L = {
  light: {
    neutral: [0.991, 0.976, 0.958, 0.94, 0.922, 0.9, 0.868, 0.79, 0.62, 0.56, 0.475, 0.345],
    hue: [0.988, 0.968, 0.942, 0.912, 0.88, 0.84, 0.78, 0.7, 0.55, 0.51, 0.5, 0.34],
  },
  dark: {
    neutral: [0.175, 0.2, 0.228, 0.254, 0.278, 0.305, 0.35, 0.43, 0.56, 0.64, 0.77, 0.935],
    hue: [0.195, 0.225, 0.27, 0.31, 0.35, 0.4, 0.47, 0.53, 0.56, 0.62, 0.8, 0.935],
  },
}

/* Neutral chroma multipliers: barely tinted surfaces, inked text. */
const NEUTRAL_C = {
  light: [0.06, 0.1, 0.14, 0.18, 0.22, 0.28, 0.36, 0.5, 0.75, 0.85, 0.9, 1.55],
  dark: [0.25, 0.3, 0.34, 0.38, 0.42, 0.46, 0.5, 0.55, 0.6, 0.6, 0.5, 0.4],
}

/* Share of max chroma per step for coloured scales. */
const HUE_PCT = [0.1, 0.18, 0.28, 0.38, 0.48, 0.58, 0.68, 0.78, 0.92, 0.92, 0.88, 0.62]

/* Bright hues need a lighter solid to look as saturated (orange, yellow). */
function solidLift(h: number, mode: Mode) {
  const d = Math.abs(((h - 75 + 540) % 360) - 180) // distance from 75°
  const lift = Math.max(0, 1 - d / 60) // 1 at yellow/orange, 0 past ±60°
  return mode === 'light' ? lift * 0.17 : lift * 0.1
}

export function maxChroma(l: number, h: number) {
  const c = clampChroma({ mode: 'oklch', l, c: 0.4, h }, 'oklch') as { c?: number }
  return c.c ?? 0
}

const f = (n: number, d = 3) => {
  const s = Number(n.toFixed(d)).toString()
  return s === '-0' ? '0' : s
}
export const ok = (l: number, c: number, h: number, a?: number) =>
  `oklch(${f(l)} ${f(c)} ${f(h, 1)}${a === undefined ? '' : ` / ${f(a, 2)}`})`

/** contrast 0..100 → pushes text and borders away from the background */
function contrastShift(step: number, k: number, mode: Mode) {
  const dir = mode === 'light' ? -1 : 1
  if (step >= 11) return dir * k * 0.07
  if (step >= 6 && step <= 8) return dir * k * 0.035
  return 0
}

export function neutralScale(t: ThemeInput, mode: Mode) {
  const k = (t.contrast - 50) / 50
  return L[mode].neutral.map((l, i) => {
    const ll = Math.min(0.995, Math.max(0.08, l + contrastShift(i + 1, k, mode)))
    const c = Math.min(t.baseChroma * NEUTRAL_C[mode][i], maxChroma(ll, t.base))
    return ok(ll, c, t.base)
  })
}

export function hueScale(h: number, t: ThemeInput, mode: Mode) {
  const k = (t.contrast - 50) / 50
  return L[mode].hue.map((l, i) => {
    let ll = l
    if (i === 8 || i === 9) ll += solidLift(h, mode) // solids
    if (i === 10 && mode === 'light') ll += solidLift(h, mode) * 0.35 // text
    ll = Math.min(0.99, Math.max(0.1, ll + contrastShift(i + 1, k, mode)))
    const c = maxChroma(ll, h) * HUE_PCT[i]
    return ok(ll, c, h)
  })
}

export type Scales = Record<'neutral' | HueName, string[]>

export function scales(t: ThemeInput, mode: Mode): Scales {
  const out = { neutral: neutralScale(t, mode) } as Scales
  for (const [name, h] of Object.entries(HUES)) out[name as HueName] = hueScale(h, t, mode)
  out.accent = hueScale(t.accent, t, mode)
  return out
}

/* ── Semantic tokens: what components actually use ───────── */

export function semantic(t: ThemeInput, mode: Mode, s: Scales) {
  const n = s.neutral
  const light = mode === 'light'
  const inkL = light ? 0.2 : 0
  const lineA = light ? 0.085 : 0.09
  const lineColor = light ? ok(inkL, t.baseChroma, t.base, lineA) : ok(1, 0, 0, lineA)
  return {
    /* surfaces, back to front */
    canvas: light ? ok(0.905, t.baseChroma * 0.1, t.base) : ok(0.155, t.baseChroma * 0.3, t.base),
    chrome: light ? ok(0.955, t.baseChroma * 0.1, t.base) : ok(0.16, t.baseChroma * 0.35, t.base),
    panel: n[0],
    surface: n[1],
    raised: light ? ok(1, 0, 0) : n[2],
    /* hover: a tint, so it shows on every surface (raised included) */
    hover: light ? ok(inkL, t.baseChroma, t.base, 0.05) : ok(1, 0, 0, 0.065),
    pressed: n[3],
    selected: n[3],

    /* lines: alpha so they sit on any surface */
    line: lineColor,
    'line-strong': light ? ok(inkL, t.baseChroma, t.base, 0.16) : ok(1, 0, 0, 0.16),
    divider: n[5],

    /* text */
    'fg-1': n[11],
    'fg-2': n[10],
    'fg-3': n[9],
    'fg-4': n[8],
    'fg-on-solid': light ? ok(0.995, 0, 0) : ok(0.995, 0, 0),

    /* accent */
    accent: s.accent[8],
    'accent-hover': s.accent[9],
    'accent-text': s.accent[10],
    'accent-soft': s.accent[1],
    'accent-soft-2': s.accent[2],
    'accent-line': s.accent[5],

    /* meaning */
    positive: s.green[8],
    'positive-text': s.green[10],
    'positive-soft': s.green[1],
    commit: s.violet[8],
    'commit-text': s.violet[10],
    'commit-soft': s.violet[1],
    forecast: s.orange[8],
    'forecast-text': s.orange[10],
    'forecast-soft': s.orange[1],
    danger: s.red[8],
    'danger-text': s.red[10],
    'danger-soft': s.red[1],
    warning: s.yellow[8],
    link: s.blue[light ? 9 : 10],
    'link-hover': s.blue[light ? 10 : 11],

    /* the dark floating surfaces (dock, popovers). Dark in both modes. */
    inverse: light ? ok(0.205, t.baseChroma * 0.5, t.base) : ok(0.235, t.baseChroma * 0.6, t.base),
    'inverse-raised': light ? ok(0.27, t.baseChroma * 0.6, t.base) : ok(0.29, t.baseChroma * 0.7, t.base),
    'inverse-hover': light ? ok(0.31, t.baseChroma * 0.7, t.base) : ok(0.33, t.baseChroma * 0.8, t.base),
    'inverse-fg': ok(0.86, Math.min(0.03, t.baseChroma * 0.9), t.base),
    'inverse-fg-2': ok(0.66, t.baseChroma * 0.9, t.base),
    'inverse-line': ok(1, 0, 0, 0.09),
    'inverse-accent': ok(0.72, maxChroma(0.72, t.accent) * 0.9, t.accent),

    /* focus */
    focus: ok(light ? 0.62 : 0.7, maxChroma(0.62, HUES.blue) * 0.8, HUES.blue),

    /* shadow ink */
    'shadow-ink': light ? ok(0.2, 0.02, t.base) : ok(0, 0, 0),
  }
}

/* ── CSS output ─────────────────────────────────────────── */

function block(t: ThemeInput, mode: Mode) {
  const s = scales(t, mode)
  const lines: string[] = []
  for (const [name, steps] of Object.entries(s))
    steps.forEach((v, i) => lines.push(`  --${name}-${i + 1}: ${v};`))
  for (const [k, v] of Object.entries(semantic(t, mode, s))) lines.push(`  --${k}: ${v};`)
  lines.push(`  color-scheme: ${mode};`)
  return lines.join('\n')
}

export function themeCSS(t: ThemeInput = DEFAULT_THEME) {
  const light = block(t, 'light')
  const dark = block(t, 'dark')
  return `/* generated by src/theme/generate.ts · base ${t.base} · accent ${t.accent} · contrast ${t.contrast} */
:root {
${light}
}
@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
${dark.replace(/^/gm, '  ')}
  }
}
:root[data-theme="dark"] {
${dark}
}
`
}

export const SCALE_NAMES: ('neutral' | HueName)[] = [
  'neutral',
  'accent',
  'green',
  'violet',
  'orange',
  'blue',
  'red',
  'yellow',
]
