import { useEffect, useState } from 'react'
import { buttonClass } from '@platform/ui/components/primitives'
import { Check, X } from 'lucide-react'
import { CopyButton } from '@platform/ui/components/product'
import { api, type Project } from '../lib/api'
import { Snippet } from './ConnectSite'

/* The setup checklist in analytics (PRD PA-67). Shown on the product analytics pages once the
 * first event has arrived, while something is left to do; once all three are ticked it goes away
 * on its own (and stays gone), or someone hides it sooner. While anything is open it asks again
 * every 5 seconds, so a tick lands within 10. Drawn as the Settings panel: the heading on the
 * soft grey, the steps as white rows split by hairlines. */

type Item = { done: boolean; at?: string; event?: string; skipped?: boolean }
type List = { event: Item; identified: Item; custom: Item; dismissed: boolean }

const when = (iso?: string) =>
  iso ? new Date(iso).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) : ''

/* Each open step says what it gives you in plain words, then offers two ways to do it: a prompt
 * for your own AI (it reads this server's setup guide and does the work in your code), or the
 * code for a developer. A step that does not fit the site can be set aside. */
const base = () => location.origin

const STEPS = [
  {
    key: 'event',
    title: 'Your site is sending visits',
    body: 'The script is on your site and page views are arriving.',
    code: '',
    prompt: () => '',
    skip: '',
    done: (i: Item) => `First visit ${when(i.at)}`,
  },
  {
    key: 'identified',
    title: 'See one person across devices',
    body: 'If people sign in to your site, link their visits to their account. You see one person on their phone and laptop, not two strangers.',
    code: `// once someone agrees to tracking\nclearlook.setConsent('granted')\n// after they sign in\nclearlook.identify(user.id, { email: user.email })\n// when they sign out\nclearlook.reset()`,
    prompt: () =>
      `Read ${base()}/SKILL.md, the Clearlook setup guide. My site already sends page views to Clearlook. Add step 4, Users: when someone signs in, identify them by their user id, and reset on sign out. Only turn on identified mode after the visitor agrees: use my site's consent banner if it has one, and ask me first if it doesn't.`,
    skip: 'My site has no sign in',
    done: (i: Item) => (i.done ? `First person linked ${when(i.at)}` : 'Set aside: no sign in'),
  },
  {
    key: 'custom',
    title: 'Count the actions that matter',
    body: 'Page views show where people go. Add the moments you care about, like a sign up or a purchase, and see how many get there.',
    code: `clearlook.capture('Signed up', { plan: 'pro' })`,
    prompt: () =>
      `Read ${base()}/SKILL.md, the Clearlook setup guide. My site already sends page views to Clearlook. Add step 5, Custom events: find the three or four most important actions in my app, like signing up, starting a trial or paying, show me the list, then send a Clearlook event for each one I keep.`,
    skip: 'Not now',
    done: (i: Item) => (i.done ? `“${i.event}” arrived ${when(i.at)}` : 'Set aside for now'),
  },
] as const

export function SetupChecklist({ project }: { project: Project }) {
  const [list, setList] = useState<List | null>(null)
  const [hidden, setHidden] = useState(false)
  const path = `/api/projects/${project.id}/setup-checklist`
  const open = !!list && !list.dismissed && !hidden
  const settled = (i: Item) => i.done || !!i.skipped
  const complete = !!list && list.event.done && settled(list.identified) && settled(list.custom)
  const [code, setCode] = useState(false)

  useEffect(() => {
    let alive = true
    let t: ReturnType<typeof setInterval> | undefined
    const look = async () => {
      try {
        const l = await api<List>(path)
        if (!alive) return
        setList(l)
        if (l.dismissed || (l.event.done && (l.identified.done || l.identified.skipped) && (l.custom.done || l.custom.skipped))) clearInterval(t)
      } catch {
        /* keep what we had */
      }
    }
    look()
    t = setInterval(() => document.visibilityState === 'visible' && look(), 5000)
    return () => ((alive = false), clearInterval(t))
  }, [path])

  const can = project.role !== 'viewer'
  // all done: nothing left to ask, so it goes for good
  useEffect(() => {
    if (complete && list && !list.dismissed && can) api(`${path}/dismiss`, {}).catch(() => {})
  }, [complete, list, can, path])
  if (!open || !list || complete) return null
  const hide = () => {
    setHidden(true)
    if (can) api(`${path}/dismiss`, {}).catch(() => {})
  }
  const count = STEPS.filter((s) => settled(list[s.key])).length
  const next = STEPS.find((s) => !settled(list[s.key]))
  const skip = (item: string) => {
    setCode(false)
    api<List>(`${path}/skip`, { item }).then(setList).catch(() => {})
  }

  return (
    <div className="mx-auto w-full max-w-[1120px] px-4 pt-6 sm:px-8">
      <section aria-labelledby="setup-checklist" className="rounded-[14px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
        <header className="flex items-center gap-2 py-1.5 pr-1.5 pl-4">
          <h2 id="setup-checklist" className="text-md font-medium text-fg-1">
            Finish setting up
          </h2>
          <span className="text-sm text-fg-3 tabular-nums">{count} of 3</span>
          <button
            type="button"
            onClick={hide}
            aria-label="Hide the checklist"
            title={can ? undefined : 'Hidden until you reload'}
            className="press ml-auto flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1"
          >
            <X className="size-4" />
          </button>
        </header>
        <ol className="flex flex-col divide-y divide-[var(--neutral-4)] rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]">
          {STEPS.map((s) => {
            const item = list[s.key]
            const current = s === next
            const ok = settled(item)
            return (
              <li key={s.key} className="flex gap-3 px-5 py-3.5">
                <span
                  className={`mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full ${item.done ? 'bg-positive text-white' : ok ? 'bg-[var(--neutral-6)] text-white' : current ? 'shadow-[inset_0_0_0_1.5px_var(--fg-3)]' : 'shadow-[inset_0_0_0_1.5px_var(--neutral-7)]'}`}
                  aria-hidden
                >
                  {item.done && <Check className="size-2.5" strokeWidth={3.5} />}
                  {!item.done && ok && <X className="size-2.5" strokeWidth={3} />}
                </span>
                <div className="flex min-w-0 max-w-[600px] flex-1 flex-col gap-3">
                  <div className="flex flex-col gap-0.5">
                    <span className={`text-md leading-5 ${ok ? 'text-fg-3' : 'font-medium text-fg-1'}`}>
                      {s.title}
                      <span className="sr-only">{item.done ? ', done' : ok ? ', set aside' : ', not yet'}</span>
                    </span>
                    <span className="text-sm leading-5 text-pretty text-fg-3">{ok ? s.done(item) : s.body}</span>
                  </div>
                  {current && s.code && (
                    <>
                      <div className="flex flex-wrap items-center gap-2">
                        <CopyButton text={s.prompt()} label="Copy prompt for your AI" />
                        <button type="button" onClick={() => setCode((c) => !c)} aria-expanded={code} className={buttonClass({ variant: 'ghost', size: 'md' })}>
                          {code ? 'Hide code' : 'Show code'}
                        </button>
                        {can && (
                          <button type="button" onClick={() => skip(s.key)} className={buttonClass({ variant: 'ghost', size: 'md', className: 'text-fg-3' })}>
                            {s.skip}
                          </button>
                        )}
                      </div>
                      <span className="text-sm text-pretty text-fg-3">Paste it into Claude, ChatGPT or Cursor with your site's code open. It ticks here by itself once it works.</span>
                      {code && (
                        <div className="flex flex-col gap-2">
                          <Snippet text={s.code} />
                          <div className="flex items-center gap-3">
                            <CopyButton text={s.code} label="Copy code" size="sm" />
                            <span className="flex items-center gap-1.5 text-sm text-fg-3" role="status">
                              <span className="size-1.5 animate-pulse rounded-full bg-positive motion-reduce:animate-none" aria-hidden /> Listening for it
                            </span>
                          </div>
                        </div>
                      )}
                    </>
                  )}
                </div>
              </li>
            )
          })}
        </ol>
      </section>
    </div>
  )
}
