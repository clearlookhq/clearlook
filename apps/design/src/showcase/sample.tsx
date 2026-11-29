import { BarChart3, Gauge, Globe, Settings, Smile } from 'lucide-react'

/** Sample data for the showcase. Not real people or companies. */

export const faces = [1, 2, 3, 4, 5].map((i) => `/faces/${i}.jpg`)

export const slackIcon = (
  <svg viewBox="0 0 16 16" className="size-4" aria-hidden>
    <rect x="1" y="5.2" width="6" height="2.6" rx="1.3" fill="#36C5F0" />
    <rect x="5.2" y="1" width="2.6" height="2.6" rx="1.3" fill="#36C5F0" />
    <rect x="8.2" y="1" width="2.6" height="6" rx="1.3" fill="#2EB67D" />
    <rect x="12.4" y="5.2" width="2.6" height="2.6" rx="1.3" fill="#2EB67D" />
    <rect x="9" y="8.2" width="6" height="2.6" rx="1.3" fill="#ECB22E" />
    <rect x="8.2" y="12.4" width="2.6" height="2.6" rx="1.3" fill="#ECB22E" />
    <rect x="5.2" y="9" width="2.6" height="6" rx="1.3" fill="#E01E5A" />
    <rect x="1" y="8.2" width="2.6" height="2.6" rx="1.3" fill="#E01E5A" />
  </svg>
)

export const navItems = [
  { id: 'overview', label: 'Overview', icon: <BarChart3 /> },
  { id: 'people', label: 'People', icon: <Smile /> },
  { id: 'performance', label: 'Performance', icon: <Gauge /> },
  { id: 'settings', label: 'Settings', icon: <Settings /> },
]
export const liveItem = (count: number) => ({ id: 'live', label: 'Live visitors', icon: <Globe />, count })

const ADJ = ['Spectacular', 'Injured', 'Current', 'Verbal', 'Theoretical', 'Natural', 'Expensive', 'Significant', 'Patient', 'Quiet']
const ANIMAL = ['Bonobo', 'Narwhal', 'Pheasant', 'Bobcat', 'Iguana', 'Wasp', 'Ant', 'Slug', 'Heron', 'Otter']
const FLAGS = ['🇳🇬', '🇳🇬', '🇺🇸', '🇩🇪', '🇬🇧', '🇳🇬', '🇰🇪', '🇫🇷', '🇮🇳', '🇳🇬']
const SRC = ['Slack', 'Direct', 'Direct', 'github.com', 'Direct', 'Direct', 'news.ycombinator.com', 'Direct', 'Direct', 'x.com']
const AGO = ['29m', '1h', '1d', '2d', '2d', '2d', '3d', '3d', '4d', '5d']

export const people = ADJ.map((a, i) => ({
  id: `${a}-${ANIMAL[i]}`.toLowerCase(),
  name: `${a} ${ANIMAL[i]}`,
  flag: FLAGS[i],
  source: SRC[i],
  ago: AGO[i],
  online: i < 2,
}))

/* 24 hours of people and views, peaking in the afternoon */
export const hours = Array.from({ length: 24 }, (_, h) => {
  const wave = Math.max(0, Math.sin(((h - 6) / 24) * Math.PI * 2))
  const people = Math.round(4 + wave * 38 + ((h * 7) % 5))
  return { h, people, views: Math.round(people * (2.4 + ((h * 3) % 4) / 10)) }
})

export const lastHalfHour = Array.from({ length: 30 }, (_, i) => (i > 22 ? ((i * 5) % 4) + 1 : (i * 3) % 7 === 0 ? 1 : 0))

export const activity = Array.from({ length: 22 * 9 }, (_, i) => (i > 170 ? ((i * 13) % 5 === 0 ? 2 : (i * 7) % 3 === 0 ? 1 : 0) : (i * 31) % 47 === 0 ? 1 : 0))

export const livePoints = [
  { lon: 3.38, lat: 6.52, n: 2 }, // Lagos
  { lon: 7.49, lat: 9.07, n: 1 }, // Abuja
  { lon: 36.82, lat: -1.29, n: 1 }, // Nairobi
  { lon: 13.4, lat: 52.52, n: 1 }, // Berlin
  { lon: -0.12, lat: 51.5, n: 1 }, // London
]
