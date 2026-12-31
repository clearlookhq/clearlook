import { useState } from 'react'
import { Download, FileSpreadsheet } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { upload, type ApiError, type Project } from '../lib/api'
import { Dialog } from '../components/Dialog'
import { FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'

/* ─────────────────────────────────────────────────────────
 * LINKS FROM A SPREADSHEET (Deep Links PRD DL-23)
 *   pick      one CSV, up to 10,000 rows; a template to start from
 *   check     the server checks every row first (dry run) and says
 *             how many are ready and what is wrong with the rest,
 *             by row and column
 *   make      the ready rows, in one go; then the same sheet back
 *             with each row's short link, to paste beside the old one
 * ───────────────────────────────────────────────────────── */

type Made = { row: number; id?: string; short_url: string; slug: string; domain: string; deep_link: string }
type Problem = { row: number; field?: string; message: string }
type Result = { total: number; valid: number; invalid: number; created: number; dry_run: boolean; problems: Problem[]; links: Made[] }

const TEMPLATE = 'deep_link,slug,title,campaign,tags,utm_source,app_id\nhttps://yourshop.com/product/42,spring-shoes,Spring shoes,spring,ads|instagram,instagram,\nhttps://yourshop.com/product/43,,Rain jacket,spring,,newsletter,\n'
const FIELD: Record<string, string> = { destination: 'deep_link', app_id: 'app_id', slug: 'slug', domain: 'domain' }

const cell = (v: string) => (/[",\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : /^[=+\-@\t\r]/.test(v) ? `'${v}` : v)

function save(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }))
  const a = Object.assign(document.createElement('a'), { href: url, download: name })
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** the sheet back: each row's short link, or what was wrong with it */
function sheet(r: Result): string {
  const lines = [...r.links.map((l) => ({ row: l.row, cols: [l.short_url, l.deep_link, ''] })), ...r.problems.map((p) => ({ row: p.row, cols: ['', '', (p.field ? `${FIELD[p.field] ?? p.field}: ` : '') + p.message] }))].sort((a, b) => a.row - b.row)
  return ['row,short_url,deep_link,problem', ...lines.map((l) => [String(l.row), ...l.cols.map(cell)].join(','))].join('\n') + '\n'
}

const problemSheet = (ps: Problem[]) => ['row,column,problem', ...ps.map((p) => [String(p.row), FIELD[p.field ?? ''] ?? p.field ?? '', cell(p.message)].join(','))].join('\n') + '\n'

export function BulkDialog({ project, open, onClose, onMade }: { project: Project; open: boolean; onClose: () => void; onMade: () => void }) {
  const [file, setFile] = useState<File | null>(null)
  const [check, setCheck] = useState<Result | null>(null)
  const [done, setDone] = useState<Result | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const path = `/api/projects/${project.id}/links/bulk?skip_invalid=1`
  const close = () => (setFile(null), setCheck(null), setDone(null), setErr(null), onClose())
  const pick = async (f: File | undefined) => {
    setFile(f ?? null)
    setCheck(null)
    setErr(null)
    if (!f) return
    setBusy(true)
    try {
      setCheck(await upload<Result>(path + '&dry_run=1', [f]))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const make = async () => {
    if (!file) return
    setBusy(true)
    setErr(null)
    try {
      setDone(await upload<Result>(path, [file]))
      onMade()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const shown = done ?? check
  return (
    <Dialog
      open={open}
      onClose={close}
      width={560}
      title={done ? `Made ${done.created.toLocaleString()} links` : 'Links from a spreadsheet'}
      help={done ? 'Download the sheet to get each row’s short link next to it.' : 'One CSV with a header row, up to 10,000 links. Every row is checked before anything is made.'}
      footer={
        done ? (
          <>
            <Button leading={<Download />} onClick={() => save(`${(file?.name ?? 'links').replace(/\.csv$/i, '')}-short-links.csv`, sheet(done))}>
              Download the sheet
            </Button>
            <Button variant="primary" onClick={close}>
              Done
            </Button>
          </>
        ) : (
          <>
            <Button onClick={close}>Cancel</Button>
            <Button variant="primary" onClick={make} disabled={busy || !check?.valid}>
              {check?.valid ? `Make ${check.valid.toLocaleString()} ${check.valid === 1 ? 'link' : 'links'}` : 'Make links'}
            </Button>
          </>
        )
      }
    >
      {!done && (
        <>
          <label className="flex cursor-pointer flex-col items-center gap-1.5 rounded-[12px] border border-dashed border-[var(--neutral-6)] bg-[var(--neutral-2)] px-4 py-6 text-center hover-fine:bg-[var(--neutral-3)]">
            <FileSpreadsheet className="size-5 text-fg-3" strokeWidth={1.75} />
            <span className="text-md text-fg-1">{file ? file.name : 'Choose a CSV file'}</span>
            <span className="text-sm text-fg-3">deep_link, then any of slug, title, campaign, tags, utm_source, app_id</span>
            <input type="file" accept=".csv,text/csv" className="sr-only" onChange={(e) => void pick(e.target.files?.[0])} />
          </label>
          <button type="button" onClick={() => save('links-template.csv', TEMPLATE)} className="mt-2 text-sm text-fg-3 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1">
            Download a template
          </button>
        </>
      )}
      {busy && <Loading size="inline" label={check ? 'Making the links' : 'Checking every row'} />}
      <FormError error={err} />
      {shown && (
        <div className="mt-4 flex flex-col gap-4">
          <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
            <div className="grid grid-cols-2 gap-[3px]">
              {[
                { k: done ? 'Made' : 'Ready', v: done ? done.created : shown.valid },
                { k: done ? 'Left out' : 'Have a problem', v: shown.invalid },
              ].map((x) => (
                <div key={x.k} className="rounded-[9px] bg-raised px-3 py-2.5">
                  <div className="truncate text-sm text-fg-3">{x.k}</div>
                  <div className="tabular mt-0.5 text-xl text-fg-1">{x.v.toLocaleString()}</div>
                </div>
              ))}
            </div>
          </div>
          {shown.problems.length > 0 && (
            <div>
              <div className="mb-1.5 text-sm text-fg-4">{done ? 'These rows were left out' : 'These rows are left out unless you fix them'}</div>
              <ul className="max-h-56 divide-y divide-[var(--neutral-4)] overflow-auto rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]">
                {shown.problems.slice(0, 200).map((p) => (
                  <li key={p.row} className="flex gap-3 px-3 py-2 text-sm">
                    <span className="tabular w-14 shrink-0 text-fg-3">Row {p.row}</span>
                    {p.field && <span className="shrink-0 font-mono text-[12px] leading-5 text-fg-2">{FIELD[p.field] ?? p.field}</span>}
                    <span className="min-w-0 text-pretty text-fg-1">{p.message}</span>
                  </li>
                ))}
              </ul>
              <div className="mt-1.5 flex flex-wrap items-center gap-x-3 text-sm text-fg-4">
                {shown.problems.length > 200 && <span>And {(shown.problems.length - 200).toLocaleString()} more.</span>}
                {!done && (
                  <button type="button" onClick={() => save('rows-to-fix.csv', problemSheet(shown.problems))} className="text-fg-3 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1">
                    Download the rows to fix
                  </button>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </Dialog>
  )
}
