import { FileJson, LayoutList, RotateCcw, Smartphone } from 'lucide-react'
import { LinkDoctor, type Diagnosis } from '../../app/web/components/LinkDoctor'
import { API } from './did'
import { Btn, Cell, Cells, Dark, Hero, Railed, Row } from './links-kit'

/* clearlook.dev/link-doctor (Deep Links PRD A7, DL-39): the free link doctor. Paste any app link
 * and say what happened; the same doctor as in the app, without the project's taps. Links made
 * elsewhere get their files and redirects checked from outside. */

const SIGNUP = 'https://app.clearlook.dev/signup'

async function ask(link: string, said: string): Promise<Diagnosis> {
  let res: Response
  try {
    res = await fetch(API + '/api/links/doctor', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ link, said }) })
  } catch {
    throw { message: "We couldn't reach Clearlook. Check your connection, then try again." }
  }
  const out = await res.json().catch(() => null)
  if (!res.ok) throw { message: out?.message ?? 'The doctor could not answer. Try again.' }
  return out as Diagnosis
}

const LOOKS = [
  { icon: RotateCcw, lead: 'The tap, replayed.', rest: 'As that phone, in that app, through the same path a real tap takes. Nothing is counted.' },
  { icon: FileJson, lead: 'The two files.', rest: "What the domain serves to iPhones and Android, and Apple's and Google's own copies." },
  { icon: Smartphone, lead: "The app's setup.", rest: 'Team ID, signing keys, store IDs, the URL scheme and the page for computers.' },
  { icon: LayoutList, lead: 'The screen.', rest: 'Whether the app has the screen the link points at, when its screens are saved.' },
]

export function Doctor() {
  return (
    <Railed
      hero={
        <Hero kicker="Free link doctor · no account" title="Why didn't my link open the app?" rest="Paste it, say what happened, and get the cause and the fix, with every check it rests on." />
      }
      side={[
        ['ask', 'Ask'],
        ['looks', 'What it checks'],
      ]}
    >
      <Row id="ask" title="Paste a link." rest="Any app link: made with Clearlook, Firebase, Branch or your own domain.">
        <div className="mx-auto w-full max-w-[680px] px-6 py-10 sm:px-10">
          <LinkDoctor ask={ask} />
        </div>
      </Row>
      <Row id="looks" title="What it checks." rest="Plain checks, the same ones support would run. The answer lists each one it used.">
        <Cells cols={4}>
          {LOOKS.map((l) => (
            <Cell key={l.lead}>
              <l.icon className="mb-4 size-5 text-fg-3" aria-hidden />
              <p className="text-[16px] leading-[1.55] text-pretty">
                <span className="font-medium text-fg-1">{l.lead}</span> <span className="text-fg-3">{l.rest}</span>
              </p>
            </Cell>
          ))}
        </Cells>
      </Row>
      <Dark>
        <div className="px-6 py-20 sm:px-10">
          <h2 className="max-w-[620px] text-[34px] leading-[1.12] font-medium tracking-[-0.03em] text-balance">
            Links that tell you why. <span className="text-[oklch(1_0_0/0.45)]">Clearlook checks your app links every day, and the doctor in the app shows each phone's real taps beside the replay. Free.</span>
          </h2>
          <div className="mt-8 flex flex-wrap gap-2">
            <Btn href={SIGNUP} kind="white">
              Start free
            </Btn>
            <Btn href="/switch/firebase-dynamic-links" kind="line">
              Moving from Firebase
            </Btn>
          </div>
        </div>
      </Dark>
    </Railed>
  )
}
