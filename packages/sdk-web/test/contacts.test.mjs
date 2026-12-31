// Contacts and reading in a real browser (script 0.4.0): node --test packages/sdk-web/test/
// Serves a page with the built w.js and a fake Clearlook, clicks the links and reads what was sent.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { readFileSync } from 'node:fs'
import { gunzipSync } from 'node:zlib'
import { chromium } from 'playwright-core'

const version = JSON.parse(readFileSync(new URL('../package.json', import.meta.url))).version
const js = readFileSync(new URL(`../../../internal/scripts/published/${version}/w.js`, import.meta.url))

const page = (body) => `<!doctype html><html><head><title>t</title></head><body style="margin:0">
<script defer src="/w.js" data-key="pk_test_x"></script>${body}</body></html>`

const HTML = page(`
<div style="height:3000px">
  <a id="wa" href="https://wa.me/2348012345678?text=Hi%20there">WhatsApp</a>
  <a id="tel" href="tel:+2348012345678">Call</a>
  <a id="mail" href="mailto:shop@example.com">Email</a>
  <a id="tg" href="https://t.me/myshop">Telegram</a>
  <a id="ig" href="https://www.instagram.com/direct/t/123">DM</a>
  <a id="plain" href="https://example.org/blog">Blog</a>
  <form id="contact-us" onsubmit="return false"><input type="email" name="e" value="me@example.com"><textarea name="m">call me on 08012345678</textarea><button id="send">Send</button></form>
  <form id="search" onsubmit="return false"><input type="search" name="q" value="shoes"><button id="find">Find</button></form>
  <button id="later">add a link</button>
</div>
<script>document.getElementById('later').onclick = () => { const a = document.createElement('a'); a.id = 'late'; a.href = 'sms:+447700900123'; a.textContent = 'Text'; document.body.prepend(a) }</script>`)

test('contact taps and reading are sent, never the number, address or message', async () => {
  const sent = []
  const srv = createServer((req, res) => {
    if (req.url === '/') return res.writeHead(200, { 'content-type': 'text/html' }).end(HTML)
    if (req.url === '/w.js') return res.writeHead(200, { 'content-type': 'text/javascript' }).end(js)
    if (req.url.startsWith('/v1/c')) return res.writeHead(200, { 'content-type': 'application/json' }).end('{}')
    const chunks = []
    req.on('data', (c) => chunks.push(c))
    req.on('end', () => {
      if (req.url.startsWith('/v1/b')) {
        let b = Buffer.concat(chunks)
        if (b[0] === 0x1f) b = gunzipSync(b)
        try {
          for (const e of JSON.parse(b.toString()).events ?? []) sent.push(e)
        } catch {}
      }
      res.writeHead(200, { 'content-type': 'application/json' }).end('{}')
    })
  })
  await new Promise((r) => srv.listen(0, '127.0.0.1', r))
  const base = `http://127.0.0.1:${srv.address().port}`
  const browser = await chromium.launch({ channel: 'chrome' })
  try {
    const ctx = await browser.newContext()
    // the chat links would leave the page: keep the test on it
    await ctx.route(/wa\.me|t\.me|instagram\.com|example\.org/, (r) => r.abort())
    const p = await ctx.newPage()
    p.on('dialog', (d) => d.dismiss())
    await p.goto(base + '/')
    await p.waitForFunction(() => window.clearlook)
    const click = async (sel) => p.evaluate((s) => {
      const a = document.querySelector(s)
      a.addEventListener('click', (e) => e.preventDefault(), { once: true })
      a.click()
    }, sel)
    for (const id of ['#wa', '#tel', '#mail', '#tg', '#ig', '#plain']) await click(id)
    await p.click('#send')
    await p.click('#find')
    await p.click('#later')
    await click('#late')
    await p.mouse.wheel(0, 1400)
    await p.waitForTimeout(300)
    await p.evaluate(() => history.pushState({}, '', '/next'))
    await p.waitForTimeout(1500)
    await p.close({ runBeforeUnload: true })
    await ctx.close()
  } finally {
    await browser.close()
    srv.close()
  }
  const contacts = sent.filter((e) => e.event === '$contact')
  const channels = contacts.map((e) => e.properties.channel).sort()
  assert.deepEqual(channels, ['email', 'form', 'instagram', 'phone', 'sms', 'telegram', 'whatsapp'])
  assert.equal(contacts.find((e) => e.properties.channel === 'whatsapp').properties.link_host, 'wa.me')
  assert.equal(contacts.find((e) => e.properties.channel === 'form').properties.form, 'contact-us')
  const all = JSON.stringify(sent)
  for (const secret of ['2348012345678', '447700900123', 'shop@example.com', 'me@example.com', 'Hi%20there', 'Hi there', '08012345678', 'shoes']) {
    assert.ok(!all.includes(secret), `sent ${secret}`)
  }
  const leaves = sent.filter((e) => e.event === '$pageleave')
  assert.ok(leaves.length >= 1, 'no $pageleave')
  const first = leaves[0].properties
  assert.equal(first.$pathname, '/')
  assert.ok(first.$scroll_depth > 30 && first.$scroll_depth <= 100, `depth ${first.$scroll_depth}`)
  assert.ok(first.$engaged_ms > 0, `engaged ${first.$engaged_ms}`)
})

test('a visitor who opts out is not counted', async () => {
  const sent = []
  const srv = createServer((req, res) => {
    if (req.url === '/') return res.writeHead(200, { 'content-type': 'text/html' }).end(HTML)
    if (req.url === '/w.js') return res.writeHead(200, { 'content-type': 'text/javascript' }).end(js)
    if (req.url.startsWith('/v1/b')) sent.push(req.url)
    req.resume()
    req.on('end', () => res.writeHead(200, { 'content-type': 'application/json' }).end('{}'))
  })
  await new Promise((r) => srv.listen(0, '127.0.0.1', r))
  const base = `http://127.0.0.1:${srv.address().port}`
  const browser = await chromium.launch({ channel: 'chrome' })
  try {
    const p = await browser.newPage()
    await p.goto(base + '/#clearlook-optout')
    await p.waitForFunction(() => window.clearlook)
    await p.waitForTimeout(1500)
    assert.equal(await p.evaluate(() => window.clearlook.optedOut()), true)
    await p.goto(base + '/')
    await p.evaluate(() => window.clearlook.capture('tapped'))
    await p.waitForTimeout(1500)
    assert.equal(sent.length, 0, 'sent after opting out')
    await p.evaluate(() => window.clearlook.optIn())
    await p.evaluate(() => window.clearlook.capture('tapped'))
    await p.waitForTimeout(2500)
    assert.ok(sent.length > 0, 'nothing sent after opting back in')
  } finally {
    await browser.close()
    srv.close()
  }
})
