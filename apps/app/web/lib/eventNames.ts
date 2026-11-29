/* Event names in plain words. The SDK sends built-in events with a "$"
 * prefix ($pageview, $identify, …); people should read "Page view".
 * Custom events keep the name the site sent. Keep the raw name in a
 * tooltip or a mono hint where a developer needs it. */

const BUILT_IN: Record<string, string> = {
  $pageview: 'Page view',
  $pageleave: 'Page leave',
  $identify: 'Identified',
  $autocapture: 'Autocapture',
  $groupidentify: 'Company updated',
  $screen: 'Screen view',
  $set: 'Person updated',
  $create_alias: 'Alias made',
  $exception: 'Error',
  $rageclick: 'Rage click',
  $web_vitals: 'Web vitals',
  $feature_flag_called: 'Feature flag checked',
  $survey_shown: 'Survey shown',
  $survey_sent: 'Survey answered',
  $survey_dismissed: 'Survey dismissed',
  $outbound_click: 'Outbound link click',
  $file_download: 'File download',
  $form_submit: 'Form sent',
}

/** "$pageview" → "Page view"; other "$" events lose the prefix and read as words; custom names stay. */
export function eventLabel(name: string): string {
  if (!name) return ''
  const known = BUILT_IN[name]
  if (known) return known
  if (name.startsWith('$')) {
    const words = name.slice(1).replace(/[_-]+/g, ' ').trim()
    return words ? words[0].toUpperCase() + words.slice(1) : name
  }
  return name
}

/** true for the built-in "$" events, whose raw name is worth showing as a hint */
export const isBuiltIn = (name: string) => name.startsWith('$')

/** options for an event picker: plain label, the raw name as a hint for built-in ones */
export function eventOptions(rows: { event: string; total?: number }[]) {
  return rows.map((r) => ({ id: r.event, label: eventLabel(r.event), hint: isBuiltIn(r.event) ? r.event : undefined }))
}

const DID: Record<string, string> = {
  $pageview: 'viewed a page',
  $pageleave: 'left a page',
  $identify: 'were identified',
  $autocapture: 'clicked or typed on the site',
  $groupidentify: 'updated a company',
  $screen: 'viewed a screen',
}

/** what people did, for a sentence: "2,868 people viewed a page" */
export function eventDid(name: string): string {
  return DID[name] ?? `did ${eventLabel(name)}`
}

/** a sign-up-like event: the usual start of retention and the end of a funnel */
export const SIGNUP_LIKE = /sign.?up|signed_up|register/i

/** sensible first picks from the project's real events (sorted most used first) */
export function defaultEvents(rows: { event: string; total?: number }[]) {
  const names = [...rows].sort((a, b) => Number(b.total ?? 0) - Number(a.total ?? 0)).map((r) => r.event)
  const signup = names.find((n) => SIGNUP_LIKE.test(n))
  const pageview = names.includes('$pageview') ? '$pageview' : undefined
  return { pageview, signup }
}
