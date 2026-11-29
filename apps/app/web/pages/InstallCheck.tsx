import { useEffect, useState } from 'react'
import { Check } from 'lucide-react'
import { Mark } from '../Mark'
import { api, type ApiError } from '../lib/api'

/* the link in "Send to my developer": is data arriving yet? No sign-in (PRD 34.5.4) */

type Answer = { site: string; receiving: boolean; hosts?: { host: string; views: number }[] }

export function InstallCheck({ token }: { token: string }) {
  const [a, setA] = useState<Answer | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    let stop = false
    const look = () =>
      api<Answer>(`/api/install/${encodeURIComponent(token)}`)
        .then((r) => !stop && setA(r))
        .catch((e) => !stop && setErr(e))
    look()
    const t = setInterval(() => document.visibilityState === 'visible' && look(), 10_000)
    return () => ((stop = true), clearInterval(t))
  }, [token])
  return (
    <div className="flex min-h-dvh items-center justify-center bg-raised px-4">
      <div className="w-full max-w-[420px]">
        <Mark size={28} />
        {err ? (
          <>
            <h1 className="mt-5 text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">This link is not valid</h1>
            <p className="mt-1 text-md text-fg-3">{err.message}</p>
          </>
        ) : !a ? (
          <h1 className="mt-5 text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Checking</h1>
        ) : (
          <>
            <h1 className="mt-5 text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">{a.receiving ? `${a.site} is sending data` : `Nothing from ${a.site} yet`}</h1>
            <div className="mt-5 flex items-center gap-3 rounded-[12px] bg-raised px-3.5 py-3 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
              {a.receiving ? (
                <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-positive-soft text-positive-text">
                  <Check className="size-4" strokeWidth={2.5} />
                </span>
              ) : (
                <span className="relative flex size-7 shrink-0 items-center justify-center">
                  <span className="absolute size-3 animate-ping rounded-full bg-[var(--warning)] opacity-30 motion-reduce:hidden" />
                  <span className="size-2 rounded-full bg-[var(--warning)]" />
                </span>
              )}
              <p className="text-md text-pretty text-fg-2">
                {a.receiving
                  ? `Tracking works.${a.hosts?.[0] ? ` Latest page views from ${a.hosts[0].host}.` : ''} You're done.`
                  : 'Add the script, publish, then open the site once. This page checks every 10 seconds.'}
              </p>
            </div>
          </>
        )}
      </div>
    </div>
  )
}
