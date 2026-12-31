const test = require('node:test')
const assert = require('node:assert')
const { parseStack } = require('../lib/stack')
const { contactChannel } = require('../lib/channel')
const { Fallback } = require('../lib/fallback')

test('Hermes and JSC stacks', () => {
  const h = parseStack(`Error: Basket is empty
    at pay (address at index.android.bundle:1:23456)
    at anonymous (/data/user/0/com.shop/files/index.android.bundle:1:999)
    at apply (native)`)
  assert.deepStrictEqual(h[0], { module: '', function: 'pay', file: 'index.android.bundle', line: 1, column: 23456, in_app: true })
  assert.strictEqual(h[1].file, 'index.android.bundle')
  const j = parseStack('pay@http://localhost:8081/index.bundle:10:5\n@[native code]')
  assert.strictEqual(j[0].function, 'pay')
  assert.strictEqual(j[0].file, 'index.bundle')
})

test('contact channels', () => {
  assert.strictEqual(contactChannel('https://wa.me/2348012345678'), 'whatsapp')
  assert.strictEqual(contactChannel('tel:+234'), 'phone')
  assert.strictEqual(contactChannel('mailto:a@b.c'), 'email')
  assert.strictEqual(contactChannel('https://t.me/x'), 'telegram')
  assert.strictEqual(contactChannel('https://example.com/wa.me'), null)
})

test('Expo Go sender: schema, contact keeps the channel only, 401 pauses', async () => {
  const sent = []
  let status = 202
  global.fetch = async (url, init) => { sent.push({ url, init }); return { status, headers: { get: () => null } } }
  const f = new Fallback('pk_live_x', 'https://app.clearlook.dev/', 'host.exp.Exponent', 'android', 'react-native/1.0.0')
  f.screenView('Checkout')
  f.screenView('Checkout') // once only
  f.contact('https://wa.me/2348012345678?text=hello')
  f.track('order_placed', { value: 5000 })
  await f.flush()
  assert.strictEqual(sent.length, 1)
  assert.strictEqual(sent[0].url, 'https://app.clearlook.dev/api/mobile/v1/batch')
  assert.strictEqual(sent[0].init.headers['X-Clearlook-Sdk'], 'react-native/1.0.0+android/js')
  const body = JSON.parse(sent[0].init.body)
  assert.strictEqual(body.events.length, 3)
  const contact = body.events.find((e) => e.event === '$contact')
  assert.deepStrictEqual(contact.props, { channel: 'whatsapp', screen: 'Checkout' })
  assert.ok(!sent[0].init.body.includes('2348012345678'))
  status = 401
  f.track('x'); await f.flush()
  f.track('y'); await f.flush()
  assert.strictEqual(sent.length, 2) // paused after the 401
})

const { Links, buildLongLink, isAuthLink, LAUNCH_WINDOW_MS, DEDUPE_MS } = require('../lib/links')

test('long links: the same bytes as the Android and iOS SDKs', () => {
  assert.strictEqual(
    buildLongLink({ domain: 'go.shop.example', link: 'https://shop.example/product/42?size=9', androidPackage: 'com.shop.app', appStoreId: '1234567890', skipPreview: true, title: 'New shoes', utm: { source: 'app', utm_medium: 'share' } }),
    'https://go.shop.example/?link=https%3A%2F%2Fshop.example%2Fproduct%2F42%3Fsize%3D9&apn=com.shop.app&isi=1234567890&efr=1&st=New+shoes&utm_source=app&utm_medium=share',
  )
  assert.strictEqual(buildLongLink({ domain: 'https://go.shop.example/', link: 'x' }), 'https://go.shop.example/?link=x')
  assert.ok(isAuthLink('https://go.shop.example/__/auth/action?mode=signIn'))
  assert.ok(!isAuthLink('https://go.shop.example/shoes'))
})

test('links: the opening link, later links, auth links left alone, the long form when offline', async () => {
  const handled = []
  const native = {
    handleLink: async (u) => { handled.push(u); return { linkId: 'lnk_1', url: 'https://shop.example/p', path: u.endsWith('2') ? '/two' : '/p', utm: { source: 'ig' }, campaign: '', deferred: false } },
    getInitialLink: () => new Promise((r) => setTimeout(() => r(null), 10)),
    createLink: async () => { throw new Error('offline') },
  }
  let onUrl
  const linking = { getInitialURL: async () => 'https://go.shop.example/shoes', addEventListener: (_t, cb) => { onUrl = cb; return { remove() {} } } }
  const l = new Links(() => native)
  const seen = []
  const stop = l.onLink((x) => seen.push(x.path))
  l.start(linking, (f, ms) => setTimeout(f, ms).unref())
  const first = await l.getInitialLink()
  assert.strictEqual(first.path, '/p')
  assert.deepStrictEqual(first.utm, { source: 'ig' })
  onUrl({ url: 'https://go.shop.example/__/auth/action' })
  onUrl({ url: 'https://go.shop.example/shoes2' })
  await new Promise((r) => setTimeout(r, 20))
  assert.deepStrictEqual(seen, ['/p', '/two'])
  assert.deepStrictEqual(handled, ['https://go.shop.example/shoes', 'https://go.shop.example/shoes2'])
  stop()
  assert.strictEqual(await l.getInitialLink(), first)
  assert.ok((await l.createLink({ domain: 'go.shop.example', link: 'https://shop.example/a' })).startsWith('https://go.shop.example/?link='))
  assert.strictEqual(LAUNCH_WINDOW_MS, 6000)
})

test('links: no link and no native answer settles null', async () => {
  const l = new Links(() => ({ getInitialLink: async () => null }))
  l.start({ getInitialURL: async () => null, addEventListener() {} }, (f, ms) => setTimeout(f, ms).unref())
  assert.strictEqual(await l.getInitialLink(), null)
})

test('links: the referral kit goes through the native SDK and never throws', async () => {
  const calls = []
  const l = new Links(() => ({
    inviteLink: async (long) => { calls.push(['inviteLink', long]); return 'https://go.shop.example/~rabc' },
    qualifyReferral: (e) => calls.push(['qualifyReferral', e]),
  }))
  assert.strictEqual(await l.createInviteLink({ domain: 'go.shop.example', link: 'https://shop.example/invite', title: 'Join' }), 'https://go.shop.example/~rabc')
  assert.ok(calls[0][1].includes('link=https%3A%2F%2Fshop.example%2Finvite') && calls[0][1].includes('st=Join'))
  l.qualifyReferral()
  assert.deepStrictEqual(calls[1], ['qualifyReferral', 'signup'])
  // offline or no native side: null, not a plain link that wouldn't be credited
  const off = new Links(() => ({ inviteLink: async () => { throw new Error('offline') }, qualifyReferral: () => { throw new Error('x') } }))
  assert.strictEqual(await off.createInviteLink({ domain: 'go.shop.example', link: 'https://shop.example/invite' }), null)
  off.qualifyReferral('signup')
  assert.strictEqual(await new Links(() => undefined).createInviteLink({ domain: 'go.shop.example', link: 'https://shop.example/invite' }), null)
})

test('getInstallResult: every answer, and never a throw (DL-24)', async () => {
  let answer
  const l = new Links(() => ({ installResult: async () => answer }))
  answer = { status: 'attributed', link: { linkId: 'lnk_9', url: 'https://shop.example/p/9', path: '/p/9', utm: { source: 'ig' }, campaign: 'drop', deferred: true } }
  const a = await l.getInstallResult()
  assert.strictEqual(a.status, 'attributed')
  assert.strictEqual(a.link.path, '/p/9')
  assert.strictEqual(a.link.deferred, true)
  answer = { status: 'organic' }
  assert.deepStrictEqual(await l.getInstallResult(), { status: 'organic' })
  answer = { status: 'unavailable', reason: 'simulator', message: 'This is the iOS Simulator.' }
  assert.deepStrictEqual(await l.getInstallResult(), { status: 'unavailable', reason: 'simulator', message: 'This is the iOS Simulator.' })
  answer = 'nonsense'
  assert.strictEqual((await l.getInstallResult()).reason, 'not_started')
  assert.strictEqual((await new Links(() => undefined).getInstallResult()).reason, 'not_started')
  assert.strictEqual((await new Links(() => ({ installResult: () => { throw new Error('boom') } })).getInstallResult()).reason, 'not_started')
  assert.strictEqual((await new Links(() => ({ installResult: async () => { throw new Error('boom') } })).getInstallResult()).reason, 'not_started')
})

test('the same link twice within 2 seconds (Linking and the SDK both firing) is handled once (DL-24)', async () => {
  let now = 1000
  let onUrl
  const native = { handleLink: async (u) => ({ linkId: u.endsWith('6') ? 'lnk_6' : 'lnk_5', url: u, path: u.endsWith('6') ? '/p/6' : '/p/5' }), getInitialLink: async () => null }
  const linking = { getInitialURL: async () => null, addEventListener: (_t, cb) => { onUrl = cb } }
  const l = new Links(() => native, () => {}, () => now)
  const seen = []
  l.onLink((x) => seen.push(x.path))
  l.start(linking, (f, ms) => setTimeout(f, ms).unref())
  const tick = () => new Promise((r) => setTimeout(r, 5))
  onUrl({ url: 'https://go.shop.example/five' }); await tick()
  now += 300
  onUrl({ url: 'https://go.shop.example/five' }); await tick() // dropped
  now += 1600
  onUrl({ url: 'https://go.shop.example/five' }); await tick() // still within 2 s of the last
  onUrl({ url: 'https://go.shop.example/p6' }); await tick()
  now += DEDUPE_MS + 1000
  onUrl({ url: 'https://go.shop.example/five' }); await tick() // tapped again later
  assert.deepStrictEqual(seen, ['/p/5', '/p/6', '/p/5'])
})

test('WhatsApp share', () => {
  const { whatsAppShareUrl } = require('../lib/links')
  assert.strictEqual(whatsAppShareUrl('https://go.shop.example/shoes', 'New shoes', '+234 801 234 5678'), 'https://wa.me/2348012345678?text=New%20shoes%0Ahttps%3A%2F%2Fgo.shop.example%2Fshoes%3Fwa%3D1')
  assert.strictEqual(new URL(whatsAppShareUrl('https://go.shop.example/s', 'Get it: {link} now')).searchParams.get('text'), 'Get it: https://go.shop.example/s?wa=1 now')
})

test('moved from Branch: branchParams, branchSubscribe gives the first link once', async () => {
  const { branchParams } = require('../lib/links')
  const p = branchParams({ linkId: 'lnk_9', url: 'https://shop.example/product/42?coupon=SPRING&n=a+b', path: '/product/42?coupon=SPRING', utm: { source: 'instagram', medium: 'social', campaign: 'spring' }, campaign: '', deferred: true })
  assert.strictEqual(p['+clicked_branch_link'], true)
  assert.strictEqual(p['+is_first_session'], true)
  assert.strictEqual(p['$deeplink_path'], 'product/42')
  assert.strictEqual(p.coupon, 'SPRING')
  assert.strictEqual(p.n, 'a b')
  assert.strictEqual(p['~campaign'], 'spring')
  assert.strictEqual(p['~channel'], 'instagram')
  assert.strictEqual(p['~feature'], 'social')

  const native = {
    handleLink: async (u) => ({ linkId: u.endsWith('2') ? 'lnk_2' : 'lnk_1', url: 'https://shop.example' + (u.endsWith('2') ? '/two' : '/one'), path: u.endsWith('2') ? '/two' : '/one', deferred: false }),
    getInitialLink: async () => null,
  }
  let onUrl
  const linking = { getInitialURL: async () => 'https://go.shop.example/one', addEventListener: (_t, cb) => { onUrl = cb } }
  const l = new Links(() => native)
  l.start(linking, (f, ms) => setTimeout(f, ms).unref())
  await l.getInitialLink()
  const got = []
  const stop = l.branchSubscribe(({ error, params, uri }) => got.push([error, params['$deeplink_path'], uri]))
  await new Promise((r) => setTimeout(r, 5))
  onUrl({ url: 'https://go.shop.example/x2' })
  await new Promise((r) => setTimeout(r, 5))
  stop()
  assert.deepStrictEqual(got, [[null, 'one', 'https://shop.example/one'], [null, 'two', 'https://shop.example/two']])
  assert.strictEqual((await l.getLatestReferringParams())['$deeplink_path'], 'one')
})

test('moved from Firebase: buildShortLink parameters become the same long link', () => {
  const { fromFirebase } = require('../lib/links')
  const long = buildLongLink(fromFirebase({
    link: 'https://shop.example/product/42',
    domainUriPrefix: 'https://go.shop.example',
    android: { packageName: 'com.shop.app', minimumVersion: '30' },
    ios: { bundleId: 'com.shop.app', appStoreId: '1234567890' },
    social: { title: 'Shoes', descriptionText: 'Size 9' },
    analytics: { source: 'app', medium: 'share' },
    navigation: { forcedRedirectEnabled: true },
  }))
  assert.strictEqual(long, 'https://go.shop.example/?link=https%3A%2F%2Fshop.example%2Fproduct%2F42&apn=com.shop.app&amv=30&ibi=com.shop.app&isi=1234567890&efr=1&st=Shoes&sd=Size+9&utm_medium=share&utm_source=app')
})
