import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useState, type ReactNode } from 'react'
import { ArrowLeft, Check, Globe2, KeyRound, Lock, Mail, Server, User } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { create as createPasskey, passkeysPossible } from '../lib/passkey'
import { Mark } from '../Mark'
import { Callout, Field } from '../components/Dialog'
import { ConnectSite } from '../components/ConnectSite'
import { StoreCopy } from '../components/StoreCopy'
import { FormError } from '../components/ErrorNote'

/* ─────────────────────────────────────────────────────────
 * ONBOARDING (PP-08)
 *
 *   left    the form, one short step at a time, under a progress
 *           bar of four parts; Back at the bottom left, Skip and
 *           Continue at the right
 *   right   the app itself, drawn as a quiet ghost that fills in as
 *           you type: your initials, the organisation and project,
 *           tiles for what you want to learn, then the first events
 *
 *   steps   you          name, email, a passkey (a password if passkeys
 *                        cannot work here), what describes you
 *           workspace    organisation, project, timezone
 *           learn        chips (any number), skippable
 *           address      the name people use; the server checks DNS and
 *                        turns on HTTPS, then restarts on the new address
 *                        and a one-time link signs you in there
 *           email        SMTP with a test send, skippable
 *           connect      the snippet, then wait for an event
 *           (you to learn are sent together; address and email appear only
 *           when the install has neither; PRD 32.11.5)
 *
 *   motion  steps cross: the old one leaves 12px left out of a blur,
 *           the new one arrives from 12px right, 0.36s iOS curve;
 *           progress parts fill left to right in 0.5s; preview parts
 *           fade and rise into place when their data arrives
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const DESCRIBES = ['Founder', 'Product', 'Engineering', 'Marketing', 'Data and analytics', 'Design', 'Something else'].map((x) => ({ id: x, label: x }))
const INTERESTS = [
  { id: 'web', label: 'Website traffic', tile: 'Visitors' },
  { id: 'signup', label: 'Sign-up funnel', tile: 'Visit to sign up' },
  { id: 'activation', label: 'Activation', tile: 'Sign up to first value' },
  { id: 'retention', label: 'Who comes back', tile: 'Weekly retention' },
  { id: 'features', label: 'Feature use', tile: 'Feature adoption' },
  { id: 'accounts', label: 'Company accounts', tile: 'Account health' },
  { id: 'campaigns', label: 'Marketing campaigns', tile: 'Sign ups by channel' },
  { id: 'revenue', label: 'Revenue', tile: 'Paying accounts' },
]
const ZONES = ['UTC', 'Africa/Lagos', 'Africa/Nairobi', 'Africa/Johannesburg', 'Europe/London', 'Europe/Berlin', 'America/New_York', 'America/Chicago', 'America/Los_Angeles', 'Asia/Kolkata', 'Asia/Singapore', 'Australia/Sydney']
const initials = (s: string) =>
  s
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? '')
    .join('')

type StepId = 'you' | 'workspace' | 'learn' | 'address' | 'email' | 'connect' | 'copy'
type Made = { projectId: number; writeKey: string }
type Check = { domain: string; ips: string[]; points_here: boolean; https?: 'automatic' | 'proxy'; message: string }

export function Onboarding({ onDone, wizard = { address: false, email: false }, resume }: { onDone: () => void; wizard?: { address: boolean; email: boolean }; resume?: { made: Made; step: StepId } }) {
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
  const setupToken = new URLSearchParams(location.search).get('setup') ?? ''
  const steps: StepId[] = ['you', 'workspace', 'learn', ...(wizard.address ? (['address'] as const) : []), ...(wizard.email ? (['email'] as const) : []), 'connect', 'copy']
  const [step, setStep] = useState(resume ? Math.max(0, steps.indexOf(resume.step)) : 0)
  const id = steps[step]
  const [dir, setDir] = useState(1)
  const [f, setF] = useState({ name: '', email: '', password: '', describes: 'Founder', org: '', project: '', timezone: ZONES.includes(tz) ? tz : 'UTC', interests: [] as string[] })
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [made, setMade] = useState<Made | null>(resume?.made ?? null)
  const [seen, setSeen] = useState(0)
  // a passkey first; a password when this browser or address cannot make one, or when asked
  const canPasskey = passkeysPossible()
  const [usePassword, setUsePassword] = useState(!canPasskey)
  const [passkey, setPasskey] = useState<{ ticket: string; credential: unknown } | null>(null)
  // address and email
  const [domain, setDomain] = useState('')
  const [check, setCheck] = useState<Check | null>(null)
  const [moving, setMoving] = useState<string | null>(null)
  const [mail, setMail] = useState({ host: '', port: '587', user: '', password: '', from: '' })
  const [mailTest, setMailTest] = useState<string | null>(null)
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })
  const go = (to: number) => (setDir(to > step ? 1 : -1), setErr(null), setStep(to))
  const forward = () => go(step + 1)

  const emailOk = /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(f.email)
  const valid = {
    you: emailOk && !!f.name.trim() && (usePassword ? f.password.length >= 12 : !!passkey),
    workspace: !!f.org.trim() && !!f.project.trim(),
    learn: true,
    address: !!check?.points_here,
    email: !!mail.host.trim() && /^[^\s@]+@[^\s@]+\.[^\s@]+$|<.+@.+>/.test(mail.from),
    connect: true,
    copy: true,
  }[id]

  const run = async (fn: () => Promise<void>) => {
    setBusy(true)
    setErr(null)
    try {
      await fn()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }

  const makePasskey = () =>
    run(async () => {
      const { options, ticket } = await api<{ options: { publicKey: unknown }; ticket: string }>('/api/setup/passkey', { name: f.name, email: f.email, setup_token: setupToken })
      const credential = await createPasskey(options)
      if (credential) setPasskey({ ticket, credential })
    })

  const create = async (interests = f.interests) => {
    setBusy(true)
    setErr(null)
    try {
      const body = { ...f, password: usePassword ? f.password : '', interests, setup_token: setupToken, ...(passkey && !usePassword ? { passkey } : {}) }
      setMade(await api('/api/setup', body))
      go(steps.indexOf('learn') + 1)
    } catch (e) {
      const x = e as ApiError
      setErr(x)
      // send them back to the step the problem is on
      if (x.field === 'passkey') setPasskey(null)
      if (x.field === 'email' || x.field === 'password' || x.field === 'passkey') go(0)
      else if (x.field === 'org' || x.field === 'project') go(1)
    } finally {
      setBusy(false)
    }
  }

  const checkAddress = () =>
    run(async () => {
      setCheck(null)
      setCheck(await api<Check>('/api/instance/address/check', { domain }))
    })

  // wait until a URL answers (opaque, cross-origin is fine), then go there
  const waitFor = async (url: string, sameOrigin: boolean) => {
    for (let i = 0; i < 90; i++) {
      await new Promise((r) => setTimeout(r, 1500))
      try {
        if (sameOrigin) {
          if ((await fetch('/api/bootstrap')).ok) return true
        } else {
          await fetch(new URL('/api/bootstrap', url), { mode: 'no-cors' })
          return true
        }
      } catch {
        /* still restarting */
      }
    }
    return false
  }

  const saveAddress = () =>
    run(async () => {
      const r = await api<{ restarting: boolean; next: string }>('/api/instance/address', { domain: check!.domain, tls: check!.https === 'proxy' ? 'off' : 'auto', carry: { ...made, step: wizard.email ? 'email' : 'connect' } })
      if (!r.restarting) return forward()
      setMoving(r.next)
      await waitFor(r.next, false)
      location.href = r.next
    })

  const mailBody = () => ({ host: mail.host, port: Number(mail.port) || 587, user: mail.user, password: mail.password, from: mail.from })
  const testMail = () =>
    run(async () => {
      setMailTest(null)
      const r = await api<{ to: string }>('/api/instance/email/test', { ...mailBody(), to: f.email || undefined })
      setMailTest(`Sent to ${r.to}. Check your inbox.`)
    })
  const saveMail = () =>
    run(async () => {
      const r = await api<{ restarting: boolean }>('/api/instance/email', mailBody())
      if (r.restarting) {
        setMoving(location.origin)
        await new Promise((res) => setTimeout(res, 1200))
        await waitFor(location.origin, true)
        setMoving(null)
      }
      forward()
    })

  const next = () =>
    id === 'learn' ? create(f.interests) : id === 'copy' ? onDone() : id === 'address' ? saveAddress() : id === 'email' ? saveMail() : forward()
  const skip = id === 'learn' ? () => create([]) : id === 'connect' || id === 'address' || id === 'email' ? forward : id === 'copy' ? onDone : null

  // the last step: wait for the first event
  useEffect(() => {
    if (!made) return
    const t = setInterval(async () => {
      try {
        const r = await api<{ results: { event: string; total: number }[][] }>(`/api/projects/${made.projectId}/query`, { kind: 'event_names' })
        setSeen(r.results[0]?.reduce((a, b) => a + Number(b.total), 0) ?? 0)
      } catch {
        /* keep waiting */
      }
    }, 2000)
    return () => clearInterval(t)
  }, [made])

  const titles: Record<StepId, [string, string]> = {
    you: ['Introduce yourself', 'A few things so your workspace feels like yours.'],
    workspace: ["Let's set up your workspace", 'An organisation holds your team. A project is one site or app; add more any time.'],
    learn: ['What do you want to learn first?', 'Pick any. We will suggest dashboards to start from.'],
    address: ['Your address', 'The name people will use to open this. We check it from the server.'],
    email: ['Email', 'For invites, alerts and password resets. Optional.'],
    connect: ['Connect your site', 'Tell us where it lives and we will show the quickest way in. The script is 2 KB and sets no cookies.'],
    copy: ['Keep a copy of your data', 'Optional. A full copy every 6 hours in a place you own. Your dashboards keep working here as before.'],
  }
  const primary = busy
    ? { learn: 'Creating', address: 'Saving', email: 'Saving' }[id as string] ?? 'Working'
    : { learn: 'Create workspace', address: 'Continue', email: 'Save and continue', connect: 'Continue', copy: 'Open your project' }[id as string] ?? 'Continue'
  const skipLabel = { learn: 'Skip', connect: 'Skip', address: 'Skip for now', email: 'Skip', copy: 'Skip for now' }[id as string]

  return (
    <div className="min-h-dvh bg-raised">
      <div className="relative grid min-h-dvh overflow-hidden lg:grid-cols-[minmax(420px,1fr)_minmax(0,1.25fr)]">
        {/* the form */}
        <div className="relative flex flex-col px-6 pt-8 pb-6 sm:px-12">
          <Mark size={28} />
          <div className="mx-auto flex w-full max-w-[380px] flex-1 flex-col justify-center py-10">
            <div className="flex gap-1.5" role="progressbar" aria-label="Setup progress" aria-valuemin={1} aria-valuemax={steps.length} aria-valuenow={step + 1}>
              {steps.map((_, i) => (
                <span key={i} className="h-[3px] flex-1 overflow-hidden rounded-full bg-[var(--neutral-5)]">
                  <motion.span className="block h-full rounded-full bg-fg-1" initial={false} animate={{ width: i <= step ? '100%' : '0%' }} transition={{ duration: 0.5, ease: EASE }} />
                </span>
              ))}
            </div>
            <div className="relative mt-8 min-h-[420px]">
              <AnimatePresence mode="wait" initial={false} custom={dir}>
                <motion.div
                  key={step}
                  custom={dir}
                  variants={{
                    in: (d: number) => ({ opacity: 0, x: 12 * d, filter: 'blur(4px)' }),
                    at: { opacity: 1, x: 0, filter: 'blur(0px)' },
                    out: (d: number) => ({ opacity: 0, x: -12 * d, filter: 'blur(4px)' }),
                  }}
                  initial="in"
                  animate="at"
                  exit="out"
                  transition={{ duration: 0.36, ease: EASE }}
                >
                  <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">{titles[id][0]}</h1>
                  <p className="mt-1 text-md text-pretty text-fg-3">{titles[id][1]}</p>
                  <form className="mt-7 flex flex-col gap-5" onSubmit={(e) => (e.preventDefault(), valid && !busy && next())} noValidate>
                    {id === 'you' && (
                      <>
                        <Field label="Your name">
                          <Input inputSize="lg" autoComplete="name" leading={<User />} value={f.name} onChange={set('name')} placeholder="Ada Okafor" autoFocus />
                        </Field>
                        <Field label="Email">
                          <Input inputSize="lg" type="email" autoComplete="email" leading={<Mail />} value={f.email} onChange={set('email')} placeholder="you@company.com" aria-invalid={err?.field === 'email'} />
                        </Field>
                        {usePassword ? (
                          <Field label="Password" hint={f.password && f.password.length < 12 ? `${12 - f.password.length} more ${12 - f.password.length === 1 ? 'character' : 'characters'}` : 'At least 12 characters.'}>
                            <Input inputSize="lg" type="password" autoComplete="new-password" leading={<Lock />} value={f.password} onChange={set('password')} aria-invalid={err?.field === 'password'} />
                          </Field>
                        ) : (
                          <div className="flex flex-col">
                            <span className="text-md font-medium text-fg-1">Sign in with</span>
                            <span className="mt-0.5 text-sm text-fg-3">Your fingerprint, face or screen lock. No password to remember.</span>
                            <div className="mt-2">
                              {passkey ? (
                                <div className="flex h-11 items-center gap-2.5 rounded-[10px] bg-raised px-3.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
                                  <span className="flex size-5 items-center justify-center rounded-full bg-positive-soft text-positive-text">
                                    <Check className="size-3" strokeWidth={3} />
                                  </span>
                                  Passkey ready
                                </div>
                              ) : (
                                <Button type="button" size="lg" leading={<KeyRound />} className="w-full" disabled={busy || !emailOk || !f.name.trim()} onClick={makePasskey}>
                                  {busy ? 'Waiting for your device' : 'Create a passkey'}
                                </Button>
                              )}
                            </div>
                          </div>
                        )}
                        {canPasskey && (
                          <button type="button" onClick={() => (setUsePassword(!usePassword), setErr(null))} className="-mt-2 self-start text-sm text-accent-text hover-fine:underline">
                            {usePassword ? 'Use a passkey instead' : 'Use a password instead'}
                          </button>
                        )}
                        <div className="flex flex-col">
                          <span className="text-md font-medium text-fg-1">What best describes you?</span>
                          <div className="mt-2">
                            <PillSelect variant="field" label="What best describes you" value={f.describes} onChange={(v) => setF({ ...f, describes: v })} options={DESCRIBES} />
                          </div>
                        </div>
                      </>
                    )}
                    {id === 'workspace' && (
                      <>
                        <Field label="Organisation" description="Your company or team.">
                          <Input inputSize="lg" value={f.org} onChange={set('org')} placeholder="Acme" autoFocus aria-invalid={err?.field === 'org'} />
                        </Field>
                        <Field label="First project" description="Usually your site or app's address.">
                          <Input inputSize="lg" leading={<Globe2 />} value={f.project} onChange={set('project')} placeholder="acme.com" aria-invalid={err?.field === 'project'} />
                        </Field>
                        <div className="flex flex-col">
                          <span className="text-md font-medium text-fg-1">Timezone</span>
                          <span className="mt-0.5 text-sm text-fg-3">Days start at midnight here in every chart.</span>
                          <div className="mt-2">
                            <PillSelect variant="field" label="Timezone" value={f.timezone} onChange={(v) => setF({ ...f, timezone: v })} options={(ZONES.includes(tz) ? ZONES : [tz, ...ZONES]).map((z) => ({ id: z, label: z, hint: z === tz ? 'yours' : undefined }))} />
                          </div>
                        </div>
                      </>
                    )}
                    {id === 'learn' && (
                      <div className="flex flex-wrap gap-2" role="group" aria-label="What you want to learn">
                        {INTERESTS.map((x) => {
                          const on = f.interests.includes(x.id)
                          return (
                            <motion.button
                              key={x.id}
                              type="button"
                              aria-pressed={on}
                              whileTap={{ scale: 0.96 }}
                              onClick={() => setF({ ...f, interests: on ? f.interests.filter((i) => i !== x.id) : [...f.interests, x.id] })}
                              className={`flex h-9 items-center gap-1.5 rounded-[9px] px-3 text-md transition-[background-color,box-shadow,color] duration-150 ${on ? 'bg-accent-soft text-accent-text shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--accent)_35%,transparent)]' : 'bg-raised text-fg-2 shadow-control hover-fine:text-fg-1'}`}
                            >
                              <AnimatePresence initial={false}>
                                {on && (
                                  <motion.span initial={{ width: 0, opacity: 0 }} animate={{ width: 'auto', opacity: 1 }} exit={{ width: 0, opacity: 0 }} transition={{ duration: 0.24, ease: EASE }} className="flex overflow-hidden">
                                    <Check className="size-3.5" strokeWidth={2.5} />
                                  </motion.span>
                                )}
                              </AnimatePresence>
                              {x.label}
                            </motion.button>
                          )
                        })}
                      </div>
                    )}
                    {id === 'address' && (
                      <>
                        <Field label="Address" description="Point its DNS A record at this server first.">
                          <div className="flex gap-2">
                            <Input inputSize="lg" leading={<Globe2 />} value={domain} onChange={(e) => (setDomain(e.target.value), setCheck(null))} placeholder="stats.example.com" autoFocus spellCheck={false} autoCapitalize="off" className="min-w-0 flex-1" />
                            <Button type="button" size="lg" disabled={!domain.trim() || busy} onClick={checkAddress}>
                              {busy && !check ? 'Checking' : 'Check'}
                            </Button>
                          </div>
                        </Field>
                        {check && <Callout tone={check.points_here ? 'info' : 'danger'}>{check.message}</Callout>}
                        {moving && (
                          <div className="flex items-center gap-3 rounded-[10px] bg-raised px-4 py-3 text-md shadow-[inset_0_0_0_1px_var(--neutral-6)]">
                            <span className="relative flex size-7 items-center justify-center">
                              <span className="absolute size-3 animate-ping rounded-full bg-accent opacity-30 motion-reduce:hidden" />
                              <span className="size-2 rounded-full bg-accent" />
                            </span>
                            <span>
                              <span className="block text-fg-1">Moving to {moving.split('/setup')[0]}</span>
                              <span className="block text-sm text-fg-3">Getting a certificate and restarting. Under a minute.</span>
                            </span>
                          </div>
                        )}
                      </>
                    )}
                    {id === 'email' && (
                      <>
                        <div className="grid grid-cols-[1fr_96px] gap-3">
                          <Field label="Mail server">
                            <Input inputSize="lg" leading={<Server />} value={mail.host} onChange={(e) => setMail({ ...mail, host: e.target.value })} placeholder="smtp.example.com" autoFocus spellCheck={false} autoCapitalize="off" />
                          </Field>
                          <Field label="Port">
                            <Input inputSize="lg" inputMode="numeric" value={mail.port} onChange={(e) => setMail({ ...mail, port: e.target.value.replace(/\D/g, '') })} />
                          </Field>
                        </div>
                        <div className="grid grid-cols-2 gap-3">
                          <Field label="User">
                            <Input inputSize="lg" autoComplete="off" value={mail.user} onChange={(e) => setMail({ ...mail, user: e.target.value })} />
                          </Field>
                          <Field label="Password">
                            <Input inputSize="lg" type="password" autoComplete="off" value={mail.password} onChange={(e) => setMail({ ...mail, password: e.target.value })} />
                          </Field>
                        </div>
                        <Field label="From" description="Who the email says it is from.">
                          <Input inputSize="lg" leading={<Mail />} value={mail.from} onChange={(e) => setMail({ ...mail, from: e.target.value })} placeholder="Analytics <alerts@example.com>" />
                        </Field>
                        <div className="flex items-center gap-3">
                          <Button type="button" disabled={!mail.host.trim() || busy} onClick={testMail}>
                            Send test email
                          </Button>
                          {mailTest && <span className="text-sm text-positive-text">{mailTest}</span>}
                        </div>
                      </>
                    )}
                    {id === 'connect' && made && <ConnectSite projectId={made.projectId} writeKey={made.writeKey} seen={seen} />}
                    {id === 'copy' && made && <CopyStep projectId={made.projectId} />}
                    <FormError error={err} />
                    <button type="submit" hidden />
                  </form>
                </motion.div>
              </AnimatePresence>
            </div>
          </div>
          {/* the way forward and back */}
          <div className="mx-auto flex w-full max-w-[380px] items-center gap-2">
            {step > 0 && steps.indexOf(id) <= steps.indexOf('learn') ? (
              <button onClick={() => go(step - 1)} className="press flex h-9 items-center gap-1.5 rounded-[8px] px-2 text-md text-fg-3 hover-fine:text-fg-1">
                <ArrowLeft className="size-4" /> Back
              </button>
            ) : (
              <span />
            )}
            <span className="flex-1" />
            {skip && (
              <Button variant="ghost" onClick={skip} disabled={busy || !!moving}>
                {skipLabel}
              </Button>
            )}
            <Button variant="primary" size="lg" disabled={!valid || busy || !!moving} onClick={next} className="min-w-[132px]">
              {primary}
            </Button>
          </div>
        </div>

        {/* the app, filling in */}
        <div aria-hidden className="relative m-3 hidden overflow-hidden rounded-[16px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)] lg:block">
          <Preview f={f} id={id} seen={seen} domain={check?.points_here ? check.domain : ''} />
        </div>
      </div>
    </div>
  )
}

/* ── the ghost of the app ─────────────────────────────── */

function Ghost({ w, h = 8, className = '' }: { w: number | string; h?: number; className?: string }) {
  return <span className={`block rounded-full bg-[var(--neutral-4)] ${className}`} style={{ width: w, height: h }} />
}

function Appear({ when, children, delay = 0 }: { when: boolean; children: ReactNode; delay?: number }) {
  return (
    <AnimatePresence mode="wait" initial={false}>
      <motion.span key={String(when)} className="inline-flex items-center" initial={{ opacity: 0, y: 3, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, filter: 'blur(3px)', transition: { duration: 0.12 } }} transition={{ duration: 0.3, ease: EASE, delay }}>
        {children}
      </motion.span>
    </AnimatePresence>
  )
}

function Preview({ f, id, seen, domain }: { f: { name: string; org: string; project: string; interests: string[] }; id: StepId; seen: number; domain: string }) {
  const step = id === 'connect' || id === 'copy' ? 3 : 2
  const tiles = INTERESTS.filter((i) => f.interests.includes(i.id))
  const shown = tiles.length ? tiles : INTERESTS.slice(0, 4).map((x) => ({ ...x, tile: '' }))
  return (
    <motion.div
      initial={{ opacity: 0, x: 40 }}
      animate={{ opacity: 1, x: 0 }}
      transition={{ duration: 0.6, ease: EASE, delay: 0.1 }}
      className="absolute top-[10%] right-10 left-10 h-[80%] rounded-[16px] bg-[color-mix(in_oklab,var(--raised)_55%,transparent)] p-1.5 shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_32px_80px_-24px_oklch(from_var(--shadow-ink)_l_c_h/0.3)]"
    >
      <div className="flex h-full flex-col overflow-hidden rounded-[11px] bg-chrome">
        {/* the address people will type: this server's, then the one you checked */}
        <div className="flex h-9 shrink-0 items-center justify-center border-b border-[var(--neutral-4)]">
          <span className="flex h-6 min-w-[220px] items-center justify-center gap-1.5 rounded-[7px] bg-[var(--neutral-3)] px-3 text-xs text-fg-3">
            <Appear when={!!domain}>
              {domain ? (
                <>
                  <Lock className="size-3 text-positive-text" /> <span className="text-fg-1">{domain}</span>
                </>
              ) : (
                <span>{location.host}</span>
              )}
            </Appear>
          </span>
        </div>
        {/* top bar */}
        <div className="flex h-12 shrink-0 items-center gap-3 px-4">
          <span className="size-6 rounded-[7px] bg-fg-1/85" />
          <span className="flex h-7 items-center gap-2 rounded-full px-2 text-sm text-fg-1">
            <span className="size-2.5 rounded-[3px] bg-accent" />
            <Appear when={!!f.project}>{f.project ? <span className="max-w-[160px] truncate">{f.project}</span> : <Ghost w={64} />}</Appear>
          </span>
          <span className="h-4 w-px bg-[var(--neutral-6)]" />
          {['Web', 'Insights', 'Dashboards', 'People', 'Data'].map((t, i) => (
            <span key={t} className={`rounded-full px-2.5 py-1 text-sm ${i === (step === 3 ? 0 : 2) ? 'bg-[var(--neutral-4)] text-fg-1' : 'text-fg-3'}`}>
              {t}
            </span>
          ))}
          <span className="flex-1" />
          <span className="flex size-7 items-center justify-center rounded-full bg-raised text-[10px] font-medium text-fg-2 shadow-control">
            <Appear when={!!f.name}>{f.name ? initials(f.name) : <User className="size-3.5 text-fg-4" />}</Appear>
          </span>
        </div>
        {/* page */}
        <div className="mx-2 mb-2 flex-1 rounded-[10px] bg-panel p-8 shadow-sm">
          <div className="text-xs text-fg-4">
            <Appear when={!!f.org}>{f.org ? f.org : <Ghost w={48} h={6} />}</Appear>
          </div>
          <div className="mt-1 text-xl font-medium text-fg-1">{step === 3 ? 'Web' : 'Your first dashboard'}</div>
          {step === 3 ? (
            <div className="mt-6 grid grid-cols-4 gap-[3px] rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
              {['Visitors', 'Visits', 'Pageviews', 'Bounce rate'].map((k, i) => (
                <div key={k} className="rounded-[9px] bg-panel p-4 shadow-[0_0_0_1px_var(--neutral-6)]">
                  <div className="text-xs text-fg-3">{k}</div>
                  <div className="tabular mt-1 text-2xl text-fg-1">
                    <Appear when={seen > 0} delay={i * 0.06}>{seen ? (i === 3 ? '0%' : Math.max(1, Math.round(seen / (i + 1))).toLocaleString()) : <Ghost w={40} h={14} className="mt-2" />}</Appear>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div className="mt-6 grid grid-cols-3 gap-3">
              {/* popLayout: a tile leaving steps out of the grid at once, so the rest slide into place */}
              <AnimatePresence initial={false} mode="popLayout">
                {shown.map((t, i) => (
                  <motion.div
                    key={t.id + (t.tile ? 'on' : 'off')}
                    layout
                    initial={{ opacity: 0, y: 8, filter: 'blur(4px)' }}
                    animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
                    exit={{ opacity: 0, scale: 0.98 }}
                    transition={{ duration: 0.4, ease: EASE, delay: i * 0.04 }}
                    className={`rounded-[12px] bg-panel p-4 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)] ${i === 0 ? 'col-span-2' : ''}`}
                  >
                    <div className="text-sm text-fg-1">{t.tile || <Ghost w={90} />}</div>
                    <div className="mt-1">
                      <Ghost w={56} h={6} />
                    </div>
                    <svg viewBox="0 0 200 60" className="mt-4 h-16 w-full" preserveAspectRatio="none">
                      <path d={i % 2 ? 'M0 50 L40 42 L80 46 L120 30 L160 34 L200 18' : 'M0 44 L40 40 L80 28 L120 34 L160 20 L200 24'} fill="none" stroke={t.tile ? 'var(--accent)' : 'var(--neutral-6)'} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
                    </svg>
                  </motion.div>
                ))}
              </AnimatePresence>
            </div>
          )}
        </div>
      </div>
    </motion.div>
  )
}

/** the optional last step: the same screen as Settings › Your copy, for the project just made */
function CopyStep({ projectId }: { projectId: number }) {
  const me = useResource<{ projects: Project[] }>('/api/auth/me')
  const p = me.data?.projects.find((x) => x.id === projectId)
  return p ? <StoreCopy project={p} onboarding /> : null
}
