// Consented leads in a real browser (script 0.4.2): node --test packages/sdk-web/test/
// A form marked data-clearlook-lead sends what was typed to /v1/lead (never to events), less
// passwords, hidden, card and skipped fields; a $lead event carries only the reference.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { gunzipSync } from 'node:zlib'
import { chromium } from 'playwright-core'

const version = JSON.parse(readFileSync(new URL('../package.json', import.meta.url))).version
const js = readFileSync(new URL(`../../../internal/scripts/published/${version}/w.js`, import.meta.url))

const HTML = `<!doctype html><html><head><title>t</title></head><body>
<script defer src="/w.js" data-key="pk_test_x"></script>
<form id="quote" data-clearlook-lead="Get a quote" onsubmit="return false">
  <label for="n">Your name *</label><input id="n" name="name" value="Ada Obi">
  <label>Email <input type="email" name="email" value="ada@example.com"></label>
  <input type="password" name="pw" value="hunter2">
  <input type="hidden" name="utm" value="secret-hidden">
  <input name="card" autocomplete="cc-number" value="4242424242424242">
  <input name="note" data-clearlook-skip value="internal">
  <label><input type="checkbox" name="topics" value="Wigs" checked> Wigs</label>
  <label><input type="checkbox" name="topics" value="Bags"> Bags</label>
  <select name="budget"><option>Small</option><option selected>Big</option></select>
  <textarea name="message">Call me after 5</textarea>
  <button id="send">Send</button>
</form>
<form id="plain" onsubmit="return false"><input type="email" name="e" value="x@example.com"><button id="send2">Send</button></form>
</body></html>`

test('a lead form sends what was typed to the lead list, never to events', async () => {
  const events = []
  const leads = []
  const srv = createServer((req, res) => {
    if (req.url === '/') return res.writeHead(200, { 'content-type': 'text/html' }).end(HTML)
    if (req.url === '/w.js') return res.writeHead(200, { 'content-type': 'text/javascript' }).end(js)
    if (req.url.startsWith('/v1/c')) return res.writeHead(200, { 'content-type': 'application/json' }).end('{}')
    const chunks = []
    req.on('data', (c) => chunks.push(c))
    req.on('end', () => {
      let b = Buffer.concat(chunks)
      if (b[0] === 0x1f) b = gunzipSync(b)
      try {
        if (req.url.startsWith('/v1/lead')) leads.push(JSON.parse(b.toString()))
        else if (req.url.startsWith('/v1/b')) for (const e of JSON.parse(b.toString()).events ?? []) events.push(e)
      } catch {}
      res.writeHead(200, { 'content-type': 'application/json' }).end('{}')
    })
  })
  await new Promise((r) => srv.listen(0, '127.0.0.1', r))
  const base = `http://127.0.0.1:${srv.address().port}`
  const browser = await chromium.launch({ channel: 'chrome' })
  try {
    const p = await browser.newPage()
    await p.goto(base + '/')
    await p.waitForFunction(() => window.clearlook)
    await p.click('#send2')
    await p.click('#send')
    await p.waitForTimeout(300)
    await p.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await p.waitForFunction(() => true)
    for (let i = 0; i < 40 && !(leads.length && events.some((e) => e.event === '$lead')); i++) await p.waitForTimeout(100)

    assert.equal(leads.length, 1, 'only the marked form sends a lead')
    const l = leads[0]
    assert.equal(l.key, 'pk_test_x')
    assert.match(l.reference, /^ld_[0-9a-f]{24}$/)
    assert.equal(l.form, 'Get a quote')
    assert.deepEqual(l.fields, [
      { name: 'Your name', value: 'Ada Obi' },
      { name: 'Email', value: 'ada@example.com' },
      { name: 'topics', value: 'Wigs' },
      { name: 'budget', value: 'Big' },
      { name: 'message', value: 'Call me after 5' },
    ])
    const lead = events.find((e) => e.event === '$lead')
    assert.ok(lead, 'a $lead event')
    assert.equal(lead.properties.reference, l.reference)
    const all = JSON.stringify(events)
    for (const s of ['Ada Obi', 'ada@example.com', 'hunter2', '4242', 'Call me']) assert.ok(!all.includes(s), `${s} reached events`)
  } finally {
    await browser.close()
    srv.close()
  }
})
