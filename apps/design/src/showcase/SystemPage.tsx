import { useMemo, useState, type ReactNode } from 'react'
import { motion } from 'motion/react'
import {
  Crosshair, Globe, Type, CircleUserRound, CircleDashed, Video, Plus, ArrowUpRight, Filter, Search,
  Clock, Folder, MessageCircle, Sprout, Sunrise, Flag, FlaskConical, Bug, BarChart3, Play,
} from 'lucide-react'
import { scales, semantic, themeCSS, SCALE_NAMES, HUES, type ThemeInput } from '@platform/ui/theme/generate'
import type { useTheme } from '@platform/ui/theme/useTheme'
import { Button, IconButton, Badge, Kbd, Avatar, AvatarStack, Monogram, Spinner, LiveDot, Divider } from '@platform/ui/components/primitives'
import { Checkbox, Radio, Switch, Input, Slider } from '@platform/ui/components/controls'
import { DateStepper } from '@platform/ui/components/patterns'
import { MetricsSection, ScheduleSection, DialogSection, PlansSection, ComposerSection, DocsSection } from './PatternSections'
import { TopTabs, Segmented, LineTabs, SidebarSection, SidebarItem } from '@platform/ui/components/navigation'
import { InsetCard, RaisedCard, Card, Dock, InversePopover, Tooltip } from '@platform/ui/components/surfaces'
import { Meter, Legend, BarList, AreaChart, Stat, Sparkline } from '@platform/ui/components/data'
import { BottomNav, PillSelect, RoundButton, TextTabs, InlineStat, ScoreRing, CopyButton, Orb, SourceChip } from '@platform/ui/components/product'
import { Bubble, Reaction, MessageActions } from '@platform/ui/components/chat'
import { cn } from '@platform/ui/components/cn'
import { faces, slackIcon, navItems, liveItem } from './sample'

const SECTIONS = [
  ['theme', 'Theme'],
  ['color', 'Colour'],
  ['type', 'Type'],
  ['depth', 'Surfaces'],
  ['controls', 'Controls'],
  ['actions', 'Actions'],
  ['nav', 'Navigation'],
  ['data', 'Data'],
  ['floating', 'Floating'],
  ['talk', 'Conversation'],
  ['metrics', 'Metrics'],
  ['schedule', 'Schedule'],
  ['dialog', 'Dialog'],
  ['plans', 'Plans'],
  ['composer', 'Composer'],
  ['docs', 'Docs'],
  ['motion', 'Motion'],
] as const

export function SystemPage({ theme }: { theme: ReturnType<typeof useTheme> }) {
  return (
    <div className="mx-auto flex max-w-[1180px] gap-10 px-4 py-10 sm:px-8 lg:px-10">
      <nav className="sticky top-6 hidden h-fit w-40 shrink-0 flex-col gap-px lg:flex" aria-label="Sections">
        {SECTIONS.map(([id, label]) => (
          <a key={id} href={`#${id}`} className="rounded-sm px-2.5 py-1.5 text-base text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            {label}
          </a>
        ))}
      </nav>
      <div className="flex min-w-0 flex-1 flex-col gap-20">
        <Intro />
        <ThemeSection theme={theme} />
        <ColorSection input={theme.input} mode={theme.mode} />
        <TypeSection />
        <DepthSection />
        <ControlsSection />
        <ActionsSection />
        <NavSection />
        <DataSection />
        <FloatingSection />
        <TalkSection />
        <MetricsSection />
        <ScheduleSection />
        <DialogSection />
        <PlansSection />
        <ComposerSection />
        <DocsSection />
        <MotionSection />
      </div>
    </div>
  )
}

function Section({ id, title, lede, children }: { id: string; title: string; lede?: ReactNode; children: ReactNode }) {
  return (
    <section id={id} className="scroll-mt-6">
      <h2 className="text-2xl text-fg-1">{title}</h2>
      {lede && <p className="mt-1.5 max-w-[640px] text-md text-fg-3">{lede}</p>}
      <div className="mt-6">{children}</div>
    </section>
  )
}

function Specimen({ label, children, className }: { label?: string; children: ReactNode; className?: string }) {
  return (
    <div className="flex flex-col gap-2">
      <div className={cn('flex min-h-24 flex-wrap items-center gap-4 rounded-xl bg-surface p-5 shadow-xs', className)}>{children}</div>
      {label && <div className="px-1 text-sm text-fg-3">{label}</div>}
    </div>
  )
}

/* ── Intro ──────────────────────────────────────────────── */

function Intro() {
  return (
    <header className="max-w-[720px]">
      <div className="text-md text-fg-3">Design system · v0.1</div>
      <h1 className="mt-2 text-4xl text-fg-1">Quiet paper, inked numbers.</h1>
      <p className="mt-4 text-lg text-fg-2">
        A calm product language for an analytics platform. Linear's discipline (one theme from three inputs, keyboard first, dense but
        never cramped) dressed in our own materials: sage ink on warm paper, grain on the chrome, dark floating docks, and colour that
        only ever means something.
      </p>
      <ul className="mt-6 grid gap-x-8 gap-y-3 text-md text-fg-2 sm:grid-cols-2">
        {[
          ['Colour is meaning', 'Green is booked or live, violet is commit, orange is forecast. Nothing is decorative.'],
          ['Depth from rings, not borders', 'Hairline rings and soft layered shadows that work on any surface.'],
          ['Radii nest', 'Outer radius equals inner radius plus the gap. Always.'],
          ['Motion is quick and earned', 'Springs with no bounce, 120 to 320 ms, nothing on things you see a hundred times a day.'],
        ].map(([t, d]) => (
          <li key={t}>
            <span className="text-fg-1">{t}.</span> {d}
          </li>
        ))}
      </ul>
    </header>
  )
}

/* ── Theme generator ────────────────────────────────────── */

function ThemeSection({ theme }: { theme: ReturnType<typeof useTheme> }) {
  const { input, setInput } = theme
  const set = (p: Partial<ThemeInput>) => setInput({ ...input, ...p })
  const [copied, setCopied] = useState(false)
  return (
    <Section
      id="theme"
      title="Theme"
      lede="Every colour in the system comes from these three inputs, the way Linear builds its themes. Change one and both light and dark regenerate in OKLCH, with chroma held to what the screen can actually show."
    >
      <div className="grid gap-6 md:grid-cols-[1fr_1fr]">
        <InsetCard title="Inputs" icon={<Crosshair />} action={<Button size="sm" variant="ghost" onClick={theme.reset}>Reset</Button>}>
          <RaisedCard className="flex flex-col gap-5">
            <div className="flex flex-col gap-2">
              <Slider label="Base hue" value={input.base} min={0} max={359} step={1} dots={12} onChange={(n) => set({ base: n })} format={(n) => `${n}°`} />
              <Slider label="Base tint" value={input.baseChroma} min={0} max={0.04} step={0.001} onChange={(n) => set({ baseChroma: n })} format={(n) => n.toFixed(3)} />
              <Slider label="Accent hue" value={input.accent} min={0} max={359} step={1} dots={12} onChange={(n) => set({ accent: n })} format={(n) => `${n}°`} />
              <Slider label="Contrast" value={input.contrast} min={0} max={100} step={1} onChange={(n) => set({ contrast: n })} format={(n) => `${n}`} />
            </div>
            <div className="flex flex-wrap gap-1.5">
              {[
                ['Sage', { base: 165, baseChroma: 0.022, accent: 150 }],
                ['Iris', { base: 280, baseChroma: 0.014, accent: 285 }],
                ['Clay', { base: 60, baseChroma: 0.016, accent: 40 }],
                ['Ink', { base: 250, baseChroma: 0.01, accent: 260 }],
              ].map(([n, p]) => (
                <Button key={n as string} size="sm" pill onClick={() => set(p as Partial<ThemeInput>)}>
                  <span className="size-2.5 rounded-full" style={{ background: `oklch(0.6 0.16 ${(p as ThemeInput).accent})` }} />
                  {n as string}
                </Button>
              ))}
            </div>
          </RaisedCard>
        </InsetCard>
        <div className="flex flex-col gap-3">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {['canvas', 'panel', 'surface', 'raised', 'fg-1', 'fg-2', 'accent', 'inverse'].map((k) => (
              <div key={k} className="flex flex-col gap-1.5">
                <div className="h-14 rounded-lg shadow-xs" style={{ background: `var(--${k})` }} />
                <span className="font-mono text-xs text-fg-3">{k}</span>
              </div>
            ))}
          </div>
          <Button
            variant="primary"
            className="mt-auto self-start"
            onClick={() => {
              navigator.clipboard?.writeText(themeCSS(input)).catch(() => {})
              setCopied(true)
              setTimeout(() => setCopied(false), 1600)
            }}
          >
            {copied ? 'Copied tokens.css' : 'Copy this theme as CSS'}
          </Button>
          <p className="text-sm text-fg-3">
            The default is written to <code className="font-mono text-fg-2">src/styles/tokens.css</code> by <code className="font-mono text-fg-2">npm run tokens</code>.
          </p>
        </div>
      </div>
    </Section>
  )
}

/* ── Colour ─────────────────────────────────────────────── */

const STEP_JOBS = ['App', 'Subtle', 'Hover', 'Pressed', 'Selected', 'Line', 'Border', 'Strong', 'Solid', 'Solid hover', 'Text 2', 'Text 1']

function ColorSection({ input, mode }: { input: ThemeInput; mode: 'light' | 'dark' }) {
  const s = useMemo(() => scales(input, mode), [input, mode])
  const sem = useMemo(() => semantic(input, mode, s), [input, mode, s])
  return (
    <Section
      id="color"
      title="Colour"
      lede="Eight scales of twelve steps. Each step has one job, so step 9 is always the solid fill and step 12 is always the strongest text. Hues are fixed by meaning; only the accent follows the theme."
    >
      <div className="overflow-x-auto pb-2">
        <div className="grid min-w-[720px] grid-cols-[72px_repeat(12,1fr)] gap-1">
          <span />
          {STEP_JOBS.map((j, i) => (
            <span key={j} className="truncate pb-1 text-center text-2xs text-fg-4" title={j}>
              {i + 1}
            </span>
          ))}
          {SCALE_NAMES.map((name) => (
            <Row key={name} name={name} steps={s[name]} />
          ))}
        </div>
      </div>
      <div className="mt-8 grid gap-x-8 gap-y-2 text-sm sm:grid-cols-2 lg:grid-cols-3">
        {Object.entries(sem)
          .filter(([k]) => !k.startsWith('shadow'))
          .map(([k, v]) => (
            <div key={k} className="flex items-center gap-2.5">
              <span className="size-5 shrink-0 rounded-[6px] shadow-xs" style={{ background: v }} />
              <span className="font-mono text-fg-1">--{k}</span>
              <span className="ml-auto truncate font-mono text-2xs text-fg-4">{v.replace('oklch', '')}</span>
            </div>
          ))}
      </div>
      <p className="mt-6 text-sm text-fg-3">
        Fixed hues: {Object.entries(HUES).map(([n, h]) => `${n} ${h}°`).join(' · ')}. Body text clears 4.5:1 on panel and surface in both modes; fg-4 is for icons and placeholders only.
      </p>
    </Section>
  )
}

function Row({ name, steps }: { name: string; steps: string[] }) {
  return (
    <>
      <span className="flex items-center text-sm text-fg-2 capitalize">{name}</span>
      {steps.map((c, i) => (
        <Tooltip key={i} label={c}>
          <span className="h-9 w-full rounded-[6px] shadow-[inset_0_0_0_1px_oklch(0_0_0/0.04)]" style={{ background: c }} />
        </Tooltip>
      ))}
    </>
  )
}

/* ── Type ───────────────────────────────────────────────── */

function TypeSection() {
  const rows: [string, string, string][] = [
    ['4xl · 44/48', 'text-4xl', 'Close $50K by Sep 30'],
    ['3xl · 32/38', 'text-3xl', 'Close $50K in new business'],
    ['2xl · 24/30', 'text-2xl', 'Experience score needs work'],
    ['xl · 20/28', 'text-xl', 'Anything new on Holloway since Tuesday?'],
    ['lg · 17/24', 'text-lg', 'Here is a summary of your open next steps this week.'],
    ['md · 15/22', 'text-md', 'Sidebar items, rows in lists, reading text in panels.'],
    ['base · 14/20', 'text-base', 'The default for controls, buttons and tables.'],
    ['sm · 13/18', 'text-sm', 'Labels, captions, secondary details.'],
    ['xs · 12/16', 'text-xs', 'Axis labels, legends, timestamps.'],
  ]
  return (
    <Section id="type" title="Type" lede="Figtree for everything people read, Geist Mono for ids and code. Two weights only: 400 to read, 500 to point. Numbers are always tabular, headings balance, paragraphs avoid orphans.">
      <div className="flex flex-col">
        {rows.map(([meta, cls, text]) => (
          <div key={cls} className="grid grid-cols-[110px_1fr] items-baseline gap-4 border-b border-line py-3 last:border-0 sm:grid-cols-[140px_1fr]">
            <span className="font-mono text-xs text-fg-4">{meta}</span>
            <span className={cn(cls, 'truncate text-fg-1', /xl|2xl|3xl|4xl/.test(cls) && 'font-medium')}>{text}</span>
          </div>
        ))}
      </div>
      <div className="mt-6 flex flex-wrap items-baseline gap-x-8 gap-y-3 text-lg">
        <span className="text-fg-1">Ink · fg-1</span>
        <span className="text-fg-2">Secondary · fg-2</span>
        <span className="text-fg-3">Tertiary · fg-3</span>
        <span className="text-fg-4">Hint · fg-4</span>
        <a href="#type" className="inline-flex items-center gap-1 text-link hover-fine:text-link-hover">
          Explore unified <ArrowUpRight className="size-4" />
        </a>
        <span className="font-mono text-base text-fg-2">DEAL-132 · evt_9f2a</span>
      </div>
    </Section>
  )
}

/* ── Surfaces ───────────────────────────────────────────── */

function DepthSection() {
  return (
    <Section id="depth" title="Surfaces" lede="Six layers, back to front. Grain marks the chrome and the dark floating things, so you always know what is frame and what is content.">
      <div className="grain grain-strong rounded-[22px] bg-chrome p-3 shadow-md">
        <div className="px-2 pt-1 pb-3 text-sm text-fg-3">chrome · grain · radius 22</div>
        <div className="rounded-[14px] bg-panel p-5 shadow-sm">
          <div className="pb-3 text-sm text-fg-3">panel · radius 14</div>
          <div className="grid gap-5 md:grid-cols-2">
            <InsetCard title="surface · radius 24" icon={<CircleDashed />}>
              <RaisedCard>
                <div className="text-sm text-fg-3">raised · radius 16 · gap 8</div>
                <div className="mt-2 text-base text-fg-2">24 = 16 + 8. Nested corners stay parallel.</div>
              </RaisedCard>
            </InsetCard>
            <div className="grain grain-strong flex flex-col justify-between rounded-3xl bg-inverse p-5 text-inverse-fg shadow-lg">
              <div className="text-sm text-inverse-fg-2">inverse · grain · floats</div>
              <div className="text-lg">Docks, popovers, toasts, tooltips.</div>
            </div>
          </div>
        </div>
      </div>
      <div className="mt-6 grid grid-cols-2 gap-4 sm:grid-cols-4">
        {['xs', 'sm', 'md', 'lg'].map((s) => (
          <div key={s} className={`flex h-24 items-end rounded-xl bg-raised p-3 font-mono text-xs text-fg-3 shadow-${s}`}>
            shadow-{s}
          </div>
        ))}
      </div>
      <div className="mt-6 flex flex-wrap items-end gap-3">
        {[4, 6, 8, 10, 12, 16, 20, 24].map((r) => (
          <div key={r} className="flex flex-col items-center gap-1.5">
            <div className="size-14 bg-surface shadow-xs" style={{ borderRadius: r }} />
            <span className="tabular font-mono text-2xs text-fg-4">{r}</span>
          </div>
        ))}
      </div>
    </Section>
  )
}

/* ── Controls: the 24 / 16 / 14 sheet ───────────────────── */

function ControlsSection() {
  const [sw, setSw] = useState(true)
  return (
    <Section
      id="controls"
      title="Controls"
      lede="One size rule for every small control: 14 px of content in a 16 px container, inside a 24 px hit area (40 on touch). Unchecked is raised paper; checked is solid ink."
    >
      <div className="relative overflow-x-auto rounded-xl bg-surface shadow-xs">
        <div className="relative flex w-max items-center gap-5 px-6 py-6 [zoom:2]">
          {/* guides */}
          <span className="pointer-events-none absolute inset-x-0 top-1/2 h-6 -translate-y-1/2 border-y border-[oklch(0.75_0.12_60/0.6)]" />
          <span className="pointer-events-none absolute inset-x-0 top-1/2 h-4 -translate-y-1/2 border-y border-[oklch(0.65_0.12_250/0.5)]" />
          <span className="pointer-events-none absolute inset-x-0 top-1/2 h-3.5 -translate-y-1/2 border-y border-[oklch(0.6_0.18_25/0.35)]" />
          <span className="relative flex gap-3 font-mono text-2xs">
            <span className="text-[oklch(0.62_0.13_60)]">24</span>
            <span className="text-[oklch(0.55_0.14_250)]">16</span>
            <span className="text-[oklch(0.55_0.18_25)]">14</span>
          </span>
          <Checkbox aria-label="Unchecked" />
          <Checkbox aria-label="Checked" defaultChecked />
          <Radio name="r" aria-label="Off" />
          <Radio name="r" aria-label="On" defaultChecked />
          <Switch size="sm" aria-label="Off" />
          <Switch size="sm" aria-label="On" checked={sw} onChange={(e) => setSw(e.target.checked)} />
          <Globe className="relative size-4 text-fg-4" strokeWidth={1.5} />
          <span className="relative flex size-4">{slackIcon}</span>
          <Avatar name="Maya Okafor" src={faces[0]} size="xs" />
          <Monogram letter="E" />
          <Spinner />
        </div>
      </div>
      <div className="mt-3 flex gap-5 px-1 text-sm">
        <span className="text-[oklch(0.55_0.14_250)]">container</span>
        <span className="text-[oklch(0.55_0.18_25)]">content</span>
        <span className="text-[oklch(0.62_0.13_60)]">hit area</span>
        <span className="ml-auto text-fg-4">shown at 2x</span>
      </div>
      <div className="mt-8 grid gap-6 sm:grid-cols-2">
        <div className="flex flex-col gap-4">
          <Checkbox label="Send weekly digest" hint="Every Monday at 9am, your timezone." defaultChecked />
          <Checkbox label="Include bot traffic" />
          <Switch label="Session replay" hint="Masks every input by default." defaultChecked />
        </div>
        <div className="flex flex-col gap-3">
          <Input placeholder="Search events" leading={<Search />} trailing={<Kbd>/</Kbd>} />
          <Input placeholder="you@company.com" inputSize="lg" type="email" />
          <div className="flex gap-4">
            <Radio name="plan" label="Self host" defaultChecked />
            <Radio name="plan" label="Cloud" />
          </div>
        </div>
      </div>
      <SwitchAndSlider />
    </Section>
  )
}

function SwitchAndSlider() {
  const [a, setA] = useState(false)
  const [b, setB] = useState(true)
  const [blur, setBlur] = useState(40)
  const [pad, setPad] = useState(0)
  const [round, setRound] = useState(40)
  return (
    <div className="mt-10 grid gap-6 md:grid-cols-[auto_1fr]">
      <div className="flex flex-col gap-3">
        <div className="text-sm text-fg-3">Switch · 38 × 24, knob 19 × 24, radius 6</div>
        <div className="flex h-[136px] items-center justify-center gap-6 rounded-xl bg-surface px-10 shadow-xs">
          <Switch aria-label="Off example" checked={a} onChange={(e) => setA(e.target.checked)} />
          <Switch aria-label="On example" checked={b} onChange={(e) => setB(e.target.checked)} />
          <Switch aria-label="Disabled example" disabled />
        </div>
      </div>
      <div className="flex flex-col gap-3">
        <div className="text-sm text-fg-3">Slider · 40 high, radius 8, handle 8 × 24, label inside</div>
        <div className="flex flex-col gap-2 rounded-2xl bg-raised p-2 shadow-sm">
          <Slider label="Background blur" value={blur} onChange={setBlur} dots={4} />
          <Slider label="Padding" value={pad} onChange={setPad} dots={8} />
          <Slider label="Rounded corners" value={round} onChange={setRound} dots={4} />
        </div>
      </div>
    </div>
  )
}

/* ── Actions ────────────────────────────────────────────── */

function ActionsSection() {
  return (
    <Section id="actions" title="Actions" lede="Every button scales to 0.96 on press and can be interrupted. Icons get a little less padding on their side so the label looks centred.">
      <div className="flex flex-col gap-4">
        <Specimen label="Materials · accent, paper, danger at lg" className="justify-center gap-10 py-12">
          <Button variant="accent" size="lg">Button</Button>
          <Button size="lg">Button</Button>
          <Button variant="danger" size="lg">Button</Button>
        </Specimen>
        <Specimen label="Ink pill for the one strong action · toolbar set">
          <Button variant="primary" pill size="lg">Buy $1,000 of credits</Button>
          <Button variant="danger" pill size="sm">Cancel plan</Button>
          <Button pill size="sm">Manage</Button>
          <span className="flex-1" />
          <Button>This week</Button>
          <DateStepper label="1 to 7 Jun" onPrev={() => {}} onNext={() => {}} />
          <Button variant="accent" square aria-label="Add"><Plus strokeWidth={2} /></Button>
        </Specimen>
        <Specimen label="Variants · md">
          <Button variant="primary">Create insight</Button>
          <Button variant="accent" leading={<Plus />}>New flag</Button>
          <Button>Export</Button>
          <Button variant="ghost">Cancel</Button>
          <Button variant="danger">Delete</Button>
          <Button disabled>Disabled</Button>
        </Specimen>
        <Specimen label="Sizes, pills and icons">
          <Button size="sm">Small</Button>
          <Button size="md">Medium</Button>
          <Button size="lg">Large</Button>
          <Button pill leading={<Filter />}>Filter</Button>
          <PillSelect label="Range" value="today" onChange={() => {}} options={[{ id: 'today', label: 'Today' }, { id: '7d', label: '7 days' }]} />
          <RoundButton label="Filter"><Filter /></RoundButton>
          <IconButton label="Search"><Search /></IconButton>
        </Specimen>
        <Specimen label="Badges and keys">
          <Badge>Draft</Badge>
          <Badge tone="positive" dot>Live</Badge>
          <Badge tone="commit">Commit</Badge>
          <Badge tone="forecast">Needs work</Badge>
          <Badge tone="danger">Failing</Badge>
          <Badge tone="accent">Beta</Badge>
          <span className="flex gap-1"><Kbd>⌘</Kbd><Kbd>K</Kbd></span>
          <span className="inline-flex items-center gap-2 text-base text-fg-2"><LiveDot /> 12 online</span>
          <CopyButton text="<script src='/s.js'></script>" />
        </Specimen>
      </div>
    </Section>
  )
}

/* ── Navigation ─────────────────────────────────────────── */

function NavSection() {
  const [top, setTop] = useState('home')
  const [seg, setSeg] = useState('day')
  const [line, setLine] = useState('top')
  const [text, setText] = useState('ref')
  const [side, setSide] = useState('deal')
  const [nav, setNav] = useState('overview')
  return (
    <Section id="nav" title="Navigation" lede="Pills glide between tabs on a spring with no bounce. Counts stay quiet. The active sidebar item turns accent and gets a bar on the panel edge, never a filled row.">
      <div className="grid gap-6 lg:grid-cols-[1fr_300px]">
        <div className="flex flex-col gap-4">
          <div className="grain grain-strong rounded-2xl bg-chrome px-3 py-3 shadow-xs">
            <TopTabs items={[{ id: 'home', label: 'Home' }, { id: 'tasks', label: 'Tasks', count: 10 }, { id: 'agents', label: 'Agents' }, { id: 'ctx', label: 'Context' }]} value={top} onChange={setTop} />
          </div>
          <Specimen label="Segmented · line tabs · text tabs">
            <Segmented value={seg} onChange={setSeg} items={[{ id: 'hour', label: 'Hour' }, { id: 'day', label: 'Day' }, { id: 'week', label: 'Week' }]} />
            <LineTabs value={line} onChange={setLine} items={[{ id: 'top', label: 'Top pages' }, { id: 'entry', label: 'Entry' }, { id: 'exit', label: 'Exit' }]} />
            <TextTabs value={text} onChange={setText} items={[{ id: 'ref', label: 'Referrer' }, { id: 'links', label: 'Links' }, { id: 'camp', label: 'Campaign', menu: true }]} />
          </Specimen>
          <Specimen label="Bottom nav · the product's main navigation" className="justify-center">
            <BottomNav items={navItems} value={nav} onChange={setNav} live={liveItem(3)} />
          </Specimen>
        </div>
        <div className="relative overflow-hidden rounded-xl bg-panel py-3 pl-3 shadow-sm">
          <div className="flex flex-col gap-3 pr-3">
            <div className="flex items-center justify-between px-3 pt-1">
              <span className="text-lg font-medium text-fg-1">Streams</span>
              <span className="text-base text-fg-3">All</span>
            </div>
            <SidebarSection title="Starred">
              <SidebarItem icon={<Clock />} label="Waitlist ICP Monitor" active={side === 'wait'} onClick={() => setSide('wait')} />
              <SidebarItem icon={<Crosshair />} label="Deal Pipeline" active={side === 'deal'} onClick={() => setSide('deal')} />
              <SidebarItem icon={<MessageCircle />} label="SPIF Strategy" active={side === 'spif'} onClick={() => setSide('spif')} />
              <SidebarItem icon={<Sunrise className="text-warning" />} label="DEAL-132" meta="10K" active={side === '132'} onClick={() => setSide('132')} />
            </SidebarSection>
            <SidebarSection title="Workspace">
              <SidebarItem icon={<Folder />} label="General" emphasis active={side === 'gen'} onClick={() => setSide('gen')} />
              <SidebarItem icon={<Sprout />} label="Expansion outreach" active={side === 'exp'} onClick={() => setSide('exp')} />
            </SidebarSection>
          </div>
        </div>
      </div>
    </Section>
  )
}

/* ── Data ───────────────────────────────────────────────── */

const series = [3, 4, 4, 6, 5, 7, 9, 8, 11, 10, 14, 13, 16, 19, 18, 22, 21, 26, 25, 31]

function DataSection() {
  return (
    <Section id="data" title="Data" lede="Each series owns one colour everywhere it appears. Bars grow in once, staggered; after that, numbers just change in place.">
      <div className="grid gap-6 lg:grid-cols-2">
        <InsetCard icon={<Crosshair />} title="Objective" className="self-start">
          <div className="px-3 pt-1 pb-4 text-2xl font-medium text-fg-1">Close $50K in new business by Sep 30, the last day of Q3.</div>
          <RaisedCard className="flex flex-col gap-4 p-5">
            <Meter
              max={60}
              pace={23.5}
              target={50}
              segments={[
                { value: 28.5, label: 'booked', tone: 'positive', display: '$28.5k' },
                { value: 44, label: 'commit', tone: 'commit', display: '$44k' },
                { value: 52.5, label: 'best case', tone: 'forecast', display: '$52.5k' },
              ]}
              ticks={[{ at: 0, label: '$0' }, { at: 23.5, label: 'Pace' }, { at: 50, label: '$50k' }]}
            />
            <Divider />
            <Legend items={[{ display: '$28.5k', label: 'booked', tone: 'positive' }, { display: '$44k', label: 'commit', tone: 'commit' }, { display: '$52.5k', label: 'best case', tone: 'forecast' }]} />
          </RaisedCard>
        </InsetCard>
        <Card title="Visitors" description="Last 20 days" action={<Segmented value="d" onChange={() => {}} items={[{ id: 'd', label: 'Day' }, { id: 'w', label: 'Week' }]} />}>
          <div className="mb-4 grid grid-cols-3 gap-4">
            <Stat label="Visitors" value="1,284" delta={12.4} live />
            <Stat label="Pageviews" value="4,031" delta={8.1} />
            <Stat label="Bounce" value="38%" delta={-2.3} />
          </div>
          <AreaChart data={series} tone="accent" labels={series.map((_, i) => `Day ${i + 1}`)} />
        </Card>
        <Card title="Top pages">
          <BarList keyLabel="Page" rows={[{ key: '/', value: 842 }, { key: '/pricing', value: 391 }, { key: '/docs/self-host', value: 277 }, { key: '/auth/sign-up', value: 120 }, { key: '/changelog', value: 64 }]} />
        </Card>
        <Card title="Inline stats and score">
          <div className="flex flex-wrap gap-8">
            <InlineStat label="People" value="1,284" series="var(--accent)" active change={{ text: '+12%', tone: 'up' }} />
            <InlineStat label="Views" value="4,031" series="var(--fg-4)" change={{ text: '+8%', tone: 'up' }} />
            <InlineStat label="Bounced" value="38.0%" change={{ text: '0%', tone: 'flat' }} />
            <InlineStat label="Duration" value="2m 14s" change={{ text: '+4%', tone: 'up' }} />
          </div>
          <div className="mt-6 flex items-center gap-6">
            <ScoreRing score={67} size={88} />
            <div className="flex-1">
              <div className="text-lg text-fg-1">Needs work</div>
              <Sparkline data={[40, 44, 52, 50, 58, 61, 67]} tone="forecast" className="mt-2" />
            </div>
          </div>
        </Card>
      </div>
    </Section>
  )
}

/* ── Floating ───────────────────────────────────────────── */

function FloatingSection() {
  const [dockTab, setDockTab] = useState('live')
  const [open, setOpen] = useState(true)
  const dockRows = {
    live: [
      { label: 'Pages', value: '/auth/sign-up', count: 3 },
      { label: 'Referrers', value: 'Slack', icon: slackIcon, count: 2 },
      { label: 'Countries', value: 'Nigeria', icon: <span className="text-sm">🇳🇬</span>, count: 2 },
    ],
    people: [
      { label: 'Newest', value: 'Spectacular Bonobo', icon: <Orb seed="bonobo" size={16} /> },
      { label: 'Returning', value: '18 this hour', count: 18 },
    ],
  } as const
  return (
    <Section id="floating" title="Floating" lede="Dark, grainy and always on top. They enter with a short blur and a spring, and leave faster than they came.">
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="flex min-h-[340px] items-end justify-center rounded-xl bg-surface p-6 shadow-xs">
          <Dock
            value={dockTab}
            onChange={setDockTab}
            rows={[...(dockRows[dockTab as keyof typeof dockRows] ?? dockRows.live)]}
            tabs={[
              { id: 'trend', label: 'Trends', icon: <BarChart3 /> },
              { id: 'people', label: 'People', icon: <CircleUserRound /> },
              { id: 'live', label: 'Live', icon: <Globe />, count: 3 },
            ]}
          />
        </div>
        <div className="flex min-h-[340px] items-end justify-center rounded-xl bg-surface p-6 pt-12 shadow-xs">
          {open ? (
            <InversePopover
              open={open}
              onClose={() => setOpen(false)}
              rows={[
                { icon: <Type />, content: <span className="font-medium text-inverse-fg">Holloway rollout</span>, trailing: 'in 14m' },
                {
                  icon: <CircleUserRound />,
                  content: (
                    <>
                      <Avatar name="Susanna Reyes" src={faces[1]} size="lg" />
                      <span>Susanna,</span>
                      <Avatar name="William Hart" src={faces[2]} size="lg" />
                      <span>William</span>
                    </>
                  ),
                },
                { icon: <Video />, content: <a className="truncate text-inverse-accent underline decoration-[oklch(from_var(--inverse-accent)_l_c_h/0.45)] underline-offset-4" href="#floating">flags/checkout-v2</a> },
              ]}
              actions={
                <>
                  <Button variant="inverse" pill size="lg" className="text-lg">Pause rollout</Button>
                  <Button variant="inverse" pill size="lg" className="text-lg">Help me prep</Button>
                </>
              }
            />
          ) : (
            <Button onClick={() => setOpen(true)}>Show popover</Button>
          )}
        </div>
      </div>
    </Section>
  )
}

/* ── Conversation ───────────────────────────────────────── */

function TalkSection() {
  return (
    <Section id="talk" title="Conversation" lede="For the assistant and for comments. Their words sit on grey, yours on the accent tint. The assistant's answer is plain text, set larger, with nothing around it.">
      <div className="flex max-w-[720px] flex-col gap-3">
        <Bubble from="them" thread={{ people: faces.slice(0, 4).map((src, i) => ({ name: `Person ${i}`, src })), replies: 18 }}>
          Anything new on Holloway since Tuesday?
        </Bubble>
        <div className="flex flex-wrap items-center gap-1.5 pl-1">
          <Reaction emoji="👀" count={3} mine />
          <Reaction emoji="👆" count={1} />
          <MessageActions />
        </div>
        <Bubble from="me">Now, what are my next steps?</Bubble>
        <div className="mt-3 flex items-center gap-2 text-md text-fg-3">
          <span className="flex size-6 items-center justify-center rounded-full bg-raised shadow-xs"><Play className="size-3 fill-accent text-accent" /></span>
          Operate
        </div>
        <p className="pl-8 text-xl text-fg-1">
          Here is a summary of your open next steps. This week is <span className="font-medium">Mon Jun 1 to Sun Jun 7</span>, and none of your next steps fall inside it.
        </p>
        <div className="mt-2 flex items-center gap-2 pl-8">
          <SourceChip icon={slackIcon} label="Slack" />
          <SourceChip icon={<ArrowUpRight />} label="Direct" muted />
          <AvatarStack people={faces.slice(0, 3).map((src, i) => ({ name: `P${i}`, src }))} />
        </div>
      </div>
    </Section>
  )
}

/* ── Motion ─────────────────────────────────────────────── */

function MotionSection() {
  const [k, setK] = useState(0)
  const rows: [string, string, string][] = [
    ['--dur-1 · 120ms', 'Hover, press, colour', 'ease-out'],
    ['--dur-2 · 180ms', 'Toggles, icon swaps', 'ease-out'],
    ['--dur-3 · 240ms', 'Menus, panels, switch knob', 'ease-out'],
    ['--dur-4 · 320ms', 'Page level, tab pills', 'spring, bounce 0'],
  ]
  return (
    <Section id="motion" title="Motion" lede="Fast, interruptible, and absent where it would be noise. Enter with opacity, a little movement and a short blur; exit with less of each. Everything respects reduced motion.">
      <div className="grid gap-6 md:grid-cols-2">
        <div className="flex flex-col">
          {rows.map(([a, b, c]) => (
            <div key={a} className="grid grid-cols-[150px_1fr_auto] gap-3 border-b border-line py-2.5 text-base last:border-0">
              <span className="font-mono text-sm text-fg-2">{a}</span>
              <span className="text-fg-1">{b}</span>
              <span className="text-fg-3">{c}</span>
            </div>
          ))}
          <p className="mt-4 text-sm text-fg-3">
            Curves: out <code className="font-mono">cubic-bezier(0.2, 0, 0, 1)</code>, in-out <code className="font-mono">cubic-bezier(0.65, 0, 0.35, 1)</code>. Press is always scale 0.96.
          </p>
        </div>
        <div className="flex flex-col items-start gap-4 rounded-xl bg-surface p-5 shadow-xs">
          <Button onClick={() => setK((v) => v + 1)}>Replay the stagger</Button>
          <div className="flex w-full flex-col gap-2" key={k}>
            {['Pages', 'Sources', 'Countries', 'Devices'].map((t, i) => (
              <motion.div
                key={t}
                initial={{ opacity: 0, y: 8, filter: 'blur(4px)' }}
                animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
                transition={{ type: 'spring', duration: 0.4, bounce: 0, delay: i * 0.06 }}
                className="flex h-10 items-center rounded-lg bg-raised px-3 text-md text-fg-1 shadow-xs"
              >
                {t}
              </motion.div>
            ))}
          </div>
        </div>
      </div>
      <div className="mt-6 flex flex-wrap gap-2 text-sm text-fg-3">
        <Badge>Not animated: typing, scrolling, the command menu highlight on keys</Badge>
        <Badge><Flag className="size-3" /> Flags</Badge>
        <Badge><FlaskConical className="size-3" /> Experiments</Badge>
        <Badge><Bug className="size-3" /> Errors</Badge>
      </div>
    </Section>
  )
}
