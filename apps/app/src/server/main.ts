/* One image, four roles (PRD 6.1). APP_ROLES picks which run here. */
import { Hono } from 'hono'
import { serve } from '@hono/node-server'
import { serveStatic } from '@hono/node-server/serve-static'
import { config } from './config.ts'
import { migrate } from './migrate.ts'
import { capture } from './capture.ts'
import { api } from './api.ts'
import { startWorker } from './worker.ts'
import { startReports } from './subscriptions.ts'
import { sweepRaw } from './storage.ts'
import { replayLedger, startErasure } from './erasure.ts'
import { health, startHealth } from './instance.ts'
import { ensureBucket } from './storage.ts'

const app = new Hono()
app.onError((err, c) => {
  console.error(err)
  return c.json({ code: 'internal', message: 'Something went wrong on our side. The error is in the server log.' }, 500)
})

// a failed migration names its file and the instance does not serve (SH-10)
await migrate((m) => console.log('migrated', m)).catch((e) => {
  console.error((e as Error).message)
  process.exit(1)
})
await ensureBucket()
// a restored backup must not bring an erased person back, so this runs before anything is served (PR-17)
await replayLedger().catch((e) => console.error('erasure: ledger replay failed', e.message))

app.route('/', health)
if (config.roles.includes('capture')) app.route('/', capture)
if (config.roles.includes('web')) {
  app.route('/', api)
  // the built UI and the SDK bundle are plain static files (PP-23)
  app.use('/s/*', serveStatic({ root: './dist' }))
  app.use('/*', serveStatic({ root: './dist/web' }))
  app.get('*', serveStatic({ path: './dist/web/index.html' }))
}
if (config.roles.includes('worker')) {
  startWorker()
  startReports()
  startErasure()
  startHealth()
  setInterval(() => sweepRaw().catch(() => {}), 3_600_000)
}

serve({ fetch: app.fetch, port: config.port }, (i) => console.log(`app listening on :${i.port} roles=${config.roles.join(',')}`))
