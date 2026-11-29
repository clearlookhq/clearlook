/* Compare and switch pages (Databuddy PRD GR-2): one honest page per competitor, every fact about
 * them read from their own pages on CHECKED and linked below it. Re-check monthly: open each source,
 * change what moved, bump CHECKED. Our own column comes from the pricing page; keep them in step.
 * "Pick them instead if" is meant: when they are the better fit, the page says so. */

export const CHECKED = '29 November 2026'

export type Mark = 'yes' | 'no' | 'part'
export type Feature = { mark: Mark; note?: string }

export const FEATURES = [
  ['web', 'Web analytics dashboard'],
  ['events', 'Custom events'],
  ['funnels', 'Funnels'],
  ['retention', 'Retention'],
  ['replay', 'Session replay'],
  ['flags', 'Feature flags'],
  ['experiments', 'A/B experiments'],
  ['errors', 'Error tracking'],
  ['uptime', 'Uptime checks and status pages'],
  ['revenue', 'Revenue by traffic source'],
  ['ai', 'AI assistant built in'],
  ['mcp', 'Ask from your own AI app (MCP)'],
  ['export', 'Export and API'],
] as const
export type FeatureId = (typeof FEATURES)[number][0]

export type Facts = {
  start: string // what it costs to begin
  over: string // what happens past a limit
  kept: string // how long data is kept
  selfHost: string
  cookies: string
  where: string
  features: Record<FeatureId, Feature>
}

export const CLEARLOOK: Facts = {
  start: 'Free on our server: 100,000 product events a month per site, up to 3 sites. Web analytics on your own Cloudflare has no cap. No paid plan.',
  over: 'At 100% a feature keeps daily totals for 7 days, then pauses for that site until the 1st. Nothing is billed and nothing collected is deleted.',
  kept: 'Full detail 30 days, daily totals 13 months; forever in your own copy (Drive, R2, S3 or B2).',
  selfHost: 'Yes, AGPL. One program, no limits, every feature. One line or one click on Railway, Render and others.',
  cookies: 'The script sets none and keeps no ids across days. Identifying signed-in people needs consent.',
  where: 'Our server: Google Cloud, Iowa (US). Your own Cloudflare or your own server: wherever you choose.',
  features: {
    web: { mark: 'yes' },
    events: { mark: 'yes' },
    funnels: { mark: 'yes' },
    retention: { mark: 'yes' },
    replay: { mark: 'yes', note: '1,000 a month per site' },
    flags: { mark: 'yes', note: 'unlimited' },
    experiments: { mark: 'yes', note: '10 running per site' },
    errors: { mark: 'yes', note: '10,000 a month per site' },
    uptime: { mark: 'yes' },
    revenue: { mark: 'yes', note: 'Paystack, Stripe and four more' },
    ai: { mark: 'no', note: 'you ask in your own AI app instead' },
    mcp: { mark: 'yes', note: 'reads, and changes with your yes' },
    export: { mark: 'yes', note: 'API, CSV and a full copy in your storage' },
  },
}

export type Rival = {
  slug: string
  name: string
  short: string // one line: what they are
  facts: Facts
  insteadIf: string[] // when they are the better pick
  clearlookIf: string[] // when we are
  switching: { keepCode?: string; history: string; notCarried: string[] }
  sources: { url: string; what: string }[]
}

export const RIVALS: Rival[] = [
  {
    slug: 'databuddy',
    name: 'Databuddy',
    short: 'Hosted, cookieless analytics with errors, uptime, flags and an AI analyst.',
    facts: {
      start: 'Free: 10,000 events a month, one funnel, two goals, three flags. Paid from $9.99 a month for 30,000 events.',
      over: 'Free pauses collection past 10,000 events. Paid plans charge from $0.035 per 1,000 extra events unless you set a hard billing limit.',
      kept: 'Most data kept for as long as the account is active, per its data policy; no period on the pricing page.',
      selfHost: 'No. Its FAQ says it runs as a hosted service only.',
      cookies: 'No analytics cookies; a visitor id in localStorage. Its own guide says a banner is "possibly" needed.',
      where: 'Hetzner, ClickHouse and PlanetScale named in its data policy; no region stated.',
      features: {
        web: { mark: 'yes' },
        events: { mark: 'yes' },
        funnels: { mark: 'yes', note: 'one on Free' },
        retention: { mark: 'no', note: 'not found on its pages' },
        replay: { mark: 'part', note: 'Business and Scale plans' },
        flags: { mark: 'yes', note: 'three on Free' },
        experiments: { mark: 'no', note: 'not found on its pages' },
        errors: { mark: 'yes', note: 'from Hobby' },
        uptime: { mark: 'yes' },
        revenue: { mark: 'part', note: 'alpha, per its docs' },
        ai: { mark: 'yes', note: 'built in, with credits' },
        mcp: { mark: 'yes' },
        export: { mark: 'part', note: 'API; bulk export not stated' },
      },
    },
    insteadIf: [
      'You want an AI analyst built in, with scheduled investigations sent to Slack.',
      'You want hosted analytics, errors, uptime and flags under one bill, with a hard billing cap.',
      'Your AI app should set up goals, flags and links for you through MCP, with approval.',
    ],
    clearlookIf: [
      'You want to run it yourself, or keep web analytics in your own Cloudflare.',
      'You want revenue by source from Paystack or Stripe today, not in alpha.',
      'You want retention and experiments, and no bill at all.',
    ],
    switching: {
      history: 'There is no Databuddy importer yet, and Databuddy does not state a bulk export. Run both side by side so your new numbers build up, then remove Databuddy.',
      notCarried: ['Past data, unless you can export it as CSV', 'Databunny chat history and credits'],
    },
    sources: [
      { url: 'https://www.databuddy.cc/pricing', what: 'plans, prices, overage, self-host answer' },
      { url: 'https://www.databuddy.cc/', what: 'feature list, Free plan, billing limit' },
      { url: 'https://www.databuddy.cc/docs', what: 'revenue analytics in alpha' },
      { url: 'https://www.databuddy.cc/docs/privacy/cookieless-analytics-guide', what: 'localStorage id, banner guidance' },
      { url: 'https://www.databuddy.cc/data-policy', what: 'retention, providers' },
      { url: 'https://www.databuddy.cc/uptime', what: 'uptime and status pages' },
      { url: 'https://www.databuddy.cc/mcp', what: 'MCP server' },
    ],
  },
  {
    slug: 'plausible',
    name: 'Plausible',
    short: 'Simple, cookieless web analytics, hosted in the EU.',
    facts: {
      start: 'No free cloud plan; a 30 day trial. From $9 a month for 10,000 pageviews and one site. Free to self-host.',
      over: 'Never charged extra. Two months in a row over the limit brings an upgrade request; a week later dashboards lock, while stats keep being collected.',
      kept: '"No retention limit" on paid plans.',
      selfHost: 'Yes, Community Edition (AGPLv3), without funnels, user journeys, revenue goals, SSO and the Sites API.',
      cookies: 'No cookies and no persistent ids; it says no cookie banner is needed for analytics.',
      where: 'The EU only, on servers of European companies.',
      features: {
        web: { mark: 'yes' },
        events: { mark: 'yes' },
        funnels: { mark: 'yes', note: 'Business plan' },
        retention: { mark: 'no' },
        replay: { mark: 'no' },
        flags: { mark: 'no' },
        experiments: { mark: 'no' },
        errors: { mark: 'no' },
        uptime: { mark: 'no' },
        revenue: { mark: 'part', note: 'revenue goals by source; no Stripe link' },
        ai: { mark: 'no' },
        mcp: { mark: 'yes', note: 'read only' },
        export: { mark: 'yes', note: 'CSV, Stats API on Business' },
      },
    },
    insteadIf: [
      'Your data must stay in the EU on our hosted service.',
      'You only want one simple page of web analytics, and nothing else.',
      'You want a small, bootstrapped team that never charges you for a spike.',
    ],
    clearlookIf: [
      'You also want funnels, replays, errors, uptime, flags or experiments, free.',
      'You want revenue tied to the source that brought each paying customer, from Stripe or Paystack.',
      'You want a free hosted plan, or a self-hosted copy with every feature.',
    ],
    switching: {
      keepCode: 'Keep Plausible’s script or npm tracker and change only where it sends: data-api="https://app.clearlook.dev/api/event". Pageviews, custom events, properties and revenue all come in.',
      history: 'Export your stats from Plausible (Site settings, Imports and exports, a ZIP of CSV files) and import the ZIP in Clearlook. Each day comes in as daily totals.',
      notCarried: ['Raw visits from before the switch (Plausible exports daily totals)', 'Shared links and email reports: set them up again'],
    },
    sources: [
      { url: 'https://plausible.io/', what: 'plans, prices, features, EU, trial' },
      { url: 'https://plausible.io/docs/subscription-plans', what: 'over the limit, yearly billing' },
      { url: 'https://plausible.io/self-hosted-web-analytics', what: 'Community Edition licence and gaps' },
      { url: 'https://plausible.io/docs/export-stats', what: 'export formats' },
      { url: 'https://plausible.io/data-policy', what: 'cookies, EU processing' },
      { url: 'https://plausible.io/docs/mcp', what: 'MCP server' },
      { url: 'https://plausible.io/docs/ecommerce-revenue-tracking', what: 'revenue goals' },
    ],
  },
  {
    slug: 'posthog',
    name: 'PostHog',
    short: 'A large product suite: analytics, replay, flags, experiments, errors, surveys and a warehouse.',
    facts: {
      start: 'Free: 1M events, 5,000 recordings, 1M flag requests a month, one project. Then pay per use, from $0.00005 an event.',
      over: 'Free plan: extra events are dropped. Pay as you go: billed per unit, with a per product billing limit if you set one.',
      kept: 'Events 1 year free, 2 years paid, up to 7 years with add ons. Recordings 1 month free, 90 days paid.',
      selfHost: 'A hobby deploy under MIT, officially unsupported, free features only, sized for about 4 CPUs and 16 GB of memory.',
      cookies: 'A cookie or localStorage id by default; a cookieless mode is available. It says you may need consent.',
      where: 'US or EU (Frankfurt) cloud, your pick.',
      features: {
        web: { mark: 'yes' },
        events: { mark: 'yes' },
        funnels: { mark: 'yes' },
        retention: { mark: 'yes' },
        replay: { mark: 'yes' },
        flags: { mark: 'yes' },
        experiments: { mark: 'yes' },
        errors: { mark: 'yes' },
        uptime: { mark: 'no', note: 'not offered' },
        revenue: { mark: 'part', note: 'beta; by source through SQL' },
        ai: { mark: 'yes', note: 'built in, with credits' },
        mcp: { mark: 'yes' },
        export: { mark: 'yes', note: 'batch exports to warehouses' },
      },
    },
    insteadIf: [
      'You need surveys, a data warehouse or very deep product analytics at large scale.',
      'You want an EU cloud region and a big free tier that renews every month.',
      'Your team already knows PostHog and builds on its SQL.',
    ],
    clearlookIf: [
      'You want uptime checks and status pages next to your analytics.',
      'You want revenue by source out of the box, not through SQL.',
      'You want to self-host every feature on a small server, with support for it.',
    ],
    switching: {
      keepCode: 'Keep posthog-js and point it here: posthog.init(’pk_live_…’, { api_host: ’https://app.clearlook.dev’ }). capture, identify, group and pageviews keep working.',
      history: 'Export your events from PostHog as CSV or JSON and import the file in Clearlook. Events, properties and people come in.',
      notCarried: ['Surveys and notebooks', 'Recordings made before the switch', 'Dashboards: rebuild the few you use'],
    },
    sources: [
      { url: 'https://posthog.com/pricing', what: 'free tier, retention, billing limits, regions' },
      { url: 'https://posthog.com/docs/billing/what-you-pay-for-per-event.md', what: 'per event prices' },
      { url: 'https://posthog.com/docs/self-host', what: 'self-host licence and support' },
      { url: 'https://posthog.com/docs/privacy/data-collection', what: 'cookies and consent' },
      { url: 'https://posthog.com/docs/model-context-protocol', what: 'MCP server' },
      { url: 'https://posthog.com/docs/revenue-analytics/start-here.md', what: 'revenue analytics in beta' },
      { url: 'https://posthog.com/llms.txt', what: 'export destinations; uptime only through UptimeRobot' },
    ],
  },
  {
    slug: 'google-analytics',
    name: 'Google Analytics',
    short: 'Google’s free web analytics, tied into Google Ads and BigQuery.',
    facts: {
      start: 'Free (GA4 standard). Analytics 360 has no published price.',
      over: 'Reports and explorations are sampled past 10M events per query. BigQuery export is capped at 1M events a day on standard.',
      kept: 'Event level data 2 or 14 months on standard; up to 50 months on 360. Standard reports are not affected.',
      selfHost: 'No.',
      cookies: 'Sets _ga cookies for 2 years by default; you need your own consent banner.',
      where: 'Google’s own servers; no region choice stated.',
      features: {
        web: { mark: 'yes' },
        events: { mark: 'yes' },
        funnels: { mark: 'yes' },
        retention: { mark: 'yes' },
        replay: { mark: 'no' },
        flags: { mark: 'no' },
        experiments: { mark: 'no' },
        errors: { mark: 'no' },
        uptime: { mark: 'no' },
        revenue: { mark: 'part', note: 'ecommerce reports; no Stripe link' },
        ai: { mark: 'part', note: 'Ask Advisor, beta' },
        mcp: { mark: 'yes', note: 'local, read only' },
        export: { mark: 'yes', note: 'BigQuery, Data API' },
      },
    },
    insteadIf: [
      'You run Google Ads and want conversions to flow back into bidding.',
      'You need raw events in BigQuery at large scale.',
      'Your marketing team already works in GA every day.',
    ],
    clearlookIf: [
      'You want no cookie banner for analytics, and no sampling.',
      'You want replays, errors, uptime, flags and revenue by source in the same place.',
      'You want to own the data: in your Cloudflare, your storage or your own server.',
    ],
    switching: {
      history: 'In Google Analytics, open each report you want to keep (traffic, pages, sources, countries, devices) and download it as CSV. Import the files in Clearlook; each day comes in as daily totals. No Google setup is needed.',
      notCarried: ['Raw events (GA exports reports, not events)', 'Google Ads links: keep GA alongside if you bid on conversions'],
    },
    sources: [
      { url: 'https://marketingplatform.google.com/about/analytics/', what: 'free of charge; 360 price not listed' },
      { url: 'https://support.google.com/analytics/answer/11202874', what: 'standard and 360 limits' },
      { url: 'https://support.google.com/analytics/answer/7667196', what: 'data retention' },
      { url: 'https://support.google.com/analytics/answer/13331292', what: 'sampling at 10M events' },
      { url: 'https://support.google.com/analytics/answer/11397207', what: '_ga cookies' },
      { url: 'https://support.google.com/analytics/answer/9358801', what: 'BigQuery export limits' },
      { url: 'https://support.google.com/analytics/answer/16675569', what: 'Ask Advisor' },
      { url: 'https://developers.google.com/analytics/devguides/MCP', what: 'MCP server' },
    ],
  },
  {
    slug: 'umami',
    name: 'Umami',
    short: 'Open source, cookieless analytics with funnels, retention and journeys.',
    facts: {
      start: 'Free cloud plan: 100,000 events a month, one site, 6 months of data. Paid from $20 a month for 1M events.',
      over: 'Collection is not interrupted; extra events are billed on paid plans. Its pricing page is unclear about the free plan.',
      kept: 'Cloud: 6 months free, 2 years Pro, 5 years Business. Self-hosted: until you delete it.',
      selfHost: 'Yes, MIT, on Node and PostgreSQL.',
      cookies: 'The tracker sets no cookies.',
      where: 'Cloud servers in the US and the EU.',
      features: {
        web: { mark: 'yes' },
        events: { mark: 'yes' },
        funnels: { mark: 'yes' },
        retention: { mark: 'yes' },
        replay: { mark: 'part', note: 'Business plan' },
        flags: { mark: 'no' },
        experiments: { mark: 'no' },
        errors: { mark: 'no' },
        uptime: { mark: 'no' },
        revenue: { mark: 'part', note: 'from your own events' },
        ai: { mark: 'no', note: 'through MCP only' },
        mcp: { mark: 'yes', note: 'read only' },
        export: { mark: 'yes', note: 'API from Pro' },
      },
    },
    insteadIf: [
      'You want an MIT licence and to self-host on PostgreSQL you already run.',
      'You want an EU cloud region on a hosted plan.',
      'You only need web analytics with journeys, and nothing else.',
    ],
    clearlookIf: [
      'You also want errors, uptime and status pages, flags and experiments.',
      'You want revenue tied to the source that brought each paying customer.',
      'You want replays without moving to a $200 a month plan.',
    ],
    switching: {
      history: 'There is no Umami importer yet. Run both side by side so your new numbers build up; self-hosters keep the old data in their own PostgreSQL.',
      notCarried: ['Past data, for now', 'Shared dashboards: set them up again'],
    },
    sources: [
      { url: 'https://umami.is/pricing', what: 'plans, prices, limits, retention, regions' },
      { url: 'https://umami.is/', what: 'no cookies, MIT, features' },
      { url: 'https://github.com/umami-software/umami', what: 'licence and requirements' },
      { url: 'https://docs.umami.is/docs/faq', what: 'cookies, self-hosted retention' },
      { url: 'https://docs.umami.is/docs/mcp', what: 'MCP server' },
      { url: 'https://docs.umami.is/docs/revenue', what: 'revenue from events' },
    ],
  },
]
