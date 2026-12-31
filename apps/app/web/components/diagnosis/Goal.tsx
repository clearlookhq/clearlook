import { useState, type FormEvent } from 'react'
import { ChevronDown } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { ActionMenu } from '@platform/ui/components/product'
import { Wonder } from './Deep'
import { LOOK, Poster } from './Poster'
import { BAND, Dot, SURFACE } from './Verdict'
import type { Goal } from './types'

/* ─────────────────────────────────────────────────────────
 * WOULD IT DO ITS JOB FOR THE PERSON WHO LANDS ON IT?
 * Shared by the public check and the owner's Diagnosis
 *   kind    "We read this as a portfolio. Its job: get you hired."
 *           wrong? pick another, or say what it should do
 *   first   the three questions a visitor has, each with the site's
 *           own words for an answer
 * ───────────────────────────────────────────────────────── */

export function KindLine({ goal, kind, onKind, onWants, busy }: { goal: Goal; kind: string; /** nobody here may change it: no menu */ onKind?: (k: string) => void; /** its job in their own words; an answer is why it didn't work */ onWants?: (text: string) => Promise<string | void> | string | void; busy?: string }) {
  const [own, setOwn] = useState<string | null>(null)
  const [err, setErr] = useState('')
  const tell = async (e: FormEvent) => {
    e.preventDefault()
    if (!own?.trim()) return
    const why = await onWants?.(own.trim())
    if (why) setErr(why)
    else setOwn(null)
  }
  const k = goal.kinds.find((x) => x.id === kind)
  const guess = goal.kinds.find((x) => x.id === goal.kind)
  return (
    <div className="mb-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-1">
      <p className="text-lg text-pretty text-fg-2">
        {busy ? (
          busy
        ) : k ? (
          <>
            {goal.chosen ? 'You told us this is' : 'We read this as'} <span className="font-medium text-fg-1">{k.name}</span>. Its job: <span className="font-medium text-fg-1">{(goal.chosen && kind === goal.kind && goal.wants) || k.job}</span>.
          </>
        ) : guess ? (
          <>This may be {guess.name}. Tell us, and we look at what it needs.</>
        ) : (
          <>What is this site for? Tell us, and we look at what it needs.</>
        )}
      </p>
      {onKind && !busy && (
        <ActionMenu
          label="What is this site?"
          text={k ? (goal.chosen ? 'Change it' : 'Not right? Change it') : 'Choose'}
          icon={<ChevronDown aria-hidden />}
          actions={[...goal.kinds.filter((x) => x.id !== kind).map((x) => ({ id: x.id, label: x.name[0].toUpperCase() + x.name.slice(1), run: () => onKind(x.id) })), ...(onWants ? [{ id: 'own', label: 'Something else', run: () => (setErr(''), setOwn('')) }] : [])]}
        />
      )}
      {own !== null && !busy && (
        <form onSubmit={tell} className="flex w-full flex-wrap items-center gap-2">
          <input autoFocus value={own} onChange={(e) => (setErr(''), setOwn(e.target.value))} maxLength={120} aria-label="What should people do here?" placeholder="Get people to book a table" className="h-9 min-w-0 flex-1 basis-[240px] rounded-[9px] bg-raised px-3 text-[16px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none placeholder:text-fg-4 focus:shadow-[inset_0_0_0_1.5px_var(--accent)] sm:text-md" />
          <Button type="button" variant="ghost" onClick={() => setOwn(null)}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" disabled={!own.trim()}>
            Look again
          </Button>
          {err && (
            <p role="alert" className="w-full text-sm text-danger-text">
              {err}
            </p>
          )}
        </form>
      )}
    </div>
  )
}

const ASKED = { what: 'What is this?', who: 'Is it for me?', next: 'What do I do next?' }
const HEARD = { yes: ['In your words', 'oklch(0.6 0.15 155)'], title: ['Only in your title', 'oklch(0.68 0.15 70)'], unsure: ["We couldn't tell", 'oklch(0.7 0.01 255)'], no: ['Not seen', 'oklch(0.68 0.15 70)'] } as const
const SILENT = {
  what: ['The first lines don\'t say it outright.', 'Try: “[What it does] for [who it helps]”.'],
  who: ['We didn\'t see who it is for.', 'Say who you help, and the right people stay.'],
  next: ["We didn't see a clear next step on the first page.", 'One button with a verb is enough.'],
} as const
const LOOKS = { what: LOOK.found, who: LOOK.clicked, next: LOOK.converted }

export function First({ goal, kind }: { goal: Goal; kind: string }) {
  // everyone eats and shops: "is it for me?" only matters where the answer could be no
  const picky = ['software', 'studio', 'portfolio', ''].includes(kind)
  const shown = goal.first.filter((f) => f.id !== 'who' || f.answer === 'yes' || picky)
  if (!shown.length) return null
  const ask = goal.kinds.find((x) => x.id === kind)?.ask
  return (
    <section aria-label="The first few seconds" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">What a visitor learns in the first few seconds</h2>
        {ask && !goal.asks?.[kind]?.length && <p className="mt-0.5 text-sm text-pretty text-fg-3">And then they ask: {ask}</p>}
      </div>
      <div className={`grid gap-1 ${shown.length > 2 ? 'md:grid-cols-3' : 'md:grid-cols-2'}`}>
        {shown.map((f) => {
          const [word, tone] = HEARD[f.answer]
          const said = f.answer === 'yes' || f.quote
          return (
            <article key={f.id} className={`${SURFACE} overflow-hidden`}>
              <Poster {...LOOKS[f.id]} className="m-1 flex h-[calc(100%-8px)] min-h-[176px] flex-col justify-between gap-5 rounded-[6px] p-4">
                <span className="flex items-center justify-between gap-2">
                  <h3 className="text-lg font-semibold tracking-[-0.01em]">{ASKED[f.id]}</h3>
                  <span className="flex items-center gap-1.5 rounded-full bg-raised px-2 py-0.5 text-[12px] font-medium whitespace-nowrap text-fg-1 shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
                    <Dot tone={tone} /> {word}
                  </span>
                </span>
                {said ? (
                  <p className="text-[19px] leading-[25px] font-medium tracking-[-0.015em] text-pretty break-words text-fg-1">{f.quote ? `“${f.quote}”` : 'An email address to write to'}</p>
                ) : (
                  <span>
                    <p className="text-[17px] leading-[23px] font-medium tracking-[-0.01em] text-pretty text-fg-1">{SILENT[f.id][0]}</p>
                    {!f.own && <p className="mt-1 text-md text-pretty">{SILENT[f.id][1]}</p>}
                  </span>
                )}
                {f.own && (
                  <p className="text-md text-pretty break-words">
                    You already say it in {f.own.from === 'description' ? 'your description, which only Google shows' : f.own.path}: <span className="font-medium text-fg-1">“{f.own.text}”</span>
                  </p>
                )}
              </Poster>
            </article>
          )
        })}
      </div>
      <Wonder goal={goal} kind={kind} />
    </section>
  )
}
