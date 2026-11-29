import { useState, type ReactNode } from 'react'
import { Plus, ChevronRight, Copy, MessageSquareText, Sparkles } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import {
  MetricStrip, ScheduleCard, DateStepper, Dialog, AmountField, DashedChip, PillTabs, Breadcrumbs, CurrentPlan, PlanCard,
  Composer, CodeBlock, Code, Toc, StackPicker, StageRing, type Meeting, type Metric,
} from '@platform/ui/components/patterns'
import { slackIcon } from './sample'

function Section({ id, title, lede, children }: { id: string; title: string; lede?: ReactNode; children: ReactNode }) {
  return (
    <section id={id} className="scroll-mt-6">
      <h2 className="text-2xl text-fg-1">{title}</h2>
      {lede && <p className="mt-1.5 max-w-[640px] text-md text-fg-3">{lede}</p>}
      <div className="mt-6">{children}</div>
    </section>
  )
}

/* A tiny product mark for sample context ("Monograph"-like). Not a real brand. */
const ProjectMark = () => (
  <svg viewBox="0 0 16 16" className="size-4" aria-hidden>
    <path d="M2 13V3l4 6 4-6v10" fill="none" stroke="var(--commit)" strokeWidth="2.4" strokeLinejoin="round" />
    <path d="M12.5 3v10" stroke="var(--commit)" strokeWidth="2.4" opacity="0.6" />
  </svg>
)

/* ── Metrics ────────────────────────────────────────────── */

const weeks = ['13 to 19 Apr', '20 to 26 Apr', '27 Apr to 3 May', '4 to 10 May', '11 to 17 May', '18 to 24 May', '25 to 31 May']
const metricsA: Metric[] = [
  { label: 'Flags rolled out', value: 3, flag: { text: '3 overdue', tone: 'forecast' }, series: [5, 4, 2, 3, 4, 4, 3].map((v, i) => ({ label: weeks[i], value: v })) },
  { label: 'Experiments shipped', value: 2, flag: { text: '2 stalled', tone: 'forecast' }, series: [2, 3, 3, 2, 2, 1, 2].map((v, i) => ({ label: weeks[i], value: v })) },
]
const metricsB: Metric[] = [
  { label: 'Flags rolled out', value: 7, flag: { text: 'on track', tone: 'positive' }, series: [3, 4, 4, 5, 6, 6, 7].map((v, i) => ({ label: weeks[i], value: v })) },
  { label: 'Experiments shipped', value: 1, flag: { text: '4 stalled', tone: 'danger' }, series: [2, 3, 3, 2, 2, 1, 1].map((v, i) => ({ label: weeks[i], value: v })) },
]

export function MetricsSection() {
  const [wk, setWk] = useState(0)
  return (
    <Section id="metrics" title="Metrics" lede="Big ink numbers on faint dotted rules. The flag beside a label is the only colour, and it means something. Hover a sparkline for each week.">
      <div className="rounded-2xl bg-panel shadow-sm">
        <div className="flex flex-wrap items-center justify-end gap-2 border-b border-line px-5 py-3">
          <Button onClick={() => setWk(0)}>This week</Button>
          <DateStepper label={wk ? '25 to 31 May' : '1 to 7 Jun'} onPrev={() => setWk(1)} onNext={() => setWk(0)} />
          <Button variant="accent" square aria-label="New goal">
            <Plus strokeWidth={2} />
          </Button>
        </div>
        <div className="px-6 pt-8 pb-6 sm:px-10">
          <p className="mb-8 text-lg text-fg-2">
            {wk ? 'Seven flags out, one experiment shipped, four stalled last week.' : 'Three flags out and two experiments shipped this week, with two stalled.'}
          </p>
          <MetricStrip items={wk ? metricsB : metricsA} />
        </div>
      </div>
    </Section>
  )
}

/* ── Schedule ───────────────────────────────────────────── */

const days = [
  { name: 'Mon', date: '01' },
  { name: 'Tue', date: '02' },
  { name: 'Wed', date: '03' },
  { name: 'Thu', date: '04' },
]
const meetings: Meeting[] = [
  { day: 0, start: 9, end: 9.5, title: 'Demo call', people: 4, attendees: 'ada@northwind.dev, +1', related: { name: 'Northwind', amount: '$85k', stage: 0.3 }, past: true },
  { day: 0, start: 11, end: 11.5, title: 'Sales follow up', people: 3, attendees: 'kemi@lagosly.com, +2', related: { name: 'Lagosly', amount: '$123k', stage: 0.65 } },
  { day: 0, start: 13.5, end: 14.5, title: 'Self host review', people: 2, attendees: 'ops@harbor.io, +1', related: { name: 'Harbor', amount: '$100k', stage: 0.8 } },
  { day: 1, start: 11.5, end: 12, title: 'Ade x Joe', people: 2, attendees: 'hey@example.com, +1', related: { name: 'Forerunner', amount: '$50.5k', stage: 0.45 } },
  { day: 1, start: 13, end: 14, title: 'Demo call', people: 2, attendees: 'hey@example.com, +1', related: { name: 'Wager', amount: '$85k', stage: 0.55 } },
  { day: 3, start: 11, end: 11.5, title: 'Platform intro', people: 2, attendees: 'cto@quill.so, +1', related: { name: 'Quill', amount: '$40k', stage: 0.2 } },
]

export function ScheduleSection() {
  return (
    <Section id="schedule" title="Schedule" lede="One card, two views. Events are hatched tints with a bar in their colour; past ones go grey. The now line is accent with its time on the left end.">
      <ScheduleCard title="Your meetings this week" meetings={meetings} days={days} today={0} now={10.78} />
    </Section>
  )
}

/* ── Dialog ─────────────────────────────────────────────── */

export function DialogSection() {
  const [open, setOpen] = useState(false)
  const [amount, setAmount] = useState(1000)
  return (
    <Section id="dialog" title="Dialog" lede="Paper card on a blurred page, hairline dividers, one strong pill action whose label says exactly what will happen.">
      <div className="flex min-h-40 items-center justify-center rounded-xl bg-surface shadow-xs">
        <Button variant="primary" pill onClick={() => setOpen(true)}>
          Open dialog
        </Button>
      </div>
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        title="Buy extra events"
        description="Keep ingesting after you hit this month's limit."
        footer={
          <>
            <span className="flex flex-1 items-center gap-2.5 text-md text-fg-3">
              <StageRing value={0.25} tone="var(--fg-4)" size={20} />
              <span className="tabular">You get {(amount * 25).toLocaleString()} events</span>
            </span>
            <Button variant="primary" pill size="lg" onClick={() => setOpen(false)}>
              <span className="tabular">Buy ${amount.toLocaleString()} of events</span>
            </Button>
          </>
        }
      >
        <div className="mb-3 text-lg text-fg-1">Amount</div>
        <div className="flex flex-wrap gap-2.5">
          <AmountField value={amount} onChange={setAmount} />
          {[50, 200, 500].map((n) => (
            <DashedChip key={n} onClick={() => setAmount((a) => a + n)}>
              + ${n}
            </DashedChip>
          ))}
        </div>
      </Dialog>
    </Section>
  )
}

/* ── Plans ──────────────────────────────────────────────── */

export function PlansSection() {
  const [tab, setTab] = useState<'plan' | 'invoices'>('plan')
  const [bill, setBill] = useState<'monthly' | 'yearly'>('monthly')
  return (
    <Section id="plans" title="Plans" lede="Settings pages: breadcrumbs, pill tabs, a current plan card with a grey footer band, and two plan cards where the next step is the only ink button.">
      <div className="rounded-2xl bg-panel p-6 shadow-sm sm:p-10">
        <Breadcrumbs home items={['Organization', 'Billing']} />
        <h3 className="mt-6 text-2xl text-fg-1">Plan</h3>
        <div className="mt-4">
          <PillTabs value={tab} onChange={setTab} items={[{ id: 'plan', label: 'Current plan' }, { id: 'invoices', label: 'Invoices' }]} />
        </div>
        <div className="mt-4">
          <CurrentPlan name="Cloud" price="$20" note="Your subscription renews on Apr 7, 2027." />
        </div>
        <h4 className="mt-10 text-md font-medium text-fg-1">Manage plan</h4>
        <p className="text-md text-fg-3">Compare plans and pick the one that fits.</p>
        <div className="mt-4">
          <PillTabs value={bill} onChange={setBill} items={[{ id: 'monthly', label: 'Billed monthly' }, { id: 'yearly', label: 'Billed yearly' }]} />
        </div>
        <div className="mt-4 grid gap-4 md:grid-cols-2">
          <PlanCard
            name="Cloud"
            blurb="For small teams moving fast"
            price={bill === 'monthly' ? '$20' : '$16'}
            inherits="Everything in self host, plus:"
            features={['Managed upgrades', 'Daily backups', 'Session replay storage', 'Email support']}
            current
          />
          <PlanCard
            name="Scale"
            blurb="For teams shipping at volume"
            price={bill === 'monthly' ? '$200' : '$160'}
            inherits="Everything in Cloud, plus:"
            features={['Unlimited projects', 'SSO and audit logs', 'Warehouse sync', 'Dedicated support and SLA']}
            featured
          />
        </div>
      </div>
    </Section>
  )
}

/* ── Composer ───────────────────────────────────────────── */

export function ComposerSection() {
  const [sent, setSent] = useState<string[]>([])
  const ctx = { icon: <ProjectMark />, name: 'Northwind', id: 'FLAG-142' }
  return (
    <Section id="composer" title="Composer" lede="Ask anything about your data. The context strip says what Claude can see; the lock says who else can; the send button wakes only when there is something to send.">
      <div className="grid items-start gap-6 lg:grid-cols-3">
        <Composer context={ctx} attachments={[{ name: 'Checkout_funnel_export.csv', kind: 'CSV' }]} onSend={(t) => setSent((s) => [t, ...s])} />
        <Composer context={ctx} onSend={(t) => setSent((s) => [t, ...s])} />
        <Composer glow onSend={(t) => setSent((s) => [t, ...s])} />
      </div>
      {sent.length > 0 && (
        <ul className="mt-4 flex flex-col gap-1 text-md text-fg-2">
          {sent.map((t, i) => (
            <li key={i} className="flex items-center gap-2">
              <MessageSquareText className="size-4 text-fg-4" /> {t}
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

/* ── Docs ───────────────────────────────────────────────── */

const toc = ['Start here', 'First request', 'What the SDK handles', 'What it is not for', 'Read next']

export function DocsSection() {
  const [active, setActive] = useState(toc[2])
  return (
    <Section id="docs" title="Docs" lede="Docs live inside the product, in the same materials: a stack picker, a quiet sidebar, generous reading text, code on paper, and the page outline on the right.">
      <div className="overflow-hidden rounded-2xl bg-panel shadow-sm">
        <div className="grid gap-8 p-6 lg:grid-cols-[220px_1fr_180px] lg:p-8">
          <aside className="hidden flex-col gap-6 lg:flex">
            <StackPicker rows={[{ key: 'SDK', value: 'JavaScript' }, { key: 'Source', value: <>{slackIcon} Slack</> }]} />
            <nav className="flex flex-col gap-0.5 text-base">
              <div className="px-3 pb-1 text-sm text-fg-4">Overview</div>
              {['Introduction', 'Install', 'Identify users', 'Capture events', 'Flags'].map((t) => (
                <a key={t} href="#docs" className={t === 'Introduction' ? 'rounded-[8px] bg-pressed px-3 py-1.5 text-fg-1' : 'rounded-[8px] px-3 py-1.5 text-fg-2 hover-fine:bg-hover'}>
                  {t}
                </a>
              ))}
              <div className="px-3 pt-4 pb-1 text-sm text-fg-4">Actions</div>
              {['Events', 'Persons', 'Cohorts'].map((t) => (
                <a key={t} href="#docs" className="flex items-center justify-between rounded-[8px] px-3 py-1.5 text-fg-2 hover-fine:bg-hover">
                  {t} <ChevronRight className="size-3.5 text-fg-4" />
                </a>
              ))}
            </nav>
          </aside>
          <article className="min-w-0">
            <Breadcrumbs items={['SDK', 'JavaScript', 'Introduction']} />
            <h3 className="mt-4 text-3xl text-fg-1">Introduction</h3>
            <p className="mt-6 text-lg text-fg-2">
              The SDK sends events to <span className="font-medium text-fg-1">your own server</span>, in batches, and never blocks your page. If the server is down it waits and
              tries again; nothing you do in the app depends on it.
            </p>
            <h4 className="mt-8 text-xl text-fg-1">First request</h4>
            <p className="mt-3 text-lg text-fg-2">Every event goes to one endpoint:</p>
            <div className="mt-3">
              <CodeBlock code="https://your-server.example/v1/capture/{projectKey}" />
            </div>
            <p className="mt-4 text-lg text-fg-2">
              Use <Code>capture</Code> for events, <Code>identify</Code> for people and <Code>isEnabled</Code> for flags. Keep your server key on the server, never in
              browser code.
            </p>
          </article>
          <aside className="hidden lg:block">
            <Toc items={toc} active={active} onPick={setActive} />
            <div className="mt-6 flex flex-col gap-2 text-base text-fg-2">
              <button className="flex items-center gap-2 hover-fine:text-fg-1">
                <Copy className="size-4 text-fg-4" /> Copy as markdown
              </button>
              <button className="flex items-center gap-2 hover-fine:text-fg-1">
                <Sparkles className="size-4 text-fg-4" /> Ask Claude
              </button>
            </div>
          </aside>
        </div>
      </div>
    </Section>
  )
}
