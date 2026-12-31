import { useState } from 'react'
import { CodeBlock, IconToggle } from '@platform/ui/components/patterns'
import { Panel, Setting } from './SettingsKit'
import type { Project } from '../lib/api'

/* Settings › Privacy: the visitor opt-out link and a privacy notice to paste into the site's own
 * policy, for the places with their own rules. Wording, not legal advice. */
type Place = 'eu' | 'uk' | 'us' | 'ng'
const PLACES: { id: Place; label: string }[] = [
  { id: 'eu', label: 'EU' },
  { id: 'uk', label: 'UK' },
  { id: 'us', label: 'US' },
  { id: 'ng', label: 'Nigeria' },
]

const COMMON = `We use Clearlook to understand how people use this website: which pages are read, where visitors come from, and how many contact us. Clearlook sets no cookies, does not fingerprint your device and does not store your IP address: it is used once to find your country and then discarded. When you tap a WhatsApp, phone or email link, only the kind of link is recorded, never the number, address or message.`

function notice(place: Place, name: string): string {
  const optout = 'You can stop being counted at any time, free of charge, by visiting [your privacy page]#clearlook-optout.'
  switch (place) {
    case 'eu':
      return `${COMMON}

We rely on our legitimate interest in understanding and improving our website (Article 6(1)(f) GDPR). Because no cookies or similar identifiers are stored on your device, no consent banner is needed for this. Clearlook processes this data on our behalf as our processor. ${optout}

To ask about or delete data, contact ${name} at [your email].`
    case 'uk':
      return `${COMMON}

We use this only to produce statistics that help us improve our website, as allowed by the Data (Use and Access) Act 2025, and you cannot be identified from it. ${optout}

To ask about or delete data, contact ${name} at [your email].`
    case 'us':
      return `${COMMON}

We do not sell or share your personal information, and we do not use it for targeted advertising. We honor Global Privacy Control signals. ${optout}

To ask about or delete data, contact ${name} at [your email].`
    case 'ng':
      return `${COMMON}

${name} is the data controller. We use this information only to understand and improve our website, in line with the Nigeria Data Protection Act 2023 and its General Application and Implementation Directive. ${optout}

To ask about, correct or delete data, or to withdraw, contact ${name} at [your email].`
  }
}

export function PrivacyKit({ project }: { project: Project }) {
  const [place, setPlace] = useState<Place>('eu')
  return (
    <>
      <Panel>
        <Setting title="Opt-out link" help="Put this on your privacy page. A visitor who opens it is never counted again in that browser." stack>
          <CodeBlock code={`<a href="#clearlook-optout" onclick="clearlook.optOut(); this.textContent = 'You will not be counted on this site.'; return false">Don't count my visits</a>`} />
          <p className="text-sm text-fg-3">
            Or link to any page of your site with <code className="text-fg-2">#clearlook-optout</code> at the end. Needs script 0.4.0 or later.
          </p>
        </Setting>
      </Panel>
      <Panel>
        <Setting title="Privacy notice" help="Paste this into your privacy policy and fill in the parts in brackets. A starting point, not legal advice." stack>
          <div className="w-fit">
            <IconToggle value={place} onChange={(v) => setPlace(v as Place)} items={PLACES} />
          </div>
          <CodeBlock wrap code={notice(place, project.name)} />
          <p className="text-sm text-fg-3">
            Every field the script sends is listed on <a className="text-fg-1 underline decoration-[var(--neutral-6)] underline-offset-2" href="https://docs.clearlook.dev/what-we-collect" target="_blank" rel="noreferrer">What the script collects</a>.
          </p>
        </Setting>
      </Panel>
    </>
  )
}
