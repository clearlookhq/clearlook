import { useLayoutEffect, useRef, useState } from 'react'
import { Download } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { QRRipple } from './QRRipple'

/* ─────────────────────────────────────────────────────────
 * QR CARD (the qr-code-animation card, always open)
 *   the code in a white card on a soft tray, SVG and PNG side
 *   by side under it. The ripple plays when you act on it:
 *   a download, or a click on the code (from where you click).
 * ───────────────────────────────────────────────────────── */

const OUTER_PAD = 6
const CARD_PAD = 20 // the same white on every side, so the card is a square

/** fills its column like the cards around it; the code fills the white card, an even margin round it */
export function QrCard({ value, svgHref, pngHref }: { value: string; svgHref: string; pngHref: string }) {
  const tray = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState(0)
  useLayoutEffect(() => {
    const el = tray.current
    if (!el) return
    const measure = () => setSize(Math.max(120, Math.floor(el.clientWidth - OUTER_PAD * 2 - CARD_PAD * 2)))
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const [ripple, setRipple] = useState(0)
  const at = useRef<{ x: number; y: number } | undefined>(undefined)
  const fire = (x = 0.5, y = 0.5) => {
    at.current = { x, y: 1 - y } // the shader measures up from the bottom
    setRipple((n) => n + 1)
  }
  const save = (href: string) => {
    fire()
    window.setTimeout(() => location.assign(href), 180) // let the ripple start before the download takes over
  }
  return (
    <div ref={tray} className="flex w-full flex-col rounded-[22px] bg-[var(--neutral-3)] shadow-[inset_0_0_0_1px_var(--neutral-4)]" style={{ padding: OUTER_PAD, gap: OUTER_PAD }}>
      <button
        type="button"
        aria-label="QR code for your page. Click to see it ripple."
        onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          fire((e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height)
        }}
        className="relative flex cursor-pointer items-center justify-center overflow-hidden rounded-[16px] bg-white shadow-[0_2px_4px_rgba(51,51,51,0.06),0_1px_2px_rgba(51,51,51,0.04),0_0_0_0.5px_#ebebeb] transition-transform duration-150 ease-out active:scale-[0.99]"
        style={{ padding: CARD_PAD }}
      >
        {size > 0 && <QRRipple value={value} size={size} fgColor="#111111" bgColor="#ffffff" glowColor="#1d4ed8" triggerKey={ripple} origin={at.current} borderRadius={10} />}
        <span aria-hidden className="pointer-events-none absolute inset-0 rounded-[16px] shadow-[inset_0_-1px_1px_-0.5px_rgba(51,51,51,0.06)]" />
      </button>
      <div className="flex" style={{ gap: OUTER_PAD }}>
        <Button size="sm" className="flex-1 rounded-full" leading={<Download />} onClick={() => save(svgHref)}>
          SVG
        </Button>
        <Button size="sm" className="flex-1 rounded-full" leading={<Download />} onClick={() => save(pngHref)}>
          PNG
        </Button>
      </div>
    </div>
  )
}
