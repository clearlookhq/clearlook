/* Diagnosis: the shapes the server sends (internal/diagnosis/report.go) and the words for them. */

export type Source = 'clearlook_check' | 'real_visitors' | 'search_console' | 'google_lab'
export const SOURCE: Record<Source, string> = { clearlook_check: 'Clearlook check', real_visitors: 'Real visitors', search_console: 'Google Search Console', google_lab: 'Google lab test' }

export type Fact = { text: string; source: Source }
export type Sure = 'high' | 'medium' | 'low'
export type StageId = 'found' | 'clicked' | 'stayed' | 'converted'

export type Verdict = {
  state: 'problem' | 'unreachable' | 'blocked_check' | 'not_installed' | 'no_visits' | 'new_site' | 'not_enough_data' | 'fell' | 'healthy'
  title: string
  text: string
  cause?: string
  stage?: StageId
  confidence?: Sure
  evidence: Fact[] | null
  next?: { label: string; kind: 'fix' | 'install' | 'search_console' | 'goals' | 'retry' | 'channels' | 'web' | 'uptime'; issue?: string }
}

export type Stage = {
  id: StageId
  title: string
  question: string
  status: 'working' | 'problem' | 'blocked' | 'not_enough_data' | 'not_set_up'
  number?: string
  label?: string
  source?: Source
  change?: string
  better?: boolean
  note?: string
  worst?: boolean
}

export type Issue = {
  id: string
  stage: StageId
  blocking?: boolean
  title: string
  text: string
  why: string
  pages: string[] | null
  affected: number
  affected_text: string
  source: Source
  confidence: Sure
  confidence_why: string
  effort: string
  steps: string[] | null
  wait: string
  evidence: Fact[] | null
  /** what the next check looks for */
  fixed_when?: string
  area?: Area['id']
  /** 3 blocks the site's job, 2 hurts it, 1 is a small thing */
  severity?: 1 | 2 | 3
  /** the site's own words it is about */
  quotes?: string[]
  /** their own sentences, from elsewhere on the site, that would fix it */
  own?: { text: string; path: string; from: 'description' | 'page' }[]
  /** where those words are on the picture of the page */
  marks?: Marks
  prompt_agent: string
  prompt_builder: string
  hidden?: 'ignored' | 'cant_change' | 'wrong'
  first_seen?: string
  marked_at?: string
  marked_by?: string
  reopened_at?: string
}

/** places on the picture of a page, in percent. tall: its height for a width of 1 */
export type Marks = { path: string; tall: number; boxes: { t: string; x: number; y: number; w: number; h: number }[] }

export type Check = { id: string; title: string; stage: StageId; status: 'pass' | 'fail' | 'unknown' | 'info'; value: string; source: Source }

export type BotView = {
  path: string
  words: number
  ai_words?: number
  empty: boolean
  page: { words: number; text: string; title: string; description: string; h1: string[] | null; og: Record<string, string> | null; noindex?: string } | null
  chain?: { url: string; status: number }[]
  shot: boolean
  /** its sharing picture, measured by the check */
  image?: { ok: boolean; bytes: number; width?: number; height?: number }
  different?: boolean
  google?: string
  crawled?: string
  main?: string
}

export type Access = { name: string; label: string; operator: string; purpose: string; status: 'allowed' | 'blocked_robots' | 'blocked_host' | 'probably_blocked' | 'unknown'; why: string; line?: number; text?: string; cloudflare?: boolean; pay_per_crawl?: boolean; /** the host refused our test with this name */ away?: boolean; last_seen?: string }

/** one part of the site, in a word */
export type Area = { id: 'reach' | 'first' | 'finish' | 'act' | 'proof' | 'find' | 'speed' | 'outside' | 'ai'; status: 'good' | 'work' | 'broken' | 'unmeasured'; top?: string; n: number; small: number }
/** a page as we read it. l: 1 to 6 a heading, 7 a link or button, 8 only a screen reader hears it */
export type PageRead = { path: string; title: string; status?: number; words: number; lines: { t: string; l?: number }[]; cut?: boolean }

/** what a site is there to do, and what stands in its way (internal/diagnosis/goal.go) */
export type Goal = {
  kind: string
  sure: boolean
  /** the owner said so */
  chosen?: boolean
  /** its job in their own words */
  wants?: string
  because: string[]
  kinds: { id: string; name: string; job: string; ask: string; words?: string[] }[]
  asks?: Record<string, { q: string; answer: 'yes' | 'no' | 'unsure' }[]>
  first: { id: 'what' | 'who' | 'next'; answer: 'yes' | 'title' | 'no' | 'unsure'; quote?: string; /** a line of theirs, from elsewhere, that does say it */ own?: { text: string; path: string; from: 'description' | 'page' } }[]
  opening?: string
  read: number
  found: Issue[]
  flaws: Record<string, number[]>
  tabs?: string[]
}

export type Mentions = { n: number; more?: boolean; top: { title: string; url: string; note?: string }[] }
/** what open sources say about the domain */
export type WebFacts = { since?: string; last?: string; domain?: string; ends?: string; /** its place among all sites, by how many lead to it */ rank?: number; years?: { year: number; seen: number; changed: number }[]; talk?: Mentions; code?: Mentions; wiki?: Mentions; asked: string[]; at: string }
/** a public check asked again: what changed */
export type Since = { at: string; fixed: { id: string; title: string }[]; new: { id: string; title: string }[]; same: number }
export type Walk = { read: number; known: number; found: { id: string; pages: string[]; n: number }[] }
export type Peer = { host: string; state: 'ok' | 'refused' | 'unread'; opening?: string; has: Record<string, boolean>; at: string }
export type Compared = { you: Peer; peers: Peer[]; rows: string[]; gaps: { id: string; n: number; of: number }[] }

/** one thing only real visitors can show: two counts, A of B or A beside B */
export type Insight = { id: string; title: string; text: string; shape: 'of' | 'beside'; a: number; b: number; a_name: string; b_name: string; unit?: 's' | '%'; page?: string; go?: string; go_to?: string; replays?: string[]; issue?: string }

export type Report = {
  insights?: Insight[]
  /** pages the site lists, when far more than we read */
  known?: number
  /** the address given, when it sends people to another site */
  moved?: string
  goal?: Goal
  /** by kind of site; '' is true of any */
  areas?: Record<string, Area[]>
  read?: PageRead[]
  /** adult or gambling: the technical side only, and nothing to share */
  quiet?: boolean
  /** searches and links, a week at a time */
  weeks?: Weeks
  web?: WebFacts
  since?: Since
  walk?: Walk
  compared?: Compared
  ran_at: string
  /** what a public check did */
  saw?: { address: string; pages: number; crawlers: number; listed: number; seconds: number }
  rules_version: string
  site: string
  platform?: string
  platform_name?: string
  age_days: number
  new_site: boolean
  installed: boolean
  script?: 'here' | 'elsewhere'
  google_state: 'none' | 'pick_site' | 'wrong_site' | 'reconnect' | 'ok' | 'stale' | 'waiting'
  google_at?: string
  verdict: Verdict
  stages: Stage[]
  issues: Issue[]
  possible: Issue[]
  tracker?: { id: string; title: string; state: 'done' | 'now' | 'waiting'; text: string }[]
  bots: BotView[] | null
  access: Access[] | null
  crawlers_connected: boolean
  channels: { name: string; visits: number; converted: number }[] | null
  visits: number
  ai_visits: number
  deep_direct: number
  outcome: string
  checks: Check[]
  notes: string[] | null
  /** day by day, and what happened on the way */
  traffic?: { source: Source; unit: string; days: { d: string; n: number }[]; marks: { kind: 'google' | 'outage' | 'site' | 'fixed'; at: string; end?: string; text: string; url?: string }[] }
  fall?: { kind: string; since: string; was: number; now: number; percent: number; source: Source; who?: string; confidence: Sure | ''; maybe?: string[] }
}

export type Outcome = {
  metric: 'search' | 'ai' | 'shared' | 'stayed'
  share: boolean
  was: number
  now: number
  low: number
  high: number
  rest_was?: number
  rest_now?: number
  alone?: boolean
  visits: number
  weeks: number
  phones?: boolean
  compared: string
  update?: string
  worse?: string[]
}

/** one fix, from the day it was gone to what it did */
export type Proof = {
  id: string
  title: string
  stage: StageId
  state: 'proving' | 'proven' | 'changed' | 'worse' | 'mixed' | 'no_change' | 'too_few' | 'done' | 'removed'
  fixed_at: string
  marked_by?: 'person' | 'agent'
  pages: string[]
  steps: { id: 'fixed' | 'google' | 'visitors' | 'outcome'; title: string; state: 'done' | 'now' | 'waiting' | 'skipped'; text: string; at?: string; n?: number; of?: number }[]
  outcome?: Outcome
  with?: string[]
  text: string
}

export type Answer = {
  state: 'ok' | 'checking' | 'no_site' | 'app'
  site: string
  report: Report | null
  running: { started_at: string; steps: string[] | null } | null
  failed_at?: string
  checks_left: number
  fixed: { id: string; title: string; fixed_at: string }[]
  proofs: Proof[]
  changes: { key: string; title: string; at: string; intended: boolean }[]
  sample: boolean
  lab: boolean
  /** problems this server's AI can write a draft for */
  drafts?: string[]
  /** what the owner told us: what the site is, and who to lay it beside */
  kind: string
  goal?: string
  peers: string[]
}

/** where a page's phone screenshot is: a project's own, or a public check's (its address, as text) */
export type From = number | string
export const shotUrl = (from: From, path: string) => `${typeof from === 'number' ? `/api/projects/${from}/diagnosis` : from}/shot?path=${encodeURIComponent(path)}`

export const host = (site: string) => site.replace(/^https?:\/\//, '').replace(/\/$/, '')
export const day = (iso: string) => new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'long' }).format(new Date(iso))

/** a small thing never stands among the ones that matter */
export const small = (i: Issue) => i.severity === 1 && !i.blocking

/** the report, for a site of this kind: what keeps people out, then what stops its job, then the rest */
export function seenAs(rep: Report, kind: string): Report {
  const g = rep.goal
  if (!g) return rep
  const flaws = (g.flaws[kind] ?? []).map((n) => g.found[n])
  const sure = flaws.filter((i) => i.confidence !== 'low')
  const read = g.sure ? g.kind : ''
  const cause = rep.issues.find((i) => i.id === rep.verdict.cause)
  // a homepage that keeps people out leads, whatever the site is for; a small thing never does
  const lead = cause && (cause.blocking || cause.id[0] === 'A') && !small(cause) ? cause : undefined
  const rest = rep.issues.filter((i) => i !== lead)
  const issues = [...(lead ? [lead] : []), ...sure.filter((i) => !small(i)), ...rest.filter((i) => !small(i)), ...sure.filter(small), ...rest.filter(small)]
  const out = { ...rep, issues, possible: [...flaws.filter((i) => i.confidence === 'low'), ...rep.possible] }
  if (lead || kind === read) return out
  const top = issues.find((i) => !small(i))
  return {
    ...out,
    verdict: top
      ? { ...rep.verdict, state: 'problem', title: top.title, text: top.text, cause: top.id, stage: top.stage, confidence: top.confidence, evidence: top.evidence, next: { label: 'How to fix it', kind: 'fix', issue: top.id } }
      : { state: 'healthy', title: "Nothing stands in a visitor's way", text: "That is what we can see from outside. What people do once they arrive, only your own visits can show.", evidence: null, next: rep.script ? undefined : { label: 'See my real visitors', kind: 'install' } },
  }
}

export type Tally = { shown: number; clicks: number; place?: number }
export type Weeks = {
  name: string
  names: { week: string; own: Tally; rest: Tally; top: (Tally & { q: string; was?: number })[] }[] | null
  links: { week: string; sites: Record<string, number> }[] | null
  new: { host: string; visits: number; week: string }[] | null
}
