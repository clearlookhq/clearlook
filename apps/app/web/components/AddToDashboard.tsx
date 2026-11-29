import { useState } from 'react'
import { LayoutDashboard } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, useResource, type ApiError } from '../lib/api'
import { navigate } from '../lib/router'
import { Dialog, RadioCard } from './Dialog'
import { EmptyState } from './EmptyState'
import { webCardTitle, type WebCard } from './WebTile'

/* ADD A WEB CARD TO A DASHBOARD (PRD 9.12, WA-36): pick the dashboard; the tile follows its range */

export function AddToDashboard({ projectId, web }: { projectId: number; web: WebCard }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button onClick={() => setOpen(true)} aria-label={`Add ${webCardTitle(web)} to a dashboard`} title="Add to a dashboard" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
        <LayoutDashboard className="size-3.5" strokeWidth={1.75} />
      </button>
      {open && <Picker projectId={projectId} web={web} onClose={() => setOpen(false)} />}
    </>
  )
}

function Picker({ projectId, web, onClose }: { projectId: number; web: WebCard; onClose: () => void }) {
  const r = useResource<{ dashboards: { id: number; name: string; tiles?: number }[] }>(`/api/projects/${projectId}/dashboards`)
  const [pick, setPick] = useState<number | null>(null)
  const [done, setDone] = useState<{ id: number; name: string } | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const list = r.data?.dashboards ?? []
  const add = async () => {
    const d = list.find((x) => x.id === pick)
    if (!d) return
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${projectId}/dashboards/${d.id}/tiles`, { type: 'web', w: web.card === 'overview' ? 2 : 1, web })
      setDone(d)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      width={460}
      title={done ? 'Added' : `Add ${webCardTitle(web)} to a dashboard`}
      help={done ? undefined : 'It follows the dashboard’s date range.'}
      onClose={onClose}
      footer={
        done ? (
          <>
            <Button onClick={onClose}>Stay here</Button>
            <Button variant="primary" onClick={() => navigate(`/p/${projectId}/dashboards/${done.id}`)}>
              Open {done.name}
            </Button>
          </>
        ) : (
          <>
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" disabled={!pick || busy} onClick={add}>
              {busy ? 'Adding' : 'Add'}
            </Button>
          </>
        )
      }
    >
      {done ? (
        <p className="text-md text-fg-2">{webCardTitle(web)} is now on {done.name}.</p>
      ) : r.data && !list.length ? (
        <EmptyState size="inline" art="dashboard" title="No dashboards yet" body="Make one on the Dashboards page first." />
      ) : (
        <div className="flex max-h-[320px] flex-col gap-2 overflow-y-auto" role="radiogroup" aria-label="Dashboard">
          {list.map((d) => (
            <RadioCard key={d.id} on={pick === d.id} title={d.name} detail={d.tiles != null ? `${d.tiles} tiles` : undefined} onClick={() => setPick(d.id)} onDoubleClick={() => (setPick(d.id), add())} />
          ))}
        </div>
      )}
      {err && (
        <p className="mt-3 text-md text-danger-text" role="alert">
          {err.message}
        </p>
      )}
    </Dialog>
  )
}
