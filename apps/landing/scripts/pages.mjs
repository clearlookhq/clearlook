// Every public page on clearlook.dev, with what search results and link previews show for it.
// One list for the meta tags (vite.config.ts), the sitemap and the preview images (scripts/og.mjs).
// Titles stay under 60 characters and descriptions under 160, so Google shows them whole.

// the rivals on /compare (src/compare-data.ts RIVALS), by slug and name
const RIVALS = [
  ['databuddy', 'Databuddy'],
  ['plausible', 'Plausible'],
  ['posthog', 'PostHog'],
  ['google-analytics', 'Google Analytics'],
  ['umami', 'Umami'],
]

const LEGAL = [
  ['terms', 'Terms of service', 'The terms for using Clearlook: what the service is, what you may do with it, and what we promise.'],
  ['privacy', 'Privacy notice', 'What Clearlook collects about you and your visitors, why, where it is kept, for how long, and your rights.'],
  ['dpa', 'Data processing agreement', 'How Clearlook processes personal data for you, the safeguards it uses, and how to get a signed copy.'],
  ['subprocessors', 'Sub-processors', 'The providers that help run Clearlook, what each one does, and where it keeps data.'],
  ['acceptable-use', 'Acceptable use', 'What you may and may not use Clearlook for, and what happens if a site breaks these rules.'],
]

export const SITE = 'https://clearlook.dev'

// The Firebase Dynamic Links pages and their docs stay unpublished until the whole Deep Links PRD
// is built: a build leaves them out unless VITE_SHOW_LINK_PAGES=1 (the dev server always has them).
export const SHOW_LINK_PAGES = process.env.VITE_SHOW_LINK_PAGES === '1'
export const HELD_DOCS = (u) => !SHOW_LINK_PAGES && /docs\.clearlook\.dev\/(deep-links|app-links\/)/.test(u)

/** preview images for pages outside this site (the docs) */
export const EXTRA_OG = [{ og: 'docs', ogTitle: 'Clearlook docs' }]

/** path: the address; file: the built page it uses; og: its preview image */
const ALL_PAGES = [
  {
    path: '/',
    file: 'index.html',
    title: 'Clearlook: see your website and app clearly',
    description: 'Visitors, errors, revenue and uptime for your website and mobile app, in one free, open source tool. No cookies, and your data on your terms.',
    og: 'home',
    ogTitle: 'See your website and app clearly',
    priority: 1,
  },
  {
    path: '/pricing',
    file: 'pricing.html',
    title: 'Pricing · Clearlook',
    description: 'Clearlook is free. Every limit and what happens at it is written down, web analytics on your own Cloudflare is unlimited, and self-hosting is free.',
    og: 'pricing',
    ogTitle: 'Free, with every limit written down',
    priority: 0.9,
  },
  {
    path: '/check',
    file: 'check.html',
    title: 'Free website check · Clearlook',
    description: 'See what stops people finding your website: what Google and ChatGPT can read, who your host turns away, and how your links look. No account.',
    og: 'check',
    ogTitle: 'Can people find your website?',
    priority: 0.9,
  },
  {
    path: '/compare',
    file: 'compare.html',
    title: 'Compare · Clearlook',
    description: 'How Clearlook compares with Databuddy, Plausible, PostHog, Google Analytics and Umami: dated, sourced, and honest about when they are the better pick.',
    og: 'compare',
    ogTitle: 'Clearlook compared, honestly',
    priority: 0.8,
  },
  ...RIVALS.flatMap(([slug, name]) => [
    {
      path: `/compare/${slug}`,
      file: 'compare.html',
      title: `Clearlook vs ${name} · Clearlook`,
      description: `Clearlook and ${name} side by side: features, privacy, limits and price, checked and dated, with when ${name} is the better pick.`,
      og: `compare-${slug}`,
      ogTitle: `Clearlook vs ${name}`,
      priority: 0.7,
    },
    {
      path: `/switch/${slug}`,
      file: 'compare.html',
      title: `Switch from ${name} · Clearlook`,
      description: `Moving from ${name} to Clearlook: what carries over, how to bring your history, and what changes for your visitors.`,
      og: `switch-${slug}`,
      ogTitle: `Switch from ${name}`,
      priority: 0.6,
    },
  ]),
  // Firebase Dynamic Links (Deep Links PRD DL-19): one page file, three addresses (src/links.tsx)
  {
    path: '/firebase-dynamic-links-shutdown',
    held: true,
    file: 'links.html',
    title: 'Firebase Dynamic Links shutdown status · Clearlook',
    description: 'Firebase Dynamic Links shuts down on 11 January 2027. What stops working, part by part, what can be saved, and the date as Google states it.',
    og: 'fdl-shutdown',
    ogTitle: 'Firebase Dynamic Links shuts down 11 January',
    priority: 0.8,
  },
  {
    path: '/switch/firebase-dynamic-links',
    held: true,
    file: 'links.html',
    title: 'Switch from Firebase Dynamic Links · Clearlook',
    description: 'Keep your app links working after Firebase: the same method names, the same REST body, and your Google export imported in one go. Free and open source.',
    og: 'switch-fdl',
    ogTitle: 'Switch from Firebase Dynamic Links',
    priority: 0.8,
  },
  {
    path: '/link-doctor',
    held: true,
    file: 'links.html',
    title: 'Free link doctor: why didn’t my link open the app? · Clearlook',
    description: 'Paste an app link and say what happened. We replay the tap, check the files phones read and the app’s setup, and give the cause and the fix. Free.',
    og: 'link-doctor',
    ogTitle: 'Why didn’t my link open the app?',
    priority: 0.8,
  },
  {
    path: '/compare/deep-links',
    held: true,
    file: 'links.html',
    title: 'Firebase Dynamic Links alternatives compared · Clearlook',
    description: 'What Branch, AppsFlyer, ChottuLink, Linkrunner, Smler, Dub and others charge for app links after Firebase, from their own pages, dated.',
    og: 'compare-deep-links',
    ogTitle: 'What app links cost after Firebase',
    priority: 0.7,
  },
  {
    path: '/self-host',
    file: 'selfhost.html',
    title: 'Self-host Clearlook',
    description: 'Run all of Clearlook as one program on a server you own. One command installs it, with HTTPS, or run the public container image.',
    og: 'selfhost',
    ogTitle: 'Run all of Clearlook on your own server',
    priority: 0.7,
  },
  {
    path: '/security',
    file: 'security.html',
    title: 'Security · Clearlook',
    description: 'How to report a security problem in Clearlook, and how we protect your data.',
    og: 'security',
    ogTitle: 'How we keep your data safe',
    priority: 0.5,
  },
  {
    path: '/about',
    file: 'about.html',
    title: 'About · Clearlook',
    description: 'Who builds Clearlook: John Orevba, its founder, designs and builds the product, the apps, the SDKs and the servers.',
    og: 'home',
    ogTitle: 'See your website and app clearly',
    priority: 0.6,
    // who runs the company, for search engines and anyone checking
    ld: [
      {
        '@context': 'https://schema.org',
        '@type': 'AboutPage',
        url: SITE + '/about',
        mainEntity: {
          '@type': 'Organization',
          name: 'Clearlook',
          url: SITE,
          logo: SITE + '/icons/icon-512.png',
          email: 'hello@clearlook.dev',
          founder: {
            '@type': 'Person',
            name: 'Orevba John Tony',
            jobTitle: 'Founder',
            image: SITE + '/team/john-orevba.jpg',
            sameAs: ['https://www.linkedin.com/in/john-orevba-36a6b4199/', 'https://x.com/orevbajohn_'],
          },
        },
      },
    ],
  },
  {
    path: '/trust',
    file: 'trust.html',
    title: 'Trust · Clearlook',
    description: 'Where Clearlook keeps your data, what it collects and what it never does, how long it keeps it, and how to delete it.',
    og: 'trust',
    ogTitle: 'Where your data lives, and why',
    priority: 0.5,
  },
  { path: '/privacy', file: 'legal.html', title: 'Privacy notice · Clearlook', description: LEGAL[1][2], og: 'legal', ogTitle: 'Terms, privacy and data processing', priority: 0.4 },
  { path: '/terms', file: 'legal.html', title: 'Terms of service · Clearlook', description: LEGAL[0][2], og: 'legal', ogTitle: 'Terms, privacy and data processing', priority: 0.3 },
  ...LEGAL.map(([id, name, d]) => ({ path: `/legal/${id}`, file: 'legal.html', title: `${name} · Clearlook`, description: d, og: 'legal', ogTitle: 'Terms, privacy and data processing', priority: 0.3 })),
]

/** path: the address; file: the built page it uses; og: its preview image (held pages left out) */
export const PAGES = ALL_PAGES.filter((p) => SHOW_LINK_PAGES || !p.held)
