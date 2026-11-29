import { useEffect, useMemo, useRef, useState } from 'react'
import { BarChart3, ChevronRight, Download, Play, Plus, Save, Table2, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { PALETTE } from '../components/WebTile'

/* ─────────────────────────────────────────────────────────
 * SQL (PRD 10, "an SQL editor over documented read-only views")
 *   left      saved queries, then the views and their columns,
 *             described; clicking a name writes it in
 *   editor    line numbers; Cmd or Ctrl + Enter runs; the draft
 *             is kept per project in this browser
 *   errors    "Line 3, column 7" with the line marked
 *   result    rows and time; a table with columns you can
 *             drag wider, or a chart: a line when the first
 *             column is dates, grey bars when it is names
 * ───────────────────────────────────────────────────────── */

type Column = { name: string; type: string; says?: string }
type View = { name: string; says: string; columns: Column[] }
type Result = { columns: Column[]; rows: unknown[][]; truncated: boolean; ms: number }
type Saved = { id: number; name: string; sql: string; by: string; updated_at: string }
type Failure = { message: string; line: number; column: number }

const STARTER = `-- Pages people land on most, the last 7 days
SELECT pathname, count(DISTINCT person) AS people
FROM events
WHERE event = '$pageview' AND NOT is_bot
  AND timestamp > now() - INTERVAL 7 DAY
GROUP BY 1
ORDER BY people DESC
LIMIT 20`

const draftKey = (pid: number) => `sql.draft.${pid}`
const readDraft = (pid: number) => {
  try {
    return localStorage.getItem(draftKey(pid))
  } catch {
    return null
  }
}

export function SQLView({ project }: { project: Project }) {
  const schema = useResource<{ views: View[] }>(`/api/projects/${project.id}/sql/schema`)
  const saved = useResource<{ queries: Saved[] }>(`/api/projects/${project.id}/sql/saved`)
  const [text, setText] = useState(() => readDraft(project.id) ?? STARTER)
  const [current, setCurrent] = useState<Saved | null>(null)
  const [busy, setBusy] = useState(false)
  const [res, setRes] = useState<Result | null>(null)
  const [fail, setFail] = useState<Failure | null>(null)
  const [show, setShow] = useState<'table' | 'chart'>('table')
  const [saving, setSaving] = useState(false)
  const [open, setOpen] = useState<string | null>('events')
  const box = useRef<HTMLTextAreaElement>(null)
  const gutter = useRef<HTMLDivElement>(null)
  const can = project.role !== 'viewer'

  // the draft, kept as you type
  useEffect(() => {
    const t = setTimeout(() => {
      try {
        localStorage.setItem(draftKey(project.id), text)
      } catch {
        /* private window */
      }
    }, 400)
    return () => clearTimeout(t)
  }, [text, project.id])

  const run = async () => {
    if (busy || !text.trim()) return
    setBusy(true)
    setFail(null)
    try {
      setRes(await api<Result>(`/api/projects/${project.id}/sql`, { sql: text }))
    } catch (e) {
      const x = e as ApiError
      setFail({ message: x.message, line: Number(x.data?.line ?? 0), column: Number(x.data?.column ?? 0) })
      setRes(null)
    } finally {
      setBusy(false)
    }
  }
  const insert = (s: string) => {
    const el = box.current
    if (!el) return setText((t) => t + s)
    const a = el.selectionStart
    const b = el.selectionEnd
    setText(text.slice(0, a) + s + text.slice(b))
    requestAnimationFrame(() => (el.focus(), el.setSelectionRange(a + s.length, a + s.length)))
  }
  const csv = async () => {
    const r = await fetch(`/api/projects/${project.id}/sql?format=csv`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ sql: text }) })
    if (!r.ok) return
    const a = document.createElement('a')
    a.href = URL.createObjectURL(await r.blob())
    a.download = `${(current?.name ?? 'query').replace(/[^\w-]+/g, '-')}.csv`
    a.click()
  }
  const lines = text.split('\n').length

  return (
    <div className="grid gap-5 lg:grid-cols-[250px_minmax(0,1fr)]">
      {/* saved queries and the schema */}
      <aside aria-label="Schema" className="flex flex-col gap-4 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-32px)] lg:self-start lg:overflow-y-auto [scrollbar-width:thin]">
        <section>
          <div className="mb-1.5 flex items-center justify-between px-1">
            <h2 className="text-sm text-fg-3">Saved</h2>
            <button type="button" aria-label="New query" onClick={() => (setCurrent(null), setText(STARTER), setRes(null), setFail(null))} className="hit flex size-6 items-center justify-center rounded-[6px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
              <Plus className="size-3.5" />
            </button>
          </div>
          {saved.data && !saved.data.queries.length && <p className="px-1 text-sm text-fg-4">Saved queries show here.</p>}
          <ul className="flex flex-col">
            {(saved.data?.queries ?? []).map((q) => (
              <li key={q.id}>
                <button
                  type="button"
                  onClick={() => (setCurrent(q), setText(q.sql), setRes(null), setFail(null))}
                  className={`flex h-8 w-full items-center rounded-[7px] px-2 text-left text-md ${current?.id === q.id ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-6)]' : 'text-fg-2 hover-fine:bg-hover'}`}
                >
                  <span className="truncate">{q.name}</span>
                </button>
              </li>
            ))}
          </ul>
        </section>
        <section>
          <h2 className="mb-1.5 px-1 text-sm text-fg-3">Views</h2>
          <ul className="flex flex-col">
            {(schema.data?.views ?? []).map((v) => (
              <li key={v.name}>
                <div className="flex items-center">
                  <button type="button" aria-expanded={open === v.name} aria-label={`Show the columns of ${v.name}`} onClick={() => setOpen(open === v.name ? null : v.name)} className="hit flex size-6 items-center justify-center rounded-[6px] text-fg-4 transition-colors duration-[var(--dur-1)] hover-fine:bg-hover hover-fine:text-fg-2">
                    <ChevronRight className={`size-3.5 transition-transform duration-150 ${open === v.name ? 'rotate-90' : ''}`} />
                  </button>
                  <button type="button" onClick={() => insert(v.name)} title={v.says} className="h-7 flex-1 truncate rounded-[6px] px-1 text-left font-mono text-[13px] text-fg-1 hover-fine:bg-hover">
                    {v.name}
                  </button>
                </div>
                {open === v.name && (
                  <ul className="mb-2 ml-6 border-l border-[var(--neutral-5)] pl-2">
                    <li className="py-1 text-sm text-pretty text-fg-4">{v.says}</li>
                    {v.columns.map((c) => (
                      <li key={c.name}>
                        <button type="button" onClick={() => insert(c.name)} title={c.says || c.type} className="flex h-6 w-full items-center gap-2 rounded-[5px] px-1 text-left hover-fine:bg-hover">
                          <span className="truncate font-mono text-[12px] text-fg-2">{c.name}</span>
                          <span className="ml-auto shrink-0 font-mono text-[10px] text-fg-4">{c.type.toLowerCase()}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </li>
            ))}
          </ul>
        </section>
      </aside>

      <section className="min-w-0">
        {/* the editor */}
        <div className="overflow-hidden rounded-[12px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)] focus-within:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)]">
          <div className="flex">
            <div ref={gutter} aria-hidden className="max-h-[420px] min-h-[220px] shrink-0 overflow-hidden bg-[var(--neutral-2)] py-3 pr-2 pl-3 text-right font-mono text-[12px] leading-6 text-fg-4 select-none">
              {Array.from({ length: lines }, (_, i) => (
                <div key={i} className={fail?.line === i + 1 ? 'font-medium text-danger-text' : ''}>
                  {i + 1}
                </div>
              ))}
            </div>
            <textarea
              ref={box}
              value={text}
              spellCheck={false}
              aria-label="SQL query"
              onChange={(e) => setText(e.target.value)}
              onScroll={(e) => gutter.current && (gutter.current.scrollTop = e.currentTarget.scrollTop)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) (e.preventDefault(), run())
                if (e.key === 'Tab') {
                  e.preventDefault()
                  insert('  ')
                }
              }}
              className="max-h-[420px] min-h-[220px] flex-1 resize-y bg-transparent px-3 py-3 font-mono text-[13px] leading-6 whitespace-pre text-fg-1 outline-none"
              style={{ height: Math.min(420, Math.max(220, lines * 24 + 24)) }}
            />
          </div>
          <div className="flex flex-wrap items-center gap-2 border-t border-[var(--neutral-5)] bg-[var(--neutral-2)] px-3 py-2">
            <Button variant="primary" size="sm" leading={<Play />} disabled={busy || !text.trim()} onClick={run}>
              {busy ? 'Running' : 'Run'}
            </Button>
            <span className="text-sm text-fg-4">⌘ Enter</span>
            <span className="flex-1" />
            {current && <span className="truncate text-sm text-fg-3">{current.name}</span>}
            {can && (
              <Button size="sm" leading={<Save />} onClick={() => setSaving(true)}>
                {current ? 'Save' : 'Save as'}
              </Button>
            )}
          </div>
        </div>
        <p className="mt-2 text-sm text-fg-4">Read only. One query at a time, up to 30 seconds and 10,000 rows. Only this project's data is in the views.</p>

        {fail && (
          <div role="alert" className="mt-4 rounded-[10px] bg-[color-mix(in_oklab,var(--danger)_7%,var(--raised))] px-3.5 py-3 text-md shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--danger)_25%,transparent)]">
            {fail.line > 0 && (
              <span className="mr-2 font-medium text-danger-text">
                Line {fail.line}
                {fail.column > 0 ? `, column ${fail.column}` : ''}
              </span>
            )}
            <span className="text-fg-1">{fail.message}</span>
          </div>
        )}

        {res && (
          <div className="mt-5">
            <div className="mb-2 flex flex-wrap items-center gap-2">
              <span className="text-md text-fg-1 tabular-nums">
                {res.rows.length.toLocaleString()} {res.rows.length === 1 ? 'row' : 'rows'}
              </span>
              <span className="text-sm text-fg-4 tabular-nums">{res.ms < 1000 ? `${res.ms} ms` : `${(res.ms / 1000).toFixed(1)} s`}</span>
              {res.truncated && <span className="text-sm text-fg-3">Showing the first 10,000. Add a LIMIT or narrow it.</span>}
              <span className="flex-1" />
              <IconToggle value={show} onChange={(v) => setShow(v as 'table' | 'chart')} items={[{ id: 'table', label: 'Table', icon: <Table2 /> }, { id: 'chart', label: 'Chart', icon: <BarChart3 /> }]} />
              <button type="button" onClick={csv} aria-label="Download as CSV" title="Download CSV" className="hit press flex size-8 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                <Download className="size-4" />
              </button>
            </div>
            {!res.rows.length ? (
              <EmptyState size="inline" art="noresults" title="No rows" body="The query ran and found nothing." />
            ) : show === 'table' ? (
              <Grid res={res} />
            ) : (
              <ResultChart res={res} />
            )}
          </div>
        )}
      </section>

      <SaveDialog
        open={saving}
        project={project}
        current={current}
        text={text}
        onClose={() => setSaving(false)}
        onSaved={(q) => (setSaving(false), setCurrent(q), saved.reload())}
        onDeleted={() => (setSaving(false), setCurrent(null), saved.reload())}
      />
    </div>
  )
}

/* ── the table: columns drag wider ─────────────────────── */

const isNum = (t: string) => /INT|DOUBLE|FLOAT|DECIMAL|REAL|NUMERIC|HUGEINT/i.test(t)

function Grid({ res }: { res: Result }) {
  const [widths, setWidths] = useState<number[]>(() => res.columns.map((c) => (isNum(c.type) ? 120 : 200)))
  useEffect(() => setWidths(res.columns.map((c) => (isNum(c.type) ? 120 : 200))), [res])
  const drag = (i: number, e: React.PointerEvent) => {
    e.preventDefault()
    const x0 = e.clientX
    const w0 = widths[i]
    const move = (ev: PointerEvent) => setWidths((w) => w.map((v, j) => (j === i ? Math.max(60, Math.min(800, w0 + ev.clientX - x0)) : v)))
    const up = () => (removeEventListener('pointermove', move), removeEventListener('pointerup', up))
    addEventListener('pointermove', move)
    addEventListener('pointerup', up)
  }
  return (
    <div className="max-h-[520px] overflow-auto rounded-[10px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      <table className="border-separate border-spacing-0 text-md" style={{ width: widths.reduce((a, b) => a + b, 0), minWidth: '100%' }}>
        <thead className="sticky top-0 z-10 bg-[var(--neutral-2)]">
          <tr>
            {res.columns.map((c, i) => (
              <th key={i} className="relative border-b border-[var(--neutral-5)] px-3 py-2 text-left font-normal" style={{ width: widths[i] }}>
                <span className="block truncate font-mono text-[12px] text-fg-2">{c.name}</span>
                <span className="block truncate font-mono text-[10px] text-fg-4">{c.type.toLowerCase()}</span>
                <span role="separator" aria-orientation="vertical" aria-label={`Resize ${c.name}`} onPointerDown={(e) => drag(i, e)} className="absolute inset-y-0 -right-1 z-10 w-2 cursor-col-resize hover:bg-[var(--neutral-6)]" />
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {res.rows.slice(0, 2000).map((r, k) => (
            <tr key={k} className="hover-fine:bg-hover">
              {r.map((v, i) => (
                <td key={i} className={`max-w-0 truncate border-b border-[var(--neutral-4)] px-3 py-1.5 ${isNum(res.columns[i].type) ? 'text-right tabular-nums' : ''} ${v == null ? 'text-fg-4' : 'text-fg-1'}`} title={v == null ? 'null' : String(v)}>
                  {v == null ? 'null' : typeof v === 'number' ? v.toLocaleString() : String(v)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {res.rows.length > 2000 && <p className="px-3 py-2 text-sm text-fg-4">The first 2,000 rows are shown here. Download CSV for all {res.rows.length.toLocaleString()}.</p>}
    </div>
  )
}

/* ── chart from the result ─────────────────────────────── */

function ResultChart({ res }: { res: Result }) {
  const box = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(() => setW(el.clientWidth))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const nums = res.columns.map((c, i) => ({ c, i })).filter(({ c, i }) => i > 0 && isNum(c.type))
  const xs = res.rows.map((r) => r[0])
  const dated = xs.every((x) => typeof x === 'string' && !Number.isNaN(Date.parse(x.replace(' ', 'T'))))
  const shape = useMemo(() => {
    if (!nums.length) return null
    const vals = res.rows.map((r) => nums.map(({ i }) => Number(r[i]) || 0))
    const max = Math.max(1, ...vals.flat())
    return { vals, max }
  }, [res])
  if (!shape) return <EmptyState size="inline" art="linechart" title="Nothing to draw" body="A chart needs a first column of dates or names, then number columns." />
  if (!dated) {
    const rows = res.rows.slice(0, 30)
    return (
      <ul className="flex flex-col gap-1">
        {rows.map((r, k) => {
          const v = Number(r[nums[0].i]) || 0
          return (
            <li key={k} className="relative flex h-8 items-center justify-between gap-3 rounded-[7px] px-2.5 text-md">
              <span className="absolute inset-y-0 left-0 rounded-[7px] bg-[var(--neutral-3)]" style={{ width: `${(100 * v) / shape.max}%` }} />
              <span className="relative truncate text-fg-1">{String(r[0] ?? 'null')}</span>
              <span className="relative shrink-0 tabular-nums text-fg-2">{v.toLocaleString()}</span>
            </li>
          )
        })}
      </ul>
    )
  }
  // dates: oldest on the left
  const order = xs.map((x, i) => ({ t: Date.parse(String(x).replace(' ', 'T')), i })).sort((a, b) => a.t - b.t)
  const H = 260
  const pad = 28
  const x = (k: number) => pad + (order.length <= 1 ? 0 : (k * (w - pad * 2)) / (order.length - 1))
  const y = (v: number) => H - pad - (v / shape.max) * (H - pad * 2)
  return (
    <div ref={box} className="rounded-[10px] bg-raised p-3 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      {w > 0 && (
        <svg width={w - 24} height={H} role="img" aria-label="The result as a line chart">
          {[0, 0.5, 1].map((f) => (
            <g key={f}>
              <line x1={pad} x2={w - pad} y1={y(shape.max * f)} y2={y(shape.max * f)} stroke="var(--neutral-4)" strokeDasharray="2 4" />
              <text x={0} y={y(shape.max * f) + 4} className="fill-[var(--fg-4)] font-mono text-[10px]">
                {Math.round(shape.max * f).toLocaleString()}
              </text>
            </g>
          ))}
          {nums.map(({ c }, s) => (
            <polyline key={c.name} fill="none" stroke={PALETTE[(s + 2) % PALETTE.length]} strokeWidth={2} strokeLinejoin="round" points={order.map((o, k) => `${x(k)},${y(shape.vals[o.i][s])}`).join(' ')} />
          ))}
          {[0, Math.floor((order.length - 1) / 2), order.length - 1].map((k) => (
            <text key={k} x={x(k)} y={H - 6} textAnchor="middle" className="fill-[var(--fg-4)] font-mono text-[10px]">
              {String(xs[order[k]?.i] ?? '').slice(0, 10)}
            </text>
          ))}
        </svg>
      )}
      <div className="mt-1 flex flex-wrap gap-3 px-1 text-sm text-fg-3">
        {nums.map(({ c }, s) => (
          <span key={c.name} className="flex items-center gap-1.5">
            <span className="h-0.5 w-3 rounded-full" style={{ background: PALETTE[(s + 2) % PALETTE.length] }} />
            {c.name}
          </span>
        ))}
      </div>
    </div>
  )
}

/* ── saving ───────────────────────────────────────────── */

function SaveDialog({ open, project, current, text, onClose, onSaved, onDeleted }: { open: boolean; project: Project; current: Saved | null; text: string; onClose: () => void; onSaved: (q: Saved) => void; onDeleted: () => void }) {
  const [name, setName] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (open) (setName(current?.name ?? ''), setErr(null))
  }, [open, current])
  const save = async () => {
    try {
      const q = current ? await patch<Saved>(`/api/projects/${project.id}/sql/saved/${current.id}`, { name, sql: text }) : await api<Saved>(`/api/projects/${project.id}/sql/saved`, { name, sql: text })
      onSaved(q)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog
      open={open}
      title={current ? 'Save query' : 'Save as'}
      help="Saved queries are shared with everyone on this website."
      onClose={onClose}
      footer={
        <>
          {current && (
            <Button variant="ghost" leading={<Trash2 />} onClick={async () => (await del(`/api/projects/${project.id}/sql/saved/${current.id}`), onDeleted())}>
              Delete
            </Button>
          )}
          <span className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" disabled={!name.trim()} onClick={save}>
            Save
          </Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), name.trim() && save())}>
        <Field label="Name">
          <Input inputSize="lg" value={name} onChange={(e) => setName(e.target.value)} placeholder="Top landing pages" autoComplete="off" />
        </Field>
        <FormError error={err} />
      </form>
    </Dialog>
  )
}
