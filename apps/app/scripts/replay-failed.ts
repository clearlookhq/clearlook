/* Re-runs ingest batches that used up their retries (PRD 6.3: raw batches are kept
 * 7 days so nothing is lost). Each job still points at its stored raw batch; a retry
 * re-reads it. Event ids dedupe for 24 h and inserts carry the batch token, so a
 * batch that half-landed is not counted twice.
 *   npx tsx scripts/replay-failed.ts            (all failed batches)
 *   npx tsx scripts/replay-failed.ts --dry      (count only) */
import { Queue } from 'bullmq'
import { queueConnection } from '../src/server/db.ts'
import { INGEST_QUEUE } from '../src/server/capture.ts'

const q = new Queue(INGEST_QUEUE, { connection: queueConnection() })
const failed = await q.getFailedCount()
console.log(`${failed} failed batches`)
if (!process.argv.includes('--dry') && failed) {
  await q.retryJobs({ state: 'failed', count: 1000 })
  console.log('queued again for the worker')
}
await q.close()
process.exit(0)
