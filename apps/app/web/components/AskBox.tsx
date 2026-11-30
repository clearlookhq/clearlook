import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { ArrowUp, ArrowUpRight, ChevronDown, Sparkles } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { ASK_APPS, ASK_ON, appOf, askPrompt, connectedApps, openAsk, rememberedApp, type AskApp } from '../lib/askApp'

/* ─────────────────────────────────────────────────────────
 * ASK: a question in a sentence (PRD 17.11)
 *   the box       one line that grows, a send button, three
 *                 starters built from what the project sends
 *   the answer    the model's sentence, labelled AI-generated
 *                 with the model's name, then Open as chart
 *                 (the builder, filled in, Save is yours) and
 *                 Show the query (the exact one that ran)
 *   no model      (the usual case: Clearlook holds no AI keys)
 *                 the same box hands the question to the
 *                 person's own AI app, project filled in; a
 *                 quiet row picks Claude, ChatGPT or Cursor
 *   motion        the answer rises 6px out of a 3px blur,
 *                 0.3s; while it thinks, the label breathes
 * ───────────────────────────────────────────────────────── */

type Status = { enabled: boolean; model: string; can_configure: boolean }
type Answer = { kind: 'trends' | 'funnels' | 'retention' | 'none'; title: string; def?: Record<string, unknown>; reply?: string; spec?: unknown; answer: string; model: string }

const EASE = [0.32, 0.72, 0, 1] as const

export function AskBox({
  project,
  autoFocus,
  context,
  starters: own,
}: {
  project: Pick<Project, 'id'> & { name?: string }
  autoFocus?: boolean
  /** what the question is about, sent with it ("About the Sources card on the Web overview") */
  context?: string
  starters?: string[]
}) {
  const status = useResource<Status>('/api/ask/status')
  const [q, setQ] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const [a, setA] = useState<{ q: string; answer: Answer } | null>(null)
  const [showQuery, setShowQuery] = useState(false)
  const box = useRef<HTMLTextAreaElement>(null)
  // no model on the server: the person's own AI app answers
  const [app, setApp] = useState<AskApp>(() => rememberedApp() ?? 'claude')
  const [conns, setConns] = useState<{ name: string; host: string }[] | null>(null)
  const [sent, setSent] = useState<AskApp | null>(null)
  useEffect(() => {
    let live = true
    connectedApps().then((c) => {
      if (!live) return
      setConns(c)
      const first = c.map(appOf).find(Boolean)
      if (!rememberedApp() && first) setApp(first)
    })
    return () => {
      live = false
    }
  }, [])

  useEffect(() => {
    if (autoFocus && status.data?.enabled) box.current?.focus()
  }, [autoFocus, status.data?.enabled])
  useEffect(() => {
    const el = box.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${Math.min(el.scrollHeight, 140)}px`
  }, [q])

  const ask = async (question = q) => {
    const text = question.trim()
    if (!text || busy) return
    if (!status.data?.enabled) {
      openAsk(app, askPrompt(project, text, context))
      setSent(app)
      return
    }
    setBusy(true)
    setErr(null)
    setShowQuery(false)
    try {
      const r = await api<Answer>(`/api/projects/${project.id}/ask`, { question: context ? `${context}: ${text}` : text })
      setA({ q: text, answer: r })
    } catch (e) {
      setErr((e as ApiError).message)
    } finally {
      setBusy(false)
    }
  }

  const open = () => {
    if (!a?.answer.def) return
    const key = Math.random().toString(36).slice(2, 10)
    try {
      sessionStorage.setItem(`ask.draft.${key}`, JSON.stringify({ def: a.answer.def, title: a.answer.title }))
    } catch {
      /* a private window: the builder opens with its defaults */
    }
    const kind = a.answer.kind === 'trends' ? '' : `kind=${a.answer.kind}&`
    navigate(`/p/${project.id}/insights?${kind}new=1&draft=${key}`)
  }

  const s = status.data
  if (!ASK_ON || !s) return null
  const handoff = !s.enabled // answered in the person's own AI app
  const appName = ASK_APPS.find((x) => x.id === app)!.label
  const linked = !conns || conns.some((c) => appOf(c) === app)

  const starters = own ?? ['How many people visited this week?', 'Which pages do people land on most?', 'Where do people drop off before signing up?']
  return (
    <div className="flex flex-col gap-3">
      <form
        onSubmit={(e) => (e.preventDefault(), ask())}
        className="group flex items-end gap-2 rounded-[16px] bg-raised p-2 pl-3.5 shadow-control hover-fine:not-focus-within:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-150 focus-within:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)]"
      >
        <Sparkles className="mb-2.5 size-4 shrink-0 text-fg-4" />
        <textarea
          ref={box}
          rows={1}
          value={q}
          maxLength={500}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) (e.preventDefault(), ask())
          }}
          placeholder={handoff ? `Ask ${appName} about your data, like: why did sign ups drop last week?` : 'Ask about your data, like: why did sign ups drop last week?'}
          aria-label="Ask a question about your data"
          className="min-h-9 flex-1 resize-none bg-transparent py-2 text-md leading-5 text-fg-1 outline-none placeholder:text-fg-4 [@media(pointer:coarse)]:text-[16px]"
        />
        <button
          type="submit"
          disabled={!q.trim() || busy}
          aria-label={handoff ? `Ask in ${appName}` : 'Ask'}
          title={handoff ? `Opens ${appName} with this question` : undefined}
          className="btn-solid press flex size-9 shrink-0 items-center justify-center rounded-full disabled:cursor-not-allowed"
        >
          {handoff ? <ArrowUpRight className="size-4" strokeWidth={2.25} /> : <ArrowUp className="size-4" strokeWidth={2.25} />}
        </button>
      </form>
      {handoff && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-1 text-sm">
          <span className="text-fg-4">Answers in</span>
          <div role="radiogroup" aria-label="Your AI app" className="flex items-center gap-0.5">
            {ASK_APPS.map((x) => (
              <button
                key={x.id}
                type="button"
                role="radio"
                aria-checked={app === x.id}
                onClick={() => (setApp(x.id), setSent(null))}
                className={`press h-7 rounded-[7px] px-2 transition-colors duration-150 ${app === x.id ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}
              >
                {x.label}
              </button>
            ))}
          </div>
          <span className="ml-auto text-fg-4">
            {sent ? (
              `Opened in ${ASK_APPS.find((x) => x.id === sent)!.label}.`
            ) : linked ? (
              'With your Clearlook numbers and links.'
            ) : (
              <a href={`/p/${project.id}/settings?tab=ai`} onClick={(e) => (e.preventDefault(), navigate(`/p/${project.id}/settings?tab=ai`))} className="text-fg-2 underline decoration-[var(--neutral-6)] underline-offset-2 hover-fine:text-fg-1">
                Connect {appName} to Clearlook first
              </a>
            )}
          </span>
        </div>
      )}
      {!a && !busy && starters.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {starters.map((x) => (
            <button key={x} type="button" onClick={() => (handoff ? (setQ(x), box.current?.focus()) : (setQ(x), ask(x)))} className="press rounded-full px-3 py-1.5 text-sm text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-5)] hover-fine:bg-pressed hover-fine:text-fg-1">
              {x}
            </button>
          ))}
        </div>
      )}
      <AnimatePresence mode="wait" initial={false}>
        {busy && (
          <motion.p key="busy" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} className="px-1 text-sm text-fg-3">
            <span className="animate-pulse motion-reduce:animate-none">Reading your events and running the numbers</span>
          </motion.p>
        )}
        {!busy && err && (
          <motion.p key="err" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} className="px-1 text-md text-danger-text">
            {err}
          </motion.p>
        )}
        {!busy && !err && a && (
          <motion.div
            key={a.q}
            initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
            animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
            transition={{ duration: 0.3, ease: EASE }}
            className="rounded-[16px] bg-raised p-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]"
          >
            <div className="px-4 pt-3.5 pb-3">
              <div className="mb-1.5 flex items-center gap-2 text-sm text-fg-4">
                <span className="rounded-full bg-pressed px-2 py-px text-[11px] font-medium text-fg-3">AI-generated</span>
                <span className="truncate">{a.answer.model}</span>
              </div>
              {a.answer.kind !== 'none' && <div className="text-md font-medium text-fg-1">{a.answer.title}</div>}
              <p className="mt-1 text-md leading-6 text-pretty text-fg-2">{a.answer.kind === 'none' ? a.answer.reply : a.answer.answer}</p>
            </div>
            {a.answer.kind !== 'none' && (
              <div className="rounded-[12px] bg-[var(--neutral-2)] px-3 py-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <Button size="sm" variant="primary" onClick={open}>
                    Open as chart
                  </Button>
                  <button type="button" onClick={() => setShowQuery((v) => !v)} aria-expanded={showQuery} className="press flex h-7 items-center gap-1 rounded-[7px] px-2 text-sm text-fg-3 hover-fine:text-fg-1">
                    Show the query <ChevronDown className={`size-3.5 transition-transform duration-200 ${showQuery ? 'rotate-180' : ''}`} />
                  </button>
                  <span className="ml-auto text-xs text-fg-4">Check the chart before you rely on it.</span>
                </div>
                {showQuery && <pre className="mt-2.5 max-h-[240px] overflow-auto rounded-[8px] bg-raised p-3 font-mono text-[12px] leading-5 text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{JSON.stringify(a.answer.spec, null, 2)}</pre>}
              </div>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
