import { useEffect, useState, type ReactNode } from 'react'
import { motion } from 'motion/react'
import { Eye, FolderLock, Layers, Plug } from 'lucide-react'
import { siClaude, siOpenai } from 'simple-icons'
import { enter } from './pre'
import { AppWindow, Stipple, type Scene } from './aiwindows'
import { CopyLine } from './parts'
import { still } from './smooth'

/* ─────────────────────────────────────────────────────────
 * 02 AI: what Clearlook really does with AI (its MCP connection)
 *   part one   Attio's "Connectivity": a pill, one line, a grey
 *              sentence, a button; the Kit's dot stipple behind
 *              instead of Attio's lines
 *   part two   AccessGrid's tabbed panel: underline tabs on a dashed
 *              rule, a dark stage holding the AI app itself (dark
 *              mode), asking Clearlook and answering with a real card;
 *              four short notes along the foot
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const MCP = 'https://app.clearlook.dev/mcp'

/* part two: the app itself, per tab */

const C = ({ children }: { children: ReactNode }) => <span className="rounded-[4px] bg-[var(--neutral-3)] px-1 font-mono text-[12.5px]">{children}</span>

type Tab = { id: string; name: string; how: string; line: string; scene: Scene }
const TABS: Tab[] = [
  {
    id: 'claude', name: 'Claude', how: 'Settings, Connectors, Add custom connector.', line: MCP,
    scene: { kind: 'chat', app: 'Claude', icon: siClaude, q: 'How did the launch go this week?', tool: 'web_overview', variant: 'scan', card: 'visitors', answer: <>Well. 9,412 people visited, 31% more than the week before, with the peak on Wednesday when the launch post went out.</> },
  },
  {
    id: 'chatgpt', name: 'ChatGPT', how: 'Settings, Apps, Create, then paste the address.', line: MCP,
    scene: { kind: 'chat', app: 'ChatGPT', icon: siOpenai, q: 'Where do people drop off on the way to paying?', tool: 'funnel', variant: 'pulse', card: 'funnel', answer: <>Most leave at the plan step: 54% of people who open <C>/pricing</C> never pick a plan.</> },
  },
  {
    id: 'code', name: 'Claude Code', how: 'Run this once in your terminal.', line: `claude mcp add --transport http clearlook ${MCP}`,
    scene: { kind: 'terminal', app: 'Claude Code', q: 'what broke checkout today?', tool: 'errors', variant: 'orbit', answer: 'The TypeError started at 14:05, right after deploy 4f2a. It is in Plans.tsx line 13.' },
  },
  {
    id: 'cursor', name: 'Cursor', how: 'Settings, MCP, Add server, then paste the address.', line: MCP,
    scene: { kind: 'editor', app: 'Cursor', q: 'Why is this throwing in production?', tool: 'errors', variant: 'twinkle', answer: <>412 visitors hit it since 14:05: <span className="font-mono text-[12.5px] text-white">plan</span> is undefined when the page loads before plans arrive. Line 13 needs a guard.</> },
  },
]

const NOTES: { icon: ReactNode; title: string; body: string }[] = [
  { icon: <Eye />, title: 'Reads unless you allow more.', body: 'It changes something only if you tick Make changes when you connect it. Each change asks you first, and what it made can be undone for 7 days.' },
  { icon: <FolderLock />, title: 'Your projects only.', body: 'You pick which sites it may read, and you can take it back at once.' },
  { icon: <Layers />, title: 'Every part of Clearlook.', body: 'Visitors, funnels, errors, replays, uptime and links, in one connection.' },
  { icon: <Plug />, title: 'Any app that speaks MCP.', body: 'One address. You sign in once, in your browser. No keys to paste.' },
]

export function AISection() {
  const [i, setI] = useState(0)
  const [picked, setPicked] = useState(false)
  // the tabs walk on their own until someone picks one
  useEffect(() => {
    if (still || picked) return
    const t = setInterval(() => setI((v) => (v + 1) % TABS.length), 7000)
    return () => clearInterval(t)
  }, [picked])
  const tab = TABS[i]
  return (
    <section id="ai" data-nav-dark className="relative isolate scroll-mt-16 overflow-hidden bg-[oklch(0.16_0.012_258)] text-white">
      <div className="relative mx-auto w-full max-w-[1408px] border-x border-white/[0.07]">
        {/* part one */}
        <div className="relative pt-28 pb-16 sm:pt-36">
          <div aria-hidden className="absolute inset-0 opacity-70 [mask-image:linear-gradient(to_bottom,transparent,#000_35%,#000_70%,transparent)]">
            <Stipple />
          </div>
          <motion.div
            initial={enter({ opacity: 0, y: 8, filter: 'blur(3px)' })}
            whileInView={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
            viewport={{ once: true, margin: '-80px' }}
            transition={{ duration: 0.6, ease: EASE }}
            className="relative flex flex-col items-center px-5 text-center"
          >
            <span className="rounded-[7px] bg-[oklch(0.6_0.15_255/0.16)] px-2 py-0.5 text-sm font-medium text-[oklch(0.82_0.1_250)]">AI ready</span>
            <h2 className="mt-6 text-[32px] leading-[1.1] font-medium tracking-[-0.03em] sm:text-[48px]">Your AI, connected.</h2>
            <p className="mt-4 max-w-[460px] text-[17px] leading-[1.5] text-pretty text-white/55">Claude, ChatGPT, Cursor, VS Code and any app that speaks MCP can ask your Clearlook data.</p>
            <a href="#ai-apps" className="group press mt-8 inline-flex h-9 items-center gap-1.5 rounded-[8px] px-3.5 text-md font-medium text-white shadow-[inset_0_0_0_1px_oklch(1_0_0/0.16)] hover-fine:bg-white/8">
              See how it works <span className="transition-transform duration-200 group-hover:translate-x-0.5">→</span>
            </a>
          </motion.div>
        </div>

        {/* part two */}
        <div id="ai-apps" className="relative scroll-mt-16 px-5 pb-24 sm:px-10">
          <div aria-hidden className="absolute inset-x-5 top-0 border-t border-dashed border-white/10 sm:inset-x-10" />
          <div role="tablist" aria-label="AI app" className="relative -mx-6 flex max-w-[100vw] gap-x-2 overflow-x-auto px-6 [scrollbar-width:none] sm:mx-0 sm:justify-center sm:overflow-visible sm:px-0">
            {TABS.map((t, k) => (
              <button key={t.id} role="tab" type="button" aria-selected={k === i} onClick={() => (setPicked(true), setI(k))}
                className={`press relative shrink-0 px-4 pt-5 pb-3 text-md whitespace-nowrap transition-colors duration-200 ${k === i ? 'text-white' : 'text-white/45 hover-fine:text-white/75'}`}>
                {k === i && <motion.span layoutId="ai-tab" className="absolute inset-x-3 -top-px h-[2px] rounded-full bg-white" transition={{ type: 'spring', duration: 0.45, bounce: 0 }} />}
                {t.name}
              </button>
            ))}
          </div>
          <div className="mt-4 flex flex-col items-center rounded-[18px] bg-[oklch(0.2_0.012_258)] px-4 pt-14 pb-12 shadow-[inset_0_0_0_1px_oklch(1_0_0/0.05)] sm:px-10">
            <div data-theme="dark" className="w-full max-w-[820px] sm:min-h-[452px]">
              <AppWindow s={tab.scene} />
            </div>
            <div className="mt-8 w-full max-w-[560px]">
              <p className="mb-2.5 text-center text-md text-white/55">{tab.how}</p>
              <div className="[&_pre]:bg-white/5 [&_pre]:text-white/85 [&_pre]:shadow-[inset_0_0_0_1px_oklch(1_0_0/0.08)] [&_button]:text-white/50 [&_button:hover]:bg-white/10 [&_button:hover]:text-white">
                <CopyLine text={tab.line} label={`Copy the ${tab.name} setup`} />
              </div>
            </div>
          </div>
          <div className="mt-14 grid gap-10 sm:grid-cols-2 lg:grid-cols-4 lg:gap-8">
            {NOTES.map((n) => (
              <div key={n.title}>
                <span className="text-white/60 [&_svg]:size-5 [&_svg]:stroke-[1.5]">{n.icon}</span>
                <p className="mt-4 text-md leading-[1.6] text-pretty text-white/50">
                  <span className="font-medium text-white">{n.title}</span> {n.body}
                </p>
              </div>
            ))}
          </div>
        </div>
      </div>
    </section>
  )
}
