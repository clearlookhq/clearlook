import { Children, useState, type ReactNode } from 'react'
import { ArrowUpRight, Ban, CalendarClock, Check, CircleCheck, Copy, EyeOff, Lock, RefreshCw, Sparkles, ThumbsUp } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { ActionMenu, useCopy } from '@platform/ui/components/product'
import { api, type ApiError } from '../../lib/api'
import { ago } from '../../lib/time'
import { Dialog } from '../Dialog'
import { FormError } from '../ErrorNote'
import { canShow, type Spot } from './Deep'
import { LOOK, PLAIN, Poster, Scene, tones } from './Poster'
import { Spotted } from './Marked'
import { Words } from './Words'
import { BAND, Dot, Facts, SURFACE } from './Verdict'
import { day, type Fact, type Issue, type Report, type From } from './types'

/* ─────────────────────────────────────────────────────────
 * ONE THING TO FIX
 *   card     the problem drawn, its name, how many it touches and
 *            how big the job is
 *   dialog   the same picture, the steps, what we saw
 *   actions  Fix with my agent (a prompt, per tool) · I fixed this ·
 *            … can't change it, ignore, this is wrong
 *   after    "You said this is fixed on 3 December" with Check now,
 *            which looks at the live page and says fixed, still
 *            there or can't tell
 * ───────────────────────────────────────────────────────── */

const EFFORT: Record<string, { word: string; n: number }> = { small: { word: 'Small job', n: 1 }, medium: { word: 'Part of a day', n: 2 }, large: { word: 'Big job', n: 3 } }
const SURE = { high: { word: 'Sure', n: 3 }, medium: { word: 'Fairly sure', n: 2 }, low: { word: 'A guess', n: 1 } }

type Act = 'fixed' | 'ignored' | 'intentional' | 'cant_change' | 'wrong' | 'helped' | 'show'

export function AgentMenu({ issue, onUse }: { issue: Issue; onUse?: (tool: string) => void }) {
  const { done, copy } = useCopy()
  const shell = (p: string) => p.replace(/'/g, "'\\''")
  return (
    <ActionMenu
      label="Fix with my agent"
      text={done ? 'Copied' : 'Fix with my agent'}
      icon={done ? <Check aria-hidden /> : <Sparkles aria-hidden />}
      actions={([
        { id: 'cursor', label: 'Open in Cursor', icon: <ArrowUpRight />, run: () => (location.href = `cursor://anysphere.cursor-deeplink/prompt?text=${encodeURIComponent(issue.prompt_agent)}`) },
        { id: 'claude', label: 'Copy for Claude Code', icon: <Copy />, run: () => void copy(`claude '${shell(issue.prompt_agent)}'`) },
        { id: 'codex', label: 'Copy for Codex', icon: <Copy />, run: () => void copy(`codex '${shell(issue.prompt_agent)}'`) },
        { id: 'copilot', label: 'Copy for Copilot', icon: <Copy />, run: () => void copy(issue.prompt_agent) },
        { id: 'builder', label: 'Copy for Lovable, Bolt or v0', icon: <Copy />, run: () => void copy(issue.prompt_builder) },
      ]).map((a) => ({ ...a, run: () => (a.run(), onUse?.(a.id)) }))}
    />
  )
}

/** three bars, n of them filled: how big, how sure */
function Level({ n, word, label }: { n: number; word: string; label: string }) {
  return (
    <span className="flex items-center gap-2 text-sm whitespace-nowrap text-fg-2">
      <span aria-hidden className="flex items-end gap-[2px]">
        {[1, 2, 3].map((i) => (
          <span key={i} className={`w-[4px] rounded-[1.5px] ${i <= n ? 'bg-[var(--fg-2)]' : 'bg-[var(--neutral-6)]'}`} style={{ height: 3 + i * 3 }} />
        ))}
      </span>
      <span className="sr-only">{label}: </span>
      {word}
    </span>
  )
}
const unit = (i: Issue) => (i.source === 'search_console' ? 'times a week on Google' : 'visits a week')

export function FixCard({ issue, rep, projectId, rank, wide = false, onOpen }: { issue: Issue; rep: Report; projectId: From; /** none: we are not sure of this one */ rank?: number; /** on its own in the row: the picture sits beside the words */ wide?: boolean; onOpen: () => void }) {
  const effort = EFFORT[issue.effort]
  return (
    <article id={`issue-${issue.id}`} aria-label={issue.title} className={`${SURFACE} group relative flex scroll-mt-20 flex-col overflow-hidden ${wide ? 'sm:flex-row' : ''} transition-[box-shadow,translate] duration-200 ease-[cubic-bezier(0.32,0.72,0,1)] hover-fine:-translate-y-0.5 hover-fine:shadow-[0_0_0_1px_var(--neutral-5),0_14px_28px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.4)]`}>
      <Poster {...PLAIN} className={`m-1 flex h-[212px] items-center justify-center rounded-[6px] ${wide ? 'sm:w-[56%] sm:shrink-0' : ''}`}>
        <span aria-hidden={rank == null} className="absolute top-2 left-3.5 text-[40px] leading-[48px] font-semibold tracking-[-0.04em] tabular-nums" style={{ color: tones(LOOK[issue.stage].hue).mark }}>{rank ?? '?'}</span>
        <div aria-hidden className={`origin-center scale-[0.74] translate-x-3`}>
          <Scene rep={rep} projectId={projectId} issue={issue} />
        </div>
      </Poster>
      <div className={`flex flex-1 flex-col px-4 pt-3 pb-4 ${wide ? 'sm:px-6 sm:pt-6' : ''}`}>
        <h3 className="text-lg leading-6 font-semibold tracking-[-0.01em] text-balance text-fg-1">{issue.title}</h3>
        {rank == null && <p className="mt-1 text-md text-fg-3">Maybe. We can't say it costs you visitors.</p>}
        {issue.why && <p className="mt-1.5 text-md text-pretty text-fg-2">{issue.why}</p>}
        {issue.affected > 0 && (
          <p className="mt-1.5 flex items-baseline gap-1.5 text-md text-fg-3">
            <span className="text-[22px] leading-7 font-semibold tracking-[-0.03em] text-fg-1 tabular-nums">{issue.affected.toLocaleString()}</span> {unit(issue)}
          </p>
        )}
        <div className="mt-auto flex items-center justify-between gap-3 pt-4">
          {issue.marked_at ? <span className="text-sm text-fg-3">Marked fixed</span> : effort ? <Level {...effort} label="Work" /> : <span />}
          <Button size="sm" onClick={onOpen} aria-label={`How to fix: ${issue.title}`} className="after:absolute after:inset-0">
            How to fix it
          </Button>
        </div>
      </div>
    </article>
  )
}

/** a Block whose surface is a row of cards */
export function Cards({ title, help, action, children }: { title: string; help?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className={`${BAND} mt-6`}>
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-3 pb-2.5">
        <div className="min-w-0">
          <h2 className="text-md font-medium text-fg-1">{title}</h2>
          {help && <p className="mt-0.5 text-sm text-pretty text-fg-3">{help}</p>}
        </div>
        {action}
      </div>
      <div className={`grid gap-1 ${['', 'sm:grid-cols-2'][Children.toArray(children).length - 1] ?? 'sm:grid-cols-2 lg:grid-cols-3'}`}>{children}</div>
    </section>
  )
}

type Verified = { status: 'fixed' | 'still_there' | 'cant_tell'; text: string; evidence: Fact[] | null }

export function FixDialog({ issue, rep, projectId, onClose, onChanged, canEdit, possible, onPrompt, onSpot, onSaid, drafts }: { /** problems this server's AI can write a draft for */ drafts?: string[]; issue: Issue | null; rep: Report; projectId: From; onClose: () => void; onChanged: () => void; canEdit: boolean; possible: boolean; onPrompt?: (tool: string) => void; /** shows a quote on the page it is from */ onSpot?: (s: Spot) => void; /** someone who isn't the owner has something to say about it */ onSaid?: (said: 'wrong' | 'intentional' | 'helped') => void }) {
  const [busy, setBusy] = useState<Act | 'verify' | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [seen, setSeen] = useState<(Verified & { id: string }) | null>(null)
  // keeps its words while the dialog fades out
  const [last, setLast] = useState(issue)
  if (issue && issue !== last) setLast(issue)
  const x = issue ?? last
  if (!x) return null
  const close = () => (onClose(), setErr(null), setSeen(null))
  const act = async (action: Act) => {
    setBusy(action)
    setErr(null)
    try {
      await api(`/api/projects/${projectId}/diagnosis/issues/${x.id}`, { action })
      onChanged()
      close()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  const verify = async () => {
    setBusy('verify')
    setErr(null)
    try {
      const v = await api<Verified>(`/api/projects/${projectId}/diagnosis/issues/${x.id}/verify`, {})
      setSeen({ ...v, id: x.id })
      if (v.status === 'fixed') setTimeout(() => (onChanged(), close()), 2500)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  // "I fixed this" is looked at there and then, so nobody has to wait for tonight to hear it isn't live
  const said = async () => {
    setBusy('fixed')
    setErr(null)
    try {
      await api(`/api/projects/${projectId}/diagnosis/issues/${x.id}`, { action: 'fixed' })
    } catch (e) {
      setErr(e as ApiError)
      setBusy(null)
      return
    }
    onChanged()
    await verify()
  }
  const effort = EFFORT[x.effort]
  const quote = (x.quotes ?? []).find((q) => canShow(rep, q))
  return (
    <Dialog
      open={!!issue}
      onClose={close}
      width={640}
      title={x.title}
      help={x.text}
      footer={
        <>
          {canEdit && (
            <span className="mr-auto flex items-center gap-1">
              <ActionMenu
                label="More for this problem"
                actions={[
                  { id: 'cant', label: "I can't change this", icon: <Lock />, run: () => act('cant_change') },
                  { id: 'meant', label: 'This is intentional', icon: <CircleCheck />, run: () => act('intentional') },
                  { id: 'ignore', label: 'Ignore', icon: <EyeOff />, run: () => act('ignored') },
                  { id: 'wrong', label: 'This is wrong', icon: <Ban />, run: () => act('wrong') },
                  { id: 'helped', label: 'This helped', icon: <ThumbsUp />, run: () => act('helped') },
                ]}
              />
              {!x.marked_at && (
                <Button variant="ghost" disabled={!!busy} onClick={said}>
                  I fixed this
                </Button>
              )}
            </span>
          )}
          {onSaid && (
            <span className="mr-auto">
              <ActionMenu
                label="Say what you think of this"
                actions={[
                  { id: 'helped', label: 'This helped', icon: <ThumbsUp />, run: () => onSaid('helped') },
                  { id: 'meant', label: 'This is intentional', icon: <CircleCheck />, run: () => (onSaid('intentional'), close()) },
                  { id: 'wrong', label: 'This is wrong', icon: <Ban />, run: () => (onSaid('wrong'), close()) },
                ]}
              />
            </span>
          )}
          {canEdit && (
            <Button disabled={!!busy} onClick={verify} leading={<RefreshCw className={busy === 'verify' ? 'animate-spin motion-reduce:animate-none' : ''} aria-hidden />}>
              {busy === 'verify' ? 'Looking' : 'Is it fixed?'}
            </Button>
          )}
          <AgentMenu issue={x} onUse={onPrompt} />
        </>
      }
    >
      {x.marks ? (
        <Poster {...LOOK[x.stage]} className="flex h-[250px] items-end justify-center rounded-[12px]">
          <Spotted issue={x} projectId={projectId} />
        </Poster>
      ) : (
        <Poster {...LOOK[x.stage]} className="flex h-[226px] items-center justify-center rounded-[12px]">
          <div aria-hidden className="scale-90">
            <Scene rep={rep} projectId={projectId} issue={x} />
          </div>
        </Poster>
      )}
      {x.why && (
        <section className="pt-4">
          <h4 className="text-sm text-fg-3">Why it matters</h4>
          <p className="mt-0.5 text-md text-pretty text-fg-1">{x.why}</p>
        </section>
      )}
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 py-4">
        <Level {...SURE[x.confidence]} label="How sure we are" />
        {effort && <Level {...effort} label="Work" />}
        {x.wait && (
          <span className="flex min-w-0 items-center gap-2 text-sm text-fg-2">
            <CalendarClock aria-hidden className="size-4 shrink-0 text-fg-3" strokeWidth={1.75} /> <span className="sr-only">After the fix: </span>
            {x.wait.split(/(?<=\.)\s/)[0]}
          </span>
        )}
      </div>
      {(x.steps ?? []).length > 0 && (
        <ol className="border-t border-[var(--neutral-4)] pt-4">
          {x.steps!.map((s, i, all) => (
            <li key={i} className="relative grid grid-cols-[26px_minmax(0,1fr)] gap-x-3 pb-4">
              {i < all.length - 1 && <span aria-hidden className="absolute top-7 bottom-1 left-[12.5px] w-px bg-[var(--neutral-5)]" />}
              <span className="flex size-[26px] items-center justify-center rounded-full bg-[var(--neutral-3)] text-sm font-medium text-fg-1 tabular-nums">{i + 1}</span>
              <span className="self-center text-md text-pretty break-words text-fg-1">{s}</span>
            </li>
          ))}
        </ol>
      )}
      <Words key={x.id} issue={x} projectId={projectId} canDraft={canEdit && !!drafts?.includes(x.id)} />
      {(x.evidence ?? []).length > 0 && (
        <section className="border-t border-[var(--neutral-4)] py-4">
          <h4 className="mb-2 text-sm text-fg-3">What we saw</h4>
          <Facts facts={x.evidence!} />
          {onSpot && quote && (
            <Button size="sm" className="mt-3" onClick={() => (close(), onSpot({ path: x.pages?.[0], quote }))}>
              See it in the page&apos;s words
            </Button>
          )}
        </section>
      )}
      {x.fixed_when && (
        <section className="border-t border-[var(--neutral-4)] py-4">
          <h4 className="text-sm text-fg-3">Fixed when we see</h4>
          <p className="mt-0.5 text-md text-pretty break-words text-fg-1">{x.fixed_when}</p>
        </section>
      )}
      {x.reopened_at && <p className="pb-3 text-md text-fg-2">This came back on {day(x.reopened_at)} after it was fixed.</p>}
      {x.marked_at && !seen && (
        <p className="pb-3 text-md text-fg-2">
          {x.marked_by === 'agent' ? 'Your agent said this was fixed' : 'You said this was fixed'} {ago(x.marked_at)}. We still see it.
        </p>
      )}
      {possible && <p className="pb-3 text-sm text-fg-3">We are not sure enough to call this the reason.</p>}
      {seen && seen.id === x.id && (
        <div role="status" className="mb-3 rounded-[10px] bg-[var(--neutral-2)] px-4 py-3">
          <p className="flex items-center gap-2 text-md font-medium text-fg-1">
            <Dot tone={seen.status === 'fixed' ? 'var(--positive)' : seen.status === 'still_there' ? 'var(--warning)' : 'var(--neutral-8)'} />
            {{ fixed: 'Fixed', still_there: 'Still there', cant_tell: "Can't tell yet" }[seen.status]}
          </p>
          <p className="mt-1 text-md text-pretty text-fg-2">{seen.text}</p>
        </div>
      )}
      <FormError error={err} />
    </Dialog>
  )
}
