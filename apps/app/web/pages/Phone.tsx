import { useEffect, useState } from 'react'
import { Bell, Check, Share, SquarePlus } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, type ApiError } from '../lib/api'
import { Mark } from '../Mark'
import { isIOS, pushPossible, standalone, subscribeHere } from '../lib/push'
import { FormError } from '../components/ErrorNote'

/* ─────────────────────────────────────────────────────────
 * THE PHONE PAGE (opened from the QR code, PRD 28.12)
 *   iPhone in Safari   web push needs the Home Screen app, and that
 *                      app keeps its own sign-in; so the link is not
 *                      spent here: the manifest carries it, and the
 *                      installed app spends it when it opens
 *   everywhere else    sign in with the link, then one tap allows
 *                      notifications and a test arrives
 * ───────────────────────────────────────────────────────── */

type State = 'checking' | 'install' | 'allow' | 'done' | 'denied' | 'unsupported' | 'expired'

export function Phone({ token }: { token: string }) {
  const [state, setState] = useState<State>('checking')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (isIOS() && !standalone()) {
      // the installed app starts at /phone?t=… and signs itself in
      document.querySelector('link[rel="manifest"]')?.setAttribute('href', `/manifest.webmanifest?pair=${encodeURIComponent(token)}`)
      setState('install')
      return
    }
    api('/api/auth/phone', { t: token })
      .then(() => {
        history.replaceState(null, '', '/phone')
        setState(pushPossible() ? 'allow' : 'unsupported')
      })
      .catch(async () => {
        // the Home Screen app always starts at the address it was installed with: once its code is
        // spent, later launches are simply signed in, so open the app (or finish asking)
        try {
          await api('/api/auth/me')
          if (pushPossible() && Notification.permission === 'granted') location.replace('/')
          else setState(pushPossible() ? 'allow' : 'unsupported')
        } catch {
          setState('expired')
        }
      })
  }, [token])

  const allow = async () => {
    setBusy(true)
    setErr(null)
    try {
      setState((await subscribeHere()) === 'ok' ? 'done' : 'denied')
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }

  const copy: Record<State, [string, string]> = {
    checking: ['Connecting your phone', ''],
    install: ['Add it to your Home Screen', 'iPhone only sends notifications to apps on the Home Screen. It takes a few seconds.'],
    allow: ['Allow notifications', 'Alerts arrive here even when the app is closed.'],
    done: ['You’re set', 'A test alert just arrived. You can close this.'],
    denied: ['Notifications are off', 'Turn them on in Settings, Notifications, Analytics, then open this page again.'],
    unsupported: ['This browser cannot get notifications', 'Open the link in Chrome or Safari, or use the ntfy app instead.'],
    expired: ['This code has expired', 'Show a new QR code on your computer and scan it again.'],
  }
  return (
    <div className="flex min-h-dvh flex-col bg-raised px-6 pt-10 pb-8">
      <Mark size={28} />
      <div className="mx-auto flex w-full max-w-[360px] flex-1 flex-col justify-center gap-6">
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">{copy[state][0]}</h1>
          {copy[state][1] && <p className="mt-1 text-md text-pretty text-fg-3">{copy[state][1]}</p>}
        </div>
        {state === 'install' && (
          <ol className="flex flex-col gap-3 text-md text-fg-1">
            <li className="flex items-center gap-3">
              <Step n={1} /> Tap <Share className="size-4 text-accent" aria-label="Share" /> at the bottom of Safari
            </li>
            <li className="flex items-center gap-3">
              <Step n={2} /> Tap <SquarePlus className="size-4" aria-hidden /> Add to Home Screen
            </li>
            <li className="flex items-center gap-3">
              <Step n={3} /> Open Analytics from your Home Screen
            </li>
          </ol>
        )}
        {state === 'allow' && (
          <Button variant="primary" size="lg" leading={<Bell />} onClick={allow} disabled={busy} className="w-full">
            {busy ? 'Waiting for your answer' : 'Allow notifications'}
          </Button>
        )}
        {state === 'done' && (
          <span className="flex size-12 items-center justify-center rounded-full bg-positive-soft text-positive-text">
            <Check className="size-6" strokeWidth={2.5} />
          </span>
        )}
        {state === 'allow' && <p className="text-sm text-fg-4">Push may not wake you if your phone is on silent.</p>}
        <FormError error={err} />
      </div>
    </div>
  )
}

const Step = ({ n }: { n: number }) => <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-sm text-fg-2">{n}</span>
