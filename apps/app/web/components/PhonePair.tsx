import { useEffect, useRef, useState } from 'react'
import { Check } from 'lucide-react'
import { api, type ApiError } from '../lib/api'
import { pushPossible, subscribeHere } from '../lib/push'
import { FormError } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * CONNECT A PHONE (PRD 28.12)
 *   the QR code opens the app on the phone, signed in through a
 *   one-time link (10 minutes); the phone allows notifications and
 *   a test arrives; this panel ticks "Phone connected" when the
 *   phone appears. "Use this computer" subscribes this browser.
 * ───────────────────────────────────────────────────────── */

type Device = { id: number; device: string; created_at: string }

export function PhonePair({ onReady }: { onReady: (ready: boolean) => void }) {
  const [pair, setPair] = useState<{ url: string; qr_svg: string } | null>(null)
  const [devices, setDevices] = useState<Device[] | null>(null)
  const [fresh, setFresh] = useState<Device | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const known = useRef<Set<number> | null>(null)

  useEffect(() => {
    api<{ url: string; qr_svg: string }>('/api/push/pair', {}).then(setPair, setErr)
    let stop = false
    const poll = async () => {
      try {
        const r = await api<{ devices: Device[] }>('/api/push/devices')
        if (stop) return
        if (!known.current) known.current = new Set(r.devices.map((d) => d.id))
        const added = r.devices.find((d) => !known.current!.has(d.id))
        if (added) setFresh(added)
        setDevices(r.devices)
      } catch {
        /* keep polling */
      }
    }
    poll()
    const t = setInterval(poll, 2000)
    return () => ((stop = true), clearInterval(t))
  }, [])
  useEffect(() => onReady(!!fresh || !!devices?.length), [fresh, devices, onReady])

  const here = async () => {
    setBusy(true)
    setErr(null)
    try {
      if ((await subscribeHere()) === 'denied') setErr({ message: 'Notifications are blocked for this site. Allow them in the browser’s site settings.' } as ApiError)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-5">
        <div className="size-[148px] shrink-0 rounded-[12px] bg-white p-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
          {pair ? <div className="size-full [&>svg]:size-full" dangerouslySetInnerHTML={{ __html: pair.qr_svg }} /> : <div className="size-full animate-pulse rounded-[6px] bg-[var(--neutral-3)]" />}
        </div>
        <div className="min-w-0 text-md">
          <p className="text-fg-1">Scan with your phone’s camera.</p>
          <p className="mt-1 text-pretty text-fg-3">Allow notifications there and a test alert arrives. On iPhone, add it to your Home Screen first; the page shows how.</p>
        </div>
      </div>
      <div className="flex items-center gap-3 rounded-[10px] bg-raised px-3.5 py-2.5 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
        {fresh ? (
          <span className="flex size-6 items-center justify-center rounded-full bg-positive-soft text-positive-text">
            <Check className="size-3.5" strokeWidth={2.75} />
          </span>
        ) : (
          <span className="relative flex size-6 items-center justify-center">
            <span className="absolute size-3 animate-ping rounded-full bg-accent opacity-30 motion-reduce:hidden" />
            <span className="size-2 rounded-full bg-accent" />
          </span>
        )}
        <span className="min-w-0 flex-1 text-md">
          <span className="block text-fg-1">{fresh ? `${fresh.device} connected` : 'Waiting for your phone'}</span>
          {!fresh && !!devices?.length && <span className="block text-sm text-fg-3">Already connected: {devices.map((d) => d.device).join(', ')}</span>}
        </span>
        {pushPossible() && !fresh && (
          <button type="button" onClick={here} disabled={busy} className="shrink-0 text-sm text-accent-text hover-fine:underline disabled:opacity-60">
            {busy ? 'Asking…' : 'Use this computer'}
          </button>
        )}
      </div>
      <FormError error={err} />
    </div>
  )
}
