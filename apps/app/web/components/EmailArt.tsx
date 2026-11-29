import { DotArt, useArt, type ArtKey } from '@platform/ui/kit/DotArt'
import { Mark } from '../Mark'

/** development only: a Kit illustration alone on white, captured to PNG for emails (scripts/email-art.mjs) */
export function EmailArt({ art }: { art: ArtKey | 'mark' }) {
  const ill = useArt(art === 'mark' ? 'chart' : art)
  if (art === 'mark')
    return (
      <div id="art" style={{ width: 48, height: 48, background: '#fff' }}>
        <Mark size={48} />
      </div>
    )
  return (
    <div style={{ background: '#fff', width: 520, height: 300, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
      <div id="art" style={{ width: 360, height: 260 }}>
        {ill && <DotArt ill={ill} maxPitch={4} hover={false} />}
      </div>
    </div>
  )
}
