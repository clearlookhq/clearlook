// Runs the built JavaScript (npm test builds first) outside a phone: Capacitor says "web" there,
// so this checks the polite answers and the shared link helpers. The native parts need a phone.
import { register } from 'node:module'
import test from 'node:test'
import assert from 'node:assert/strict'

register('./resolve.mjs', import.meta.url)
const { Clearlook, ClearlookLinks } = await import('../dist/esm/index.js')

test('web: install result is unavailable with a reason and a message', async () => {
  const r = await ClearlookLinks.getInstallResult()
  assert.equal(r.status, 'unavailable')
  assert.equal(r.reason, 'web')
  assert.match(r.message, /phone/)
})

test('web: createLink gives the long link, invites give null', async () => {
  const url = await ClearlookLinks.createLink({ domain: 'go.example.com', link: 'https://example.com/p/42', utm: { source: 'app' } })
  assert.equal(url, 'https://go.example.com/?link=https%3A%2F%2Fexample.com%2Fp%2F42&utm_source=app')
  assert.equal(await ClearlookLinks.createInviteLink({ domain: 'go.example.com', link: 'https://example.com/invite' }), null)
})

test('web: no opening link', async () => {
  assert.equal(await ClearlookLinks.getInitialLink(), null)
  assert.deepEqual(await ClearlookLinks.getLatestReferringParams(), { '+clicked_branch_link': false })
})

test('bad input never throws', async () => {
  assert.equal(await ClearlookLinks.createLink(undefined), '')
  assert.equal(await ClearlookLinks.buildShortLink(undefined), '')
  assert.equal(await ClearlookLinks.buildLink(null), '')
  Clearlook.init('not a key')
  Clearlook.track('x')
  Clearlook.setUserId('u1')
  ClearlookLinks.qualifyReferral()
  assert.equal(await Clearlook.isOptedOut(), false)
})

test('Firebase Auth links are not ours', () => {
  assert.equal(ClearlookLinks.isAuthLink('https://app.example.com/__/auth/action?mode=signIn'), true)
  assert.equal(ClearlookLinks.isAuthLink('https://go.example.com/sale'), false)
})

test('buildShortLink takes the Firebase object', async () => {
  const url = await ClearlookLinks.buildShortLink({ link: 'https://example.com/p/1', domainUriPrefix: 'https://go.example.com', android: { packageName: 'com.example' }, analytics: { campaign: 'spring' } })
  assert.equal(url, 'https://go.example.com/?link=https%3A%2F%2Fexample.com%2Fp%2F1&apn=com.example&utm_campaign=spring')
})
