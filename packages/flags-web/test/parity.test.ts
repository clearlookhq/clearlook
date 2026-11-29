import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { bucket, evaluate, murmur3 } from '../src/eval.ts'

const dir = new URL('../../../internal/flags/testdata/', import.meta.url)

test('published MurmurHash3 values', () => {
  assert.equal(murmur3('', 0), 0)
  assert.equal(murmur3('', 1), 0x514e28b7)
  assert.equal(murmur3('hello', 0), 0x248bfa47)
  assert.equal(murmur3('The quick brown fox jumps over the lazy dog', 0), 0x2e4ff723)
})

test('the shared hash vectors match the server', () => {
  const vs = JSON.parse(readFileSync(new URL('hash_vectors.json', dir), 'utf8')) as { salt: string; unit: string; seed: number; bucket: number }[]
  assert.ok(vs.length >= 1000)
  for (const v of vs) assert.equal(bucket(v.salt, v.unit, v.seed), v.bucket, JSON.stringify(v))
})

test('every evaluation case matches the server', () => {
  const f = JSON.parse(readFileSync(new URL('eval_cases.json', dir), 'utf8'))
  let n = 0
  for (const c of f.cases) {
    for (const [key, [variant, reason]] of Object.entries(c.want as Record<string, [string, string]>)) {
      const r = evaluate(f.ruleset, key, { ...c.context, now: c.now })
      assert.equal(`${r.variant}/${r.reason}`, `${variant}/${reason}`, `${key} ${JSON.stringify(c.context)}`)
      n++
    }
  }
  assert.ok(n > 2000, `${n} cases`)
})
