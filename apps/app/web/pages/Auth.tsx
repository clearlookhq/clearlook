import { motion, useReducedMotion } from 'motion/react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { selfTrack } from '../lib/selftrack'
import { ArrowLeft, Eye, EyeOff, Globe2, KeyRound, Lock, Mail, User } from 'lucide-react'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Checkbox, Input } from '@platform/ui/components/controls'
import { api, type ApiError } from '../lib/api'
import { create as createPasskey, passkeysPossible, signIn as passkeySignIn } from '../lib/passkey'
import { Mark } from '../Mark'
import type { SiteWait } from '../ProjectMenu'
import { Callout, Field } from '../components/Dialog'
import { DotArt, useArt, type ArtKey } from '@platform/ui/kit/DotArt'
import { ErrorNote, isSystemError } from '../components/ErrorNote'

/* ─────────────────────────────────────────────────────────
 * SIGN IN (PRD 17.2)
 *   page      white, like every page; a faint dot field and three dotted
 *             rings fan out from behind the card, like the Kit art
 *   card      the Settings panel: a white card in our soft grey, 4px
 *             apart, radius 18 / 14; a Kit dot piece on top of each
 *   fields    kit inputs and buttons, no labels, the sign-up rhythm:
 *             fields, the main button, then the other ways in
 *   tray foot the "new here" or "have an account" line under the card
 *   screens   sign in · forgot · email code · sign up (PRD 34.5) ·
 *             waitlist · first website · set a new password · join
 *             by invitation · make the owner of an existing install
 *   motion    the card rises 8px out of a 2px blur, 0.4s iOS curve;
 *             switching screens does it again; none with reduced motion
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

/** the dot field and the dotted rings behind the card */
export function Backdrop() {
  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 -z-10 overflow-clip">
      <div className="absolute inset-0 [mask-image:radial-gradient(ellipse_55%_50%_at_50%_46%,#000_10%,transparent_72%)] bg-[radial-gradient(circle,var(--neutral-6)_1px,transparent_1.3px)] bg-[length:18px_18px]" />
      <svg className="absolute top-[46%] left-1/2 h-[1400px] w-[1400px] -translate-x-1/2 -translate-y-1/2 [mask-image:radial-gradient(circle,#000_30%,transparent_68%)]" viewBox="0 0 1400 1400" fill="none">
        {[300, 430, 570].map((r) => (
          <circle key={r} cx="700" cy="700" r={r} stroke="var(--neutral-7)" strokeWidth="1.5" strokeLinecap="round" strokeDasharray="0.1 9" />
        ))}
      </svg>
    </div>
  )
}

export function Art({ k }: { k: ArtKey }) {
  const ill = useArt(k)
  return (
    <div className="mx-auto h-[96px] w-[124px]">
      {ill && (
        <motion.div className="size-full" initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.5 }}>
          <DotArt ill={ill} maxPitch={2.8} />
        </motion.div>
      )}
    </div>
  )
}

export function AuthShell({ title, help, children, k, art = 'key', foot }: { title: string; help?: ReactNode; children: ReactNode; k: string; art?: ArtKey; foot?: ReactNode }) {
  const still = useReducedMotion()
  return (
    <div className="relative isolate flex min-h-dvh flex-col bg-raised">
      <Backdrop />
      <header className="flex px-5 pt-5 sm:px-8 sm:pt-7">
        <a href="/" className="flex items-center gap-2 rounded-[8px] outline-offset-4" aria-label="Clearlook home">
          <Mark size={24} />
          <span className="text-[17px] leading-none font-semibold tracking-[-0.03em] text-fg-1">Clearlook</span>
          <span title="Clearlook is in public beta" className="ml-0.5 inline-flex h-5 items-center rounded-[6px] bg-accent-soft px-1.5 text-[11px] leading-none font-medium text-accent-text">Beta</span>
        </a>
      </header>
      <main className="flex flex-1 items-center justify-center px-4 py-10">
        <motion.div
          key={k}
          initial={still ? false : { opacity: 0, y: 8, filter: 'blur(2px)' }}
          animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
          transition={{ duration: 0.4, ease: EASE }}
          className="w-full max-w-[400px]"
        >
          <div className="rounded-[18px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
            <div className="rounded-[14px] bg-raised px-6 pt-7 pb-6 shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)] sm:px-8">
              <Art k={art} />
              <h1 className="mt-4 text-center text-xl leading-7 font-semibold tracking-[-0.02em] text-balance text-fg-1">{title}</h1>
              {help && <p className="mx-auto mt-1.5 max-w-[320px] text-center text-md leading-[22px] text-pretty text-fg-3">{help}</p>}
              <div className="mt-7">{children}</div>
            </div>
            {foot && <div className="px-4 pt-2.5 pb-2 text-center text-md text-fg-3">{foot}</div>}
          </div>
        </motion.div>
      </main>
      <footer className="flex flex-col items-center gap-3 px-4 pb-7 text-center text-sm text-fg-4">
        <nav aria-label="Legal" className="flex gap-5">
          {[
            ['/legal/terms', 'Terms'],
            ['/legal/privacy', 'Privacy'],
            ['/legal/acceptable-use', 'Acceptable use'],
          ].map(([href, label]) => (
            <a key={href} href={href} className="hover-fine:text-fg-1">
              {label}
            </a>
          ))}
        </nav>
      </footer>
    </div>
  )
}

/** "or", between dotted lines */
function Or({ children = 'or' }: { children?: ReactNode }) {
  const dots = 'h-[2px] flex-1 bg-[radial-gradient(circle,var(--neutral-7)_0.9px,transparent_1.1px)] bg-[length:6px_2px] bg-repeat-x'
  return (
    <div className="my-2 flex items-center gap-3 text-sm text-fg-4" aria-hidden>
      <span className={dots} />
      {children}
      <span className={dots} />
    </div>
  )
}

const link = 'font-medium text-fg-1 hover-fine:underline underline-offset-2'

/* "Continue with Google": a plain link to the server, which sends the person to Google and back */
const GoogleMark = () => (
  <svg viewBox="0 0 24 24" className="size-[18px]" aria-hidden>
    <path fill="#EA4335" d="M12 10.2v3.9h5.5c-.24 1.43-1.68 4.2-5.5 4.2-3.3 0-6-2.74-6-6.1s2.7-6.1 6-6.1c1.88 0 3.14.8 3.86 1.49l2.63-2.54C16.8 3.47 14.6 2.5 12 2.5 6.75 2.5 2.5 6.75 2.5 12S6.75 21.5 12 21.5c5.48 0 9.12-3.85 9.12-9.28 0-.62-.07-1.1-.15-1.57H12z" />
    <path fill="#4285F4" d="M21.12 12.22c0-.62-.07-1.1-.15-1.57H12v3.9h5.5c-.11.67-.55 1.69-1.52 2.38l2.43 1.9c1.58-1.47 2.71-3.62 2.71-6.61z" />
    <path fill="#FBBC05" d="M6.42 14.1A6.1 6.1 0 0 1 6 12c0-.73.13-1.43.36-2.09L3.85 7.94A9.48 9.48 0 0 0 2.5 12c0 1.5.36 2.92 1 4.18l2.92-2.08z" />
    <path fill="#34A853" d="M12 21.5c2.6 0 4.78-.86 6.37-2.33l-2.43-1.9c-.65.46-1.53.79-2.94.79-2.42 0-4.47-1.6-5.2-3.82L3.5 16.18A9.5 9.5 0 0 0 12 21.5z" />
  </svg>
)
/** the share card whose page sent them here, counted once they join: the card, never the person */
const fromCard = () => (/^[A-Z0-9]{9}$/.exec(new URLSearchParams(location.search).get('card') ?? '') ?? [])[0]

const GoogleButton = () => (
  <a href={`/api/signup/v1/google${fromCard() ? `?card=${fromCard()}` : ''}`} className={buttonClass({ size: 'lg', className: 'w-full gap-2.5' })}>
    <GoogleMark />
    Continue with Google
  </a>
)
const googleText: Record<string, string> = {
  expired: 'That Google sign-in took too long. Try again.',
  cancelled: 'Google sign-in was cancelled.',
  failed: "Google didn't confirm the sign-in. Try again.",
  unreachable: "Google isn't answering right now. Try again in a moment, or use your email.",
  no_email: "Google didn't share an email address, so we can't tell who you are.",
  unverified_email: 'Google says this email address is not verified yet.',
  no_account: "There's no account for that Google email on this server. Ask your admin for an invite.",
  sso_required: 'Your organisation signs in with single sign-on. Use "Continue with SSO".',
  off: "Google sign-in isn't set up on this server.",
}
/** the authenticator-app step after Google: its ticket comes in a short cookie, read once */
function takeTicket(): string {
  if (new URLSearchParams(location.search).get('step') !== 'app') return ''
  const m = document.cookie.match(/(?:^|; )cl_mfa_ticket=([^;]+)/)
  document.cookie = 'cl_mfa_ticket=; Max-Age=0; Path=/'
  return m ? decodeURIComponent(m[1]) : ''
}

/** the tray foot on a side screen */
const BackTo = ({ onClick }: { onClick: () => void }) => (
  <button type="button" onClick={onClick} className="inline-flex items-center gap-1.5 rounded-[6px] px-1.5 py-1 hover-fine:text-fg-1 [&_svg]:size-3.5">
    <ArrowLeft /> Back to sign in
  </button>
)

/** a password with a show and hide eye */
function PasswordInput(props: Omit<React.ComponentProps<typeof Input>, 'type' | 'inputSize' | 'trailing'>) {
  const [shown, setShown] = useState(false)
  return (
    <Input
      {...props}
      inputSize="lg"
      type={shown ? 'text' : 'password'}
      trailing={
        <button type="button" onClick={() => setShown(!shown)} aria-label={shown ? 'Hide password' : 'Show password'} aria-pressed={shown}
          className="-mr-1.5 flex size-8 items-center justify-center rounded-[7px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1 [&_svg]:size-4">
          {shown ? <EyeOff /> : <Eye />}
        </button>
      }
    />
  )
}

function useSubmit(fn: () => Promise<void>) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const run = async (e?: React.FormEvent) => {
    e?.preventDefault()
    setBusy(true)
    setErr(null)
    try {
      await fn()
    } catch (x) {
      setErr(x as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return { busy, err, run }
}

// a wrong password stays a line under the form; a server that is down gets the Kit state
const Err = ({ err }: { err: ApiError | null }) => (err ? isSystemError(err) ? <ErrorNote error={err} /> : <Callout tone="danger">{err.message}</Callout> : null)

/* ── sign in, and forgot ─────────────────────────────── */

export function Login({ onDone: done }: { onDone: () => void }) {
  const [offer, setOffer] = useState(false)
  const onDone = () => setOffer(true)
  const [mode, setMode] = useState<'in' | 'forgot' | 'sent' | 'code'>('in')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [ticket, setTicket] = useState(takeTicket)
  const state = useSignupState()
  const signin = useSubmit(async () => {
    const r = await api<{ mfa_required?: boolean; ticket?: string }>('/api/auth/login', { email, password })
    if (r?.mfa_required && r.ticket) setTicket(r.ticket)
    else onDone()
  })
  const forgot = useSubmit(async () => {
    await api('/api/auth/forgot', { email })
    setMode('sent')
  })
  if (mode === 'sent')
    return (
      <AuthShell k="sent" art="envelope" title="Check your email" help={`If ${email} has an account, a link to set a new password is on its way. It works for 60 minutes.`}>
        <Button size="lg" className="w-full" leading={<ArrowLeft />} onClick={() => setMode('in')}>
          Back to sign in
        </Button>
      </AuthShell>
    )
  if (offer) return <OfferPasskey onDone={done} />
  if (ticket) return <AppCodeStep ticket={ticket} onBack={() => (setTicket(''), setPassword(''))} onDone={onDone} />
  if (mode === 'code') return <CodeSignIn first={email} onBack={() => setMode('in')} onDone={onDone} />
  if (mode === 'forgot')
    return (
      <AuthShell k="forgot" art="lock" title="Reset your password" help="We will email you a link to set a new one." foot={<BackTo onClick={() => setMode('in')} />}>
        <form className="flex flex-col gap-3" onSubmit={forgot.run}>
          <Input inputSize="lg" type="email" autoComplete="email" leading={<Mail />} value={email} onChange={(e) => setEmail(e.target.value)} placeholder="Your email" aria-label="Email" autoFocus />
          <Err err={forgot.err} />
          <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!email || forgot.busy}>
            {forgot.busy ? 'Sending' : 'Send the link'}
          </Button>
        </form>
      </AuthShell>
    )
  const sso = new URLSearchParams(location.search).get('sso')
  const g = new URLSearchParams(location.search).get('google')
  const ssoText: Record<string, string> = {
    none: 'Nobody has set up single sign-on for that email domain. Sign in with your password, or ask an admin.',
    expired: 'That sign-in took too long or was already used. Try again.',
    failed: 'Your provider did not confirm the sign-in. Try again, or ask an admin to check the provider settings.',
    unreachable: 'Your sign-in provider is not answering right now. Try again in a moment.',
    no_email: 'Your provider did not share an email address, so we cannot tell who you are.',
    unverified_email: 'Your provider says your email address is not verified.',
  }
  return (
    <AuthShell
      k="in"
      title="Sign in to Clearlook"
      help="Welcome back."
      foot={
        state?.open ? (
          <>
            New here?{' '}
            <a href="/signup" className={link}>
              Create an account
            </a>
          </>
        ) : state?.shared ? (
          // sign-ups paused: the form puts people on the waitlist, invited when they reopen
          <>
            New here?{' '}
            <a href="/signup" className={link}>
              Join the waitlist
            </a>
          </>
        ) : state ? (
          'New here? Ask your admin for an invite.'
        ) : undefined
      }
    >
      <form className="flex flex-col gap-3" onSubmit={signin.run}>
        {sso && ssoText[sso] && <Callout tone="danger">{ssoText[sso]}</Callout>}
        {g && googleText[g] && <Callout tone="danger">{googleText[g]}</Callout>}
        {state?.google && (
          <>
            <GoogleButton />
            <Or />
          </>
        )}
        <Input inputSize="lg" type="email" autoComplete="email" leading={<Mail />} value={email} onChange={(e) => setEmail(e.target.value)} placeholder="Your email" aria-label="Email" autoFocus />
        <PasswordInput autoComplete="current-password" leading={<Lock />} value={password} onChange={(e) => setPassword(e.target.value)} placeholder="Password" aria-label="Password" />
        <Err err={signin.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!email || !password || signin.busy}>
          {signin.busy ? 'Signing in' : 'Sign in'}
        </Button>
        {passkeysPossible() && (
          <>
            <Or />
            <PasskeyButton onDone={done} />
          </>
        )}
        <div className="mt-1 flex flex-wrap items-center justify-center gap-x-1 text-sm text-fg-3 [&>*]:rounded-[6px] [&>*]:px-1.5 [&>*]:py-1.5">
          <button type="button" onClick={() => setMode('forgot')} className="hover-fine:text-fg-1">
            Forgot password?
          </button>
          {state?.codes && (
            <button type="button" onClick={() => setMode('code')} className="hover-fine:text-fg-1">
              Email me a code
            </button>
          )}
          <SsoLink email={email} />
        </div>
      </form>
    </AuthShell>
  )
}

/* ── after a sign-in or sign-up without a passkey: offer one, never require it ──
 *   skipped  when this device can't make one, the account already has one,
 *            or "Not now" was pressed on this device before
 *   add      the device asks for a fingerprint, face or screen lock; next
 *            time "Sign in with a passkey" is all it takes
 * ───────────────────────────────────────────────────────── */
const SKIP_KEY = 'passkey-offer-skipped'
const deviceName = () => {
  const ua = navigator.userAgent
  return /iPhone/.test(ua) ? 'iPhone' : /iPad/.test(ua) ? 'iPad' : /Mac OS X/.test(ua) ? 'Mac' : /Android/.test(ua) ? 'Android' : /Windows/.test(ua) ? 'Windows' : 'This device'
}

function OfferPasskey({ onDone }: { onDone: () => void }) {
  const [show, setShow] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    let skipped = false
    try {
      skipped = localStorage.getItem(SKIP_KEY) === '1'
    } catch {}
    if (skipped || !passkeysPossible()) return onDone()
    api<{ passkeys: unknown[]; unavailable: string }>('/api/auth/passkeys')
      .then((r) => (r.passkeys.length || r.unavailable ? onDone() : setShow(true)))
      .catch(() => onDone())
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  const add = async () => {
    setBusy(true)
    setErr(null)
    try {
      const { options, ticket } = await api<{ options: { publicKey: unknown }; ticket: string }>('/api/auth/passkeys/options', {})
      const credential = await createPasskey(options)
      if (!credential) return
      await api('/api/auth/passkeys', { ticket, credential, name: deviceName() })
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const later = () => {
    try {
      localStorage.setItem(SKIP_KEY, '1')
    } catch {}
    onDone()
  }
  if (!show) return null
  return (
    <AuthShell k="passkey" art="fingerprint" title="Sign in faster next time" help="Add a passkey and sign in with your fingerprint, face or screen lock. No code to wait for. It's optional, and you can add one later in Settings › Account.">
      <div className="flex flex-col gap-3">
        <Button variant="primary" size="lg" className="w-full" leading={<KeyRound />} onClick={add} disabled={busy}>
          {busy ? 'Waiting for your device' : 'Add a passkey'}
        </Button>
        <Button size="lg" className="w-full" onClick={later} disabled={busy}>
          Not now
        </Button>
        {err && <ErrorNote error={err} />}
      </div>
    </AuthShell>
  )
}

/** sign in with a passkey: no email needed, the passkey says who you are */
function PasskeyButton({ onDone }: { onDone: () => void }) {
  const s = useSubmit(async () => {
    if (await passkeySignIn()) onDone()
  })
  return (
    <>
      <Button size="lg" className="w-full" leading={<KeyRound />} onClick={() => s.run()} disabled={s.busy}>
        {s.busy ? 'Waiting for your passkey' : 'Sign in with a passkey'}
      </Button>
      <Err err={s.err} />
    </>
  )
}

/** single sign-on: start from the email's domain (the providers come in step 5) */
function SsoLink({ email }: { email: string }) {
  const domain = email.split('@')[1] ?? ''
  return (
    <a href={`/api/auth/sso/start${domain ? `?domain=${encodeURIComponent(domain)}` : ''}`} className="hover-fine:text-fg-1">
      Use SSO
    </a>
  )
}

/* ── set a new password (from the emailed link) ──────── */

export function ResetPassword({ token, onDone }: { token: string; onDone: () => void }) {
  const [password, setPassword] = useState('')
  const s = useSubmit(async () => {
    await api('/api/auth/reset', { token, password })
    history.replaceState(null, '', '/')
    onDone()
  })
  return (
    <AuthShell k="reset" art="lock" title="Set a new password" help="At least 12 characters. Every other session signs out.">
      <form className="flex flex-col gap-5" onSubmit={s.run}>
        <Field label="New password" hint={password && password.length < 12 ? `${12 - password.length} more ${12 - password.length === 1 ? 'character' : 'characters'}` : undefined}>
          <PasswordInput autoComplete="new-password" leading={<Lock />} value={password} onChange={(e) => setPassword(e.target.value)} autoFocus />
        </Field>
        <Err err={s.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={password.length < 12 || s.busy}>
          {s.busy ? 'Saving' : 'Save and sign in'}
        </Button>
      </form>
    </AuthShell>
  )
}

/* ── join by invitation ──────────────────────────────── */

export function Join({ token, onDone }: { token: string; onDone: () => void }) {
  const [info, setInfo] = useState<{ email: string; org: string; inviter: string; has_account: boolean } | null>(null)
  const [gone, setGone] = useState<ApiError | null>(null)
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  useEffect(() => {
    api<typeof info>(`/api/auth/invite-info?token=${encodeURIComponent(token)}`)
      .then(setInfo)
      .catch(setGone)
  }, [token])
  const s = useSubmit(async () => {
    await api('/api/auth/signup', { invite: token, name, password })
    history.replaceState(null, '', '/')
    onDone()
  })
  if (gone)
    return (
      <AuthShell k="gone" art="broken" title="This invitation has ended" help={gone.message}>
        <Button size="lg" className="w-full" onClick={() => (history.replaceState(null, '', '/'), onDone())}>
          Go to sign in
        </Button>
      </AuthShell>
    )
  if (!info) return <AuthShell k="loading" art="loading" title="Opening your invitation">{null}</AuthShell>
  return (
    <AuthShell k="join" art="members" title={`Join ${info.org}`} help={`${info.inviter} invited ${info.email}.`}>
      <form className="flex flex-col gap-5" onSubmit={s.run}>
        {!info.has_account && (
          <Field label="Your name">
            <Input inputSize="lg" autoComplete="name" leading={<User />} value={name} onChange={(e) => setName(e.target.value)} placeholder="Ada Okafor" autoFocus />
          </Field>
        )}
        <Field label={info.has_account ? 'Your password' : 'Choose a password'} description={info.has_account ? undefined : 'At least 12 characters.'}>
          <PasswordInput autoComplete={info.has_account ? 'current-password' : 'new-password'} leading={<Lock />} value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Err err={s.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={password.length < 12 || s.busy}>
          {s.busy ? 'Joining' : `Join ${info.org}`}
        </Button>
      </form>
    </AuthShell>
  )
}

/* ── an install from before sign-in: make its owner ──── */

export function ClaimOwner({ onDone }: { onDone: () => void }) {
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const s = useSubmit(async () => {
    await api('/api/setup', { name, email, password })
    onDone()
  })
  return (
    <AuthShell k="claim" art="org" title="Create the owner account" help="This account will own the install.">
      <form className="flex flex-col gap-5" onSubmit={s.run}>
        <Field label="Your name">
          <Input inputSize="lg" autoComplete="name" leading={<User />} value={name} onChange={(e) => setName(e.target.value)} placeholder="Ada Okafor" autoFocus />
        </Field>
        <Field label="Email">
          <Input inputSize="lg" type="email" autoComplete="email" leading={<Mail />} value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@company.com" />
        </Field>
        <Field label="Password" description="At least 12 characters.">
          <PasswordInput autoComplete="new-password" leading={<Lock />} value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Err err={s.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!email || password.length < 12 || s.busy}>
          {s.busy ? 'Creating' : 'Create account'}
        </Button>
      </form>
    </AuthShell>
  )
}

/* ── sign up and email codes (PRD 34.5, screens 1 to 3) ──
 *   1  name and email, "Send my code"
 *   2  four boxes; paste fills all four; it sends on the fourth digit;
 *      "Send again" after 30 s; "Change email"
 *   3  "What's your website?" (FirstSite, once signed in)
 *   paused: the same form puts you on the waitlist
 * ─────────────────────────────────────────────────────── */


type SignupState = { shared: boolean; open: boolean; codes: boolean; google?: boolean }

function useSignupState() {
  const [s, set] = useState<SignupState | null>(null)
  useEffect(() => {
    api<SignupState>('/api/signup/v1/state').then(set).catch(() => set(null))
  }, [])
  return s
}

const browser = () => {
  let timezone = ''
  try {
    timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
  } catch {
    /* the server picks UTC */
  }
  return { timezone, language: navigator.language }
}

type Started = { sent?: boolean; waitlisted?: boolean; place?: number }

export function Signup({ onDone }: { onDone: () => void }) {
  const state = useSignupState()
  const [name, setName] = useState('')
  const [email, setEmail] = useState(() => new URLSearchParams(location.search).get('email') ?? '')
  // back from Google while sign-ups are paused: on the waitlist already
  const waitlisted = new URLSearchParams(location.search).get('waitlisted')
  const [step, setStep] = useState<'form' | 'code' | 'wait' | 'passkey'>(waitlisted ? 'wait' : 'form')
  const [place, setPlace] = useState(0)
  const [agreed, setAgreed] = useState(false)
  // our own funnel: someone opened the sign-up form
  useEffect(() => {
    selfTrack('signup_started')
    // from clearlook.dev/check: the site they looked at, kept until we ask for it
    const site = new URLSearchParams(location.search).get('site')
    if (site && site.length <= 253) sessionStorage.setItem('signup.site', site)
  }, [])
  const s = useSubmit(async () => {
    const r = await api<Started>('/api/signup/v1/start', { name, email, accept_terms: agreed, ...browser() })
    if (r.waitlisted) {
      setPlace(r.place ?? 0)
      setStep('wait')
    } else setStep('code')
  })
  const toSignIn = () => (history.replaceState(null, '', '/'), onDone())
  // sign-ups paused: the same form puts people on the waitlist (the server decides; this is the words)
  const waitlist = !!state && state.shared && !state.open
  // development: ?preview=signup shows the form even on a private server
  const preview = import.meta.env.DEV && new URLSearchParams(location.search).get('preview') === 'signup'
  if (state && !state.shared && !preview)
    return (
      <AuthShell k="closed" art="lock" title="Sign-ups are by invitation" help="Ask someone on this server to invite you.">
        <Button size="lg" className="w-full" leading={<ArrowLeft />} onClick={toSignIn}>
          Back to sign in
        </Button>
      </AuthShell>
    )
  if (step === 'wait')
    return (
      <AuthShell k="wait" art="hourglass" foot={<BackTo onClick={toSignIn} />} title="You're on the waitlist" help={place > 0 ? `Our free server is full right now. You're number ${place.toLocaleString()} in line, and we'll email ${email} when a place opens.` : `Our free server is full right now. We'll email ${waitlisted ?? email} when a place opens.`}>
        <div className="flex flex-col gap-3">
          <a href="https://github.com/clearlookhq/clearlook#self-hosting" className={buttonClass({ size: 'lg', className: 'w-full' })}>
            Run it yourself instead
          </a>
        </div>
      </AuthShell>
    )
  if (step === 'passkey') return <OfferPasskey onDone={() => (history.replaceState(null, '', '/'), onDone())} />
  if (step === 'code')
    return (
      <CodeStep
        email={email}
        resend={() => api('/api/signup/v1/start', { name, email, accept_terms: agreed, ...browser() })}
        onBack={() => setStep('form')}
        onDone={() => setStep('passkey')}
      />
    )
  return (
    <AuthShell
      k="signup"
      art="invite"
      title={waitlist ? 'Join the waitlist' : "Let's get you started"}
      help={waitlist ? "We're letting people in a few at a time. Leave your email and we'll send you a place." : "Free, no card. We'll email you a code."}
      foot={
        <>
          Have an account?{' '}
          <button type="button" onClick={toSignIn} className={link}>
            Sign in
          </button>
        </>
      }
    >
      <form className="flex flex-col gap-3" onSubmit={s.run}>
        {state?.google && (
          <>
            <GoogleButton />
            <p className="text-center text-sm text-pretty text-fg-3">
              Continuing with Google agrees to the{' '}
              <a href="/legal/terms" target="_blank" rel="noopener" className={link}>
                terms
              </a>{' '}
              and the{' '}
              <a href="/legal/dpa" target="_blank" rel="noopener" className={link}>
                data processing agreement
              </a>
              .
            </p>
            <Or>or with your email</Or>
          </>
        )}
        <Input inputSize="lg" autoComplete="name" leading={<User />} value={name} onChange={(e) => setName(e.target.value)} placeholder="Your name" aria-label="Your name" autoFocus />
        <Input inputSize="lg" type="email" autoComplete="email" leading={<Mail />} value={email} onChange={(e) => setEmail(e.target.value)} placeholder="Your email" aria-label="Your email" />
        <Checkbox
          className="mt-1"
          checked={agreed}
          onChange={(e) => setAgreed(e.target.checked)}
          label={
            <span className="text-fg-2">
              I agree to the{' '}
              <a href="/legal/terms" target="_blank" rel="noopener" className="text-fg-1 underline decoration-[var(--neutral-7)] underline-offset-2">
                terms
              </a>{' '}
              and the{' '}
              <a href="/legal/dpa" target="_blank" rel="noopener" className="text-fg-1 underline decoration-[var(--neutral-7)] underline-offset-2">
                data processing agreement
              </a>
              .
            </span>
          }
        />
        <Err err={s.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!email.includes('@') || !agreed || s.busy}>
          {s.busy ? 'Sending' : waitlist ? 'Join the waitlist' : 'Send my code'}
        </Button>
      </form>
    </AuthShell>
  )
}

/** sign in with a code instead of a password */
function CodeSignIn({ first, onBack, onDone }: { first: string; onBack: () => void; onDone: () => void }) {
  const [email, setEmail] = useState(first)
  const [sent, setSent] = useState(false)
  const s = useSubmit(async () => {
    await api('/api/signup/v1/start', { email, intent: 'signin', ...browser() })
    setSent(true)
  })
  if (sent) return <CodeStep email={email} resend={() => api('/api/signup/v1/start', { email, intent: 'signin' })} onBack={() => setSent(false)} onDone={onDone} />
  return (
    <AuthShell k="code-in" art="envelope" title="Sign in with a code" help="We'll email you a 4-digit code." foot={<BackTo onClick={onBack} />}>
      <form className="flex flex-col gap-3" onSubmit={s.run}>
        <Input inputSize="lg" type="email" autoComplete="email" leading={<Mail />} value={email} onChange={(e) => setEmail(e.target.value)} placeholder="Your email" aria-label="Email" autoFocus />
        {s.err?.code === 'no_account' ? (
          <Callout tone="danger">
            {s.err.message}{' '}
            <a href={`/signup?email=${encodeURIComponent(email)}`} className={link}>
              Create an account
            </a>
          </Callout>
        ) : (
          <Err err={s.err} />
        )}
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!email.includes('@') || s.busy}>
          {s.busy ? 'Sending' : 'Send my code'}
        </Button>
      </form>
    </AuthShell>
  )
}

function CodeStep({ email, resend, onBack, onDone }: { email: string; resend: () => Promise<unknown>; onBack: () => void; onDone: () => void }) {
  const [digits, setDigits] = useState(['', '', '', ''])
  const [wait, setWait] = useState(30)
  const [note, setNote] = useState('')
  const [ticket, setTicket] = useState('')
  const boxes = useRef<(HTMLInputElement | null)[]>([])
  useEffect(() => {
    if (wait <= 0) return
    const t = setTimeout(() => setWait(wait - 1), 1000)
    return () => clearTimeout(t)
  }, [wait])
  const s = useSubmit(async () => {
    try {
      const r = await api<{ mfa_required?: boolean; ticket?: string }>('/api/signup/v1/verify', { email, code: digits.join(''), card: fromCard() })
      if (r?.mfa_required && r.ticket) setTicket(r.ticket)
      else onDone()
    } catch (e) {
      setDigits(['', '', '', ''])
      boxes.current[0]?.focus()
      throw e
    }
  })
  const fill = (from: number, text: string) => {
    const got = text.replace(/\D/g, '').slice(0, 4 - from).split('')
    if (!got.length) return
    const next = [...digits]
    got.forEach((d, i) => (next[from + i] = d))
    setDigits(next)
    const at = Math.min(from + got.length, 3)
    boxes.current[at]?.focus()
  }
  useEffect(() => {
    if (digits.every(Boolean) && !s.busy) s.run()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [digits])
  const again = useSubmit(async () => {
    await resend()
    setWait(30)
    setNote('A new code is on its way.')
  })
  if (ticket) return <AppCodeStep ticket={ticket} onBack={onBack} onDone={onDone} />
  return (
    <AuthShell k="code" art="envelope" title="Check your email" help={<>We sent a 4-digit code to <span className="text-fg-1">{email}</span>.</>}>
      <form className="flex flex-col gap-5" onSubmit={s.run}>
        <div className="flex justify-between gap-3" role="group" aria-label="Your 4-digit code">
          {digits.map((d, i) => (
            <input
              key={i}
              ref={(el) => {
                boxes.current[i] = el
              }}
              value={d}
              autoFocus={i === 0}
              inputMode="numeric"
              autoComplete={i === 0 ? 'one-time-code' : 'off'}
              aria-label={`Digit ${i + 1}`}
              maxLength={4}
              disabled={s.busy}
              onChange={(e) => {
                const v = e.target.value
                if (!v) {
                  const next = [...digits]
                  next[i] = ''
                  setDigits(next)
                  return
                }
                fill(i, v.slice(-4))
              }}
              onPaste={(e) => {
                e.preventDefault()
                fill(0, e.clipboardData.getData('text'))
              }}
              onKeyDown={(e) => {
                if (e.key === 'Backspace' && !digits[i] && i > 0) boxes.current[i - 1]?.focus()
              }}
              className="h-14 w-full min-w-0 rounded-[10px] bg-raised text-center text-2xl font-medium text-fg-1 tabular-nums shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none hover-fine:shadow-[inset_0_0_0_1px_var(--neutral-8)] focus:shadow-[inset_0_0_0_2px_var(--fg-1)] disabled:opacity-60"
            />
          ))}
        </div>
        <Err err={s.err ?? again.err} />
        {note && !s.err && <p className="text-md text-fg-3">{note}</p>}
        <div className="flex items-center justify-between text-md">
          <button type="button" onClick={onBack} className="text-fg-3 hover-fine:text-fg-1">
            Change email
          </button>
          <button type="button" disabled={wait > 0 || again.busy} onClick={() => again.run()} className="text-fg-1 tabular-nums hover-fine:underline disabled:text-fg-4 disabled:no-underline">
            {wait > 0 ? `Send again in ${wait}s` : again.busy ? 'Sending' : 'Send again'}
          </button>
        </div>
      </form>
    </AuthShell>
  )
}

/** the second step (security PRD 4.1): the code from an authenticator app, or a recovery code */
function AppCodeStep({ ticket, onBack, onDone }: { ticket: string; onBack: () => void; onDone: () => void }) {
  const [code, setCode] = useState('')
  const [recovery, setRecovery] = useState(false)
  const s = useSubmit(async () => {
    try {
      await api('/api/auth/mfa/verify', { ticket, code })
      onDone()
    } catch (e) {
      setCode('')
      throw e
    }
  })
  const ready = recovery ? code.replace(/[^a-z0-9]/gi, '').length === 10 : code.replace(/\D/g, '').length === 6
  useEffect(() => {
    if (!recovery && ready && !s.busy) s.run()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [code])
  return (
    <AuthShell
      k={recovery ? 'recovery' : 'app-code'}
      art="key"
      title={recovery ? 'Use a recovery code' : 'Enter your app code'}
      help={recovery ? 'Type one of the codes you saved when you set up your app. Each works once.' : 'Open your authenticator app and type the 6-digit code for Clearlook.'}
      foot={<BackTo onClick={onBack} />}
    >
      <form className="flex flex-col gap-3" onSubmit={s.run}>
        <Input
          key={recovery ? 'r' : 'a'}
          inputSize="lg"
          value={code}
          onChange={(e) => setCode(recovery ? e.target.value.slice(0, 14) : e.target.value.replace(/\D/g, '').slice(0, 6))}
          placeholder={recovery ? 'xxxx-xxxx-xx' : '123456'}
          aria-label={recovery ? 'Recovery code' : 'Code from your app'}
          inputMode={recovery ? 'text' : 'numeric'}
          autoComplete="one-time-code"
          autoFocus
          disabled={s.busy}
          className="text-center font-mono tracking-[0.2em] tabular-nums"
        />
        <Err err={s.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!ready || s.busy}>
          {s.busy ? 'Checking' : 'Sign in'}
        </Button>
        <button type="button" onClick={() => (setRecovery(!recovery), setCode(''))} className="mx-auto rounded-[6px] px-1.5 py-1.5 text-sm text-fg-3 hover-fine:text-fg-1">
          {recovery ? 'Use my app instead' : 'Lost your phone? Use a recovery code'}
        </button>
      </form>
    </AuthShell>
  )
}

/** screen 3: the first website, right after signing up */
export function FirstSite({ orgId, onDone }: { orgId: number; onDone: (projectId: number) => void }) {
  const [url, setUrl] = useState(() => sessionStorage.getItem('signup.site') ?? '')
  const [wait, setWait] = useState<SiteWait | null>(null)
  const s = useSubmit(async () => {
    const r = await api<{ project_id: number } | SiteWait>(`/api/orgs/${orgId}/projects`, { url })
    sessionStorage.removeItem('signup.site')
    if ('waitlist' in r) return setWait(r)
    onDone(r.project_id)
  })
  if (wait)
    return (
      <AuthShell k="site" art="radar" title={`${wait.name} is on the waitlist`} help={wait.message}>
        <p className="text-center text-md text-fg-1 tabular-nums">Your place: {wait.place.toLocaleString()}</p>
      </AuthShell>
    )
  return (
    <AuthShell k="site" art="radar" title="What's your website?" help="We'll set up tracking, uptime checks and a status page for it.">
      <form className="flex flex-col gap-5" onSubmit={s.run}>
        <Field label="Paste your website address">
          <Input inputSize="lg" inputMode="url" autoComplete="url" leading={<Globe2 />} value={url} onChange={(e) => setUrl(e.target.value)} placeholder="example.com" autoFocus />
        </Field>
        <Err err={s.err} />
        <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!url.trim() || s.busy}>
          {s.busy ? 'Setting it up' : 'Set it up'}
        </Button>
      </form>
    </AuthShell>
  )
}
