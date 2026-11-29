// Press shots, step 2: a real Claude Code session, drawn by a real terminal.
//
//   python3 scripts/press/session.py …      records the session (every byte Claude Code drew)
//   node scripts/press/terminal.mjs [raw]   replays those bytes into xterm.js and photographs the
//                                           conversation: the question, the Clearlook tool calls
//                                           and the answer, exactly as the terminal showed them
import { chromium } from 'playwright-core'
import { readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const ROOT = path.resolve(HERE, '../..')
const RAW = path.resolve(process.argv[2] || path.join(HERE, '.out', 'session.raw'))
const OUT = path.join(HERE, '.out', 'shots', 'terminal.png')
const QUESTION = process.env.PRESS_QUESTION || 'Did my last deploy break anything?'
const COLS = 60 // as session.py records
const ROWS = 140
const POINTS = Number(process.env.PRESS_POINTS || 3) // the answer: its verdict and this many points
const mono = pathToFileURL(path.join(ROOT, 'node_modules/@fontsource-variable/geist-mono/files/geist-mono-latin-wght-normal.woff2')).href

const browser = await chromium.launch({ channel: 'chrome' })
const page = await browser.newPage({ viewport: { width: 900, height: 3400 }, deviceScaleFactor: 2 })
const PAGE = path.join(HERE, '.out', 'terminal.html')
writeFileSync(PAGE, `<!doctype html><html><head><meta charset="utf-8">
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/css/xterm.css">
<style>@font-face{font-family:'Geist Mono';src:url(${mono}) format('woff2');font-weight:100 900}
html,body{margin:0;background:#16181d}#t{padding:28px 30px}</style>
<script src="https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/lib/xterm.js"></script></head>
<body><div id="t"></div></body></html>`)
await page.goto(pathToFileURL(PAGE).href, { waitUntil: 'load' })
await page.evaluate(() => document.fonts.load("16px 'Geist Mono'"))
const raw = readFileSync(RAW).toString('base64')
const span = await page.evaluate(
  async ({ raw, COLS, ROWS, QUESTION, POINTS }) => {
    const term = new window.Terminal({
      cols: COLS, rows: ROWS, fontFamily: "'Geist Mono', ui-monospace, monospace", fontSize: 16, lineHeight: 1.28,
      allowProposedApi: true, scrollback: 5000, cursorStyle: 'bar', cursorInactiveStyle: 'none',
      theme: { background: '#16181d', foreground: '#d7dae0', cursor: '#16181d', cursorAccent: '#16181d' },
    })
    term.open(document.getElementById('t'))
    const bytes = Uint8Array.from(atob(raw), (c) => c.charCodeAt(0))
    await new Promise((r) => term.write(bytes, r))
    term.blur()
    // from the question to the last line with words on it
    const buf = term.buffer.active
    const line = (i) => buf.getLine(i)?.translateToString(true) ?? ''
    let from = -1
    for (let i = 0; i < buf.length; i++) if (line(i).includes(QUESTION)) from = i
    let to = from
    for (let i = from; i < buf.length; i++) {
      const t = line(i)
      // the answer is over at the "Sautéed for 35s" line, or the prompt box below it
      if (i > from + 1 && (/^\s*\S\s+\S+ for \d+(m \d+)?s\b/.test(t) || /^\s*[❯>]/.test(t) || t.includes('? for shortcuts'))) break
      if (t.trim()) to = i
    }
    // the answer: the last message Claude wrote (a line starting with its dot), to the end
    let answer = from
    for (let i = from + 1; i <= to; i++) if (/^\s*[●⏺]/.test(line(i))) answer = i
    // …through its first POINTS points: stop before the next point, or a heading after them
    let end = to
    let points = 0
    for (let i = answer + 1; i <= to; i++) {
      const t = line(i)
      if (/^\s*(-|\d+\.)\s/.test(t) && ++points > POINTS) {
        end = i - 1
        break
      }
      if (points >= 1 && /^\s*\S.*:\s*$/.test(t)) {
        end = i - 1
        break
      }
    }
    while (end > answer && !line(end).trim()) end--
    term.scrollToLine(from)
    return { from, to, answer, end, top: buf.viewportY } // it can't scroll past the last screen
  },
  { raw, COLS, ROWS, QUESTION, POINTS },
)
if (span.from < 0) throw new Error('the question is not in the recording')
if (span.to - span.from >= ROWS) throw new Error('the conversation is longer than the terminal; raise ROWS here and in session.py')
const screen = await page.evaluate(() => {
  const r = document.querySelector('.xterm-screen').getBoundingClientRect()
  return { x: r.x, y: r.y, w: r.width, h: r.height }
})
const rowH = screen.h / ROWS
// padding is kept under a row's height, so no part of the next line shows
const rowsClip = (a, b, pad) => ({ x: screen.x - pad, y: screen.y + (a - span.top) * rowH - 16, width: screen.w + 2 * pad, height: (b - a + 1) * rowH + 18 })
// the question and the work (every Clearlook call), then the answer on its own
await page.screenshot({ path: OUT, clip: rowsClip(span.from, span.answer - 1, 28) })
await page.screenshot({ path: OUT.replace('.png', '-answer.png'), clip: rowsClip(span.answer, span.end, 28) })
await browser.close()
console.log('terminal.png rows', span.from, '→', span.answer - 1, '; terminal-answer.png rows', span.answer, '→', span.end, 'of', span.to)
