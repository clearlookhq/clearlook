import { useCallback, useMemo, useState } from 'react'
import { Monitor, Moon, Sun, Palette, LayoutGrid, Users, Gauge, Globe2, Search, RotateCcw } from 'lucide-react'
import { TopTabs, Segmented } from '@platform/ui/components/navigation'
import { CommandMenu, useHotkey, type Command } from '@platform/ui/components/command'
import { Kbd } from '@platform/ui/components/primitives'
import { useTheme, type Appearance } from '@platform/ui/theme/useTheme'
import { SystemPage } from './SystemPage'
import { ProductPage, type View } from './ProductPage'
import { Mark } from './Mark'

export function App() {
  const theme = useTheme()
  const [page, setPage] = useState<'system' | 'product'>('system')
  const [view, setView] = useState<View>('overview')
  const [cmd, setCmd] = useState(false)
  useHotkey('k', useCallback(() => setCmd((o) => !o), []))

  const commands: Command[] = useMemo(
    () => [
      { id: 'sys', group: 'Go to', label: 'Design system', icon: <Palette />, shortcut: ['G', 'S'], run: () => setPage('system') },
      { id: 'ov', group: 'Go to', label: 'Product overview', icon: <LayoutGrid />, shortcut: ['G', 'O'], run: () => (setPage('product'), setView('overview')) },
      { id: 'pp', group: 'Go to', label: 'People', icon: <Users />, shortcut: ['G', 'P'], run: () => (setPage('product'), setView('people')) },
      { id: 'pf', group: 'Go to', label: 'Performance', icon: <Gauge />, run: () => (setPage('product'), setView('performance')) },
      { id: 'lv', group: 'Go to', label: 'Live globe', icon: <Globe2 />, run: () => (setPage('product'), setView('live')) },
      { id: 'tl', group: 'Theme', label: 'Use light appearance', icon: <Sun />, run: () => theme.setAppearance('light') },
      { id: 'td', group: 'Theme', label: 'Use dark appearance', icon: <Moon />, run: () => theme.setAppearance('dark') },
      { id: 'ts', group: 'Theme', label: 'Match system appearance', icon: <Monitor />, run: () => theme.setAppearance('system') },
      { id: 'tr', group: 'Theme', label: 'Reset theme to default', icon: <RotateCcw />, run: theme.reset },
    ],
    [theme.setAppearance, theme.reset],
  )

  return (
    <div className="min-h-dvh p-2 sm:p-3">
      <div className="grain grain-strong min-h-[calc(100dvh-16px)] rounded-[22px] bg-chrome shadow-md sm:min-h-[calc(100dvh-24px)]">
        {/* chrome bar: mark, top tabs, search, appearance */}
        <header className="flex h-14 items-center gap-3 px-3 sm:px-4">
          <Mark />
          <TopTabs
            items={[
              { id: 'system', label: 'System' },
              { id: 'product', label: 'Product', count: 5 },
            ]}
            value={page}
            onChange={(p) => setPage(p as 'system' | 'product')}
          />
          <div className="flex-1" />
          <button
            onClick={() => setCmd(true)}
            className="press hidden h-8 items-center gap-2 rounded-full pr-1.5 pl-3 text-base text-fg-3 hover-fine:bg-[oklch(from_var(--fg-1)_l_c_h/0.05)] sm:flex"
          >
            <Search className="size-4" strokeWidth={1.75} />
            Search
            <span className="flex gap-0.5">
              <Kbd>⌘</Kbd>
              <Kbd>K</Kbd>
            </span>
          </button>
          <Segmented
            value={theme.appearance}
            onChange={(v) => theme.setAppearance(v as Appearance)}
            items={[
              { id: 'light', label: <Sun className="size-3.5" aria-label="Light" /> },
              { id: 'system', label: <Monitor className="size-3.5" aria-label="System" /> },
              { id: 'dark', label: <Moon className="size-3.5" aria-label="Dark" /> },
            ]}
          />
        </header>

        {/* the working sheet */}
        <main className="mx-1.5 mb-1.5 min-h-[calc(100dvh-88px)] rounded-[16px] bg-panel shadow-sm sm:mx-2 sm:mb-2">
          {page === 'system' ? <SystemPage theme={theme} /> : <ProductPage view={view} setView={setView} />}
        </main>
      </div>
      <CommandMenu open={cmd} onClose={() => setCmd(false)} commands={commands} />
    </div>
  )
}
