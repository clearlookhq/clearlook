import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { ArrowUp, ArrowUpRight, ChartLine, Footprints, Globe2, MousePointerClick, X, type LucideIcon } from 'lucide-react'
import { PillSelect } from '@platform/ui/components/product'
import { api, useResource, type ApiError } from '../lib/api'
import { navigate } from '../lib/router'
import { ASK_APPS, appOf, askPrompt, connectedApps, openAsk, rememberedApp, type AskApp } from '../lib/askApp'

/* ─────────────────────────────────────────────────────────
 * ASK PANEL (Databuddy PRD AK-1)
 *   The sparkle by the theme switcher opens it; it docks to the
 *   right, split off by the same hairline and tint as the side nav,
 *   its header lined up with the top bar.
 *   bottom-up     suggestions for this page, then the composer
 *                 card: the question, and a toolbar with the app
 *                 that answers (Claude, ChatGPT, Cursor) and send
 *   answers       in the person's own AI app (no model keys in
 *                 Clearlook); a server with its own model
 *                 (PLATFORM_AI) answers here instead
 *   context       "Ask about this" on a card opens the panel with
 *                 that card as the question's context
 *   motion        the panel slides its width open, 0.25s; the
 *                 sent question rises 6px out of a 3px blur
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
export const ASK_WIDTH = 388

type Status = { enabled: boolean; model: string }
type Answer = { kind: string; title: string; answer: string; reply?: string; model: string }
type Turn = { q: string; app?: AskApp; answer?: Answer; error?: string; busy?: boolean }

/** what Ask is about right now: a card's context and its starters (from "Ask about this") */
export type AskTopic = { context?: string; starters?: string[] }

/** opens the panel from anywhere ("Ask about this" on a card) */
export function askAbout(topic: AskTopic) {
  window.dispatchEvent(new CustomEvent<AskTopic>('clearlook:ask', { detail: topic }))
}

const PAGE_STARTERS: Record<string, { icon: LucideIcon; text: string }[]> = {
  web: [
    { icon: Globe2, text: 'Where did visitors come from this week?' },
    { icon: Footprints, text: 'Which pages lead to sign ups?' },
    { icon: ChartLine, text: 'Why did traffic change?' },
  ],
  revenue: [
    { icon: ChartLine, text: 'Which source made the most money this month?' },
    { icon: Footprints, text: 'Which post brought paying customers?' },
    { icon: Globe2, text: 'Is revenue going up?' },
  ],
  errors: [
    { icon: ChartLine, text: 'Which error hurts the most visitors?' },
    { icon: Footprints, text: 'What changed when errors went up?' },
  ],
}
const FALLBACK = [
  { icon: ChartLine, text: 'What changed this week?' },
  { icon: MousePointerClick, text: 'Where do people drop off?' },
]

export function AskPanel({ open, onClose, project, page, topic }: { open: boolean; onClose: () => void; project: { id: number; name: string }; page: string; topic: AskTopic | null }) {
  const status = useResource<Status>('/api/ask/status')
  const [q, setQ] = useState('')
  const [turns, setTurns] = useState<Turn[]>([])
  const [app, setApp] = useState<AskApp>(() => rememberedApp() ?? 'claude')
  const [conns, setConns] = useState<{ name: string; host: string }[] | null>(null)
  const box = useRef<HTMLTextAreaElement>(null)
  const end = useRef<HTMLDivElement>(null)
  const handoff = !status.data?.enabled // answered in the person's own AI app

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
    if (open) setTimeout(() => box.current?.focus(), 60)
  }, [open, topic])
  useEffect(() => {
    const el = box.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${Math.min(el.scrollHeight, 160)}px`
  }, [q])
  useEffect(() => end.current?.scrollIntoView({ block: 'end' }), [turns])

  const ask = async (question = q) => {
    const text = question.trim()
    if (!text) return
    setQ('')
    if (handoff) {
      openAsk(app, askPrompt(project, text, topic?.context))
      setTurns((t) => [...t, { q: text, app }])
      return
    }
    setTurns((t) => [...t, { q: text, busy: true }])
    try {
      const r = await api<Answer>(`/api/projects/${project.id}/ask`, { question: topic?.context ? `${topic.context}: ${text}` : text })
      setTurns((t) => t.map((x, i) => (i === t.length - 1 ? { q: text, answer: r } : x)))
    } catch (e) {
      setTurns((t) => t.map((x, i) => (i === t.length - 1 ? { q: text, error: (e as ApiError).message } : x)))
    }
  }

  const appName = ASK_APPS.find((x) => x.id === app)!.label
  const linked = !conns || conns.some((c) => appOf(c) === app)
  const starters = topic?.starters?.length ? topic.starters.map((text) => ({ icon: ChartLine, text })) : (PAGE_STARTERS[page] ?? FALLBACK)

  const body = (
    <div className="flex h-full w-[min(100vw,388px)] flex-col">
      <div className="flex h-16 shrink-0 items-center gap-2 border-b border-line pr-3 pl-5">
        <div className="min-w-0 flex-1">
          <div className="truncate text-md font-medium text-fg-1">Ask</div>
          {topic?.context && <div className="truncate text-xs text-fg-4">{topic.context}</div>}
        </div>
        <button onClick={onClose} aria-label="Close Ask" title="Close" className="hit press flex size-7 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
          <X className="size-4" strokeWidth={1.75} />
        </button>
      </div>

      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto px-4">
        <div className="flex-1" />
        <div className="flex flex-col gap-4 py-4">
          {turns.map((t, i) => (
            <motion.div key={i} initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.3, ease: EASE }} className="flex flex-col gap-2">
              <div className="ml-auto max-w-[85%] rounded-[14px] bg-[var(--neutral-3)] px-3.5 py-2 text-md text-pretty text-fg-1">{t.q}</div>
              {t.app && <p className="px-1 text-sm text-pretty text-fg-3">Opened in {ASK_APPS.find((x) => x.id === t.app)!.label}. It answers there with your Clearlook numbers and links.</p>}
              {t.busy && <p className="px-1 text-sm text-fg-3"><span className="animate-pulse motion-reduce:animate-none">Reading your events and running the numbers</span></p>}
              {t.error && <p className="px-1 text-sm text-danger-text">{t.error}</p>}
              {t.answer && (
                <div className="px-1">
                  <div className="mb-1 flex items-center gap-2 text-xs text-fg-4">
                    <span className="rounded-full bg-pressed px-2 py-px font-medium text-fg-3">AI-generated</span>
                    <span className="truncate">{t.answer.model}</span>
                  </div>
                  <p className="text-md leading-6 text-pretty text-fg-2">{t.answer.kind === 'none' ? t.answer.reply : t.answer.answer}</p>
                </div>
              )}
            </motion.div>
          ))}
          <div ref={end} />
        </div>
      </div>

      <div className="shrink-0 px-3 pb-3">
        {turns.length === 0 && (
          <div className="mb-2 flex flex-col gap-1 px-1">
            {starters.map(({ icon: Icon, text }) => (
              <button key={text} type="button" onClick={() => (handoff ? (setQ(text), box.current?.focus()) : ask(text))} className="press flex h-8 w-fit max-w-full items-center gap-2 rounded-[10px] px-1.5 text-left text-sm font-medium text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1">
                <Icon className="size-4 shrink-0 text-fg-3" strokeWidth={1.75} />
                <span className="truncate">{text}</span>
              </button>
            ))}
          </div>
        )}
        <form
          onSubmit={(e) => (e.preventDefault(), ask())}
          className="rounded-[20px] bg-raised p-2.5 shadow-[0_0_0_1px_oklch(from_var(--fg-1)_l_c_h/0.06),0_4px_12px_oklch(from_var(--fg-1)_l_c_h/0.03),0_8px_24px_oklch(from_var(--fg-1)_l_c_h/0.03)] transition-[box-shadow] duration-150 focus-within:shadow-[0_0_0_1px_var(--focus),0_0_0_4px_oklch(from_var(--focus)_l_c_h/0.15)]"
        >
          <textarea
            ref={box}
            rows={2}
            value={q}
            maxLength={500}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) (e.preventDefault(), ask())
              if (e.key === 'Escape') onClose()
            }}
            placeholder="Ask about your data"
            aria-label="Ask a question about your data"
            className="block min-h-[56px] w-full resize-none bg-transparent px-1.5 pt-1 pb-1 text-[14px] leading-5 text-fg-1 outline-none placeholder:text-fg-4 [@media(pointer:coarse)]:text-[16px]"
          />
          <div className="flex h-8 items-center gap-1">
            {handoff ? (
              <PillSelect size="sm" label="Answers in" value={app} onChange={(v) => setApp(v)} options={ASK_APPS.map((x) => ({ id: x.id, label: x.label }))} />
            ) : (
              <span className="truncate px-1.5 text-sm text-fg-4">{status.data?.model}</span>
            )}
            <span className="min-w-0 flex-1 truncate text-xs text-fg-4">
              {handoff && !linked && (
                <a href={`/p/${project.id}/settings?tab=ai`} onClick={(e) => (e.preventDefault(), navigate(`/p/${project.id}/settings?tab=ai`))} className="underline decoration-[var(--neutral-6)] underline-offset-2 hover-fine:text-fg-2">
                  Connect {appName} first
                </a>
              )}
            </span>
            <button type="submit" disabled={!q.trim()} aria-label={handoff ? `Ask in ${appName}` : 'Ask'} title={handoff ? `Opens ${appName} with this question` : undefined} className="press flex size-8 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-fg-3 transition-colors duration-150 enabled:bg-[var(--neutral-12)] enabled:text-[var(--neutral-1)] disabled:cursor-not-allowed">
              {handoff ? <ArrowUpRight className="size-4" strokeWidth={2.25} /> : <ArrowUp className="size-4" strokeWidth={2.25} />}
            </button>
          </div>
        </form>
      </div>
    </div>
  )

  return (
    <AnimatePresence initial={false}>
      {open && (
        // docked beside the page on wide screens (like the side nav); over the page on small ones
        <motion.aside
          key="ask"
          aria-label="Ask"
          initial={{ width: 0 }}
          animate={{ width: ASK_WIDTH }}
          exit={{ width: 0 }}
          transition={{ duration: 0.25, ease: EASE }}
          className="fixed inset-y-0 right-0 z-50 max-w-[100vw] shrink-0 overflow-hidden border-l border-line bg-[color-mix(in_oklab,var(--chrome)_50%,var(--panel))] shadow-xl lg:sticky lg:top-0 lg:z-30 lg:h-dvh lg:shadow-none"
        >
          {body}
        </motion.aside>
      )}
    </AnimatePresence>
  )
}
