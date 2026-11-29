/* ─────────────────────────────────────────────────────────
 * SINGLE SIGN-ON (PRD 17.2): any OIDC provider
 *   start      by email domain or provider id; Authorization Code
 *              flow with PKCE, state and nonce kept 10 minutes
 *   callback   redirect URL built from PUBLIC_URL only, never from
 *              request headers; the person is found by provider and
 *              subject, then by email, else made on the spot (just in
 *              time) with the role from the group rules
 *   secrets    client secrets are encrypted with SECRET_KEY (AES-GCM)
 *   enforce    "SSO only" needs an owner who has signed in with SSO,
 *              so a broken provider cannot lock everyone out (and the
 *              break-glass password still works for instance admins)
 * ───────────────────────────────────────────────────────── */
import { Hono, type Context } from 'hono'
import * as oidc from 'openid-client'
import { createCipheriv, createDecipheriv, createHash, randomBytes } from 'node:crypto'
import { postgres, valkey } from './db.ts'
import { config } from './config.ts'
import { audit, joinOrg, orgRole, startSession } from './auth.ts'

export const sso = new Hono()

const bad = (code: string, message: string, field?: string) => ({ code, message, ...(field ? { field } : {}) })
const CALLBACK = () => `${config.publicUrl}/api/auth/sso/callback`

/* ── secrets at rest ── */

const keyBytes = () => {
  const k = process.env.SECRET_KEY
  if (!k && config.env === 'production') throw new Error('Set SECRET_KEY (a long random string) to store SSO secrets.')
  return createHash('sha256').update(k ?? 'development-only-secret-key').digest()
}
const seal = (plain: string) => {
  const iv = randomBytes(12)
  const c = createCipheriv('aes-256-gcm', keyBytes(), iv)
  const body = Buffer.concat([c.update(plain, 'utf8'), c.final()])
  return Buffer.concat([iv, c.getAuthTag(), body])
}
const open = (box: Buffer) => {
  const d = createDecipheriv('aes-256-gcm', keyBytes(), box.subarray(0, 12))
  d.setAuthTag(box.subarray(12, 28))
  return Buffer.concat([d.update(box.subarray(28)), d.final()]).toString('utf8')
}

type Provider = { id: number; organisation_id: number; name: string; issuer: string; client_id: string; client_secret_enc: Buffer | null; domains: string[]; default_role: 'admin' | 'member'; role_rules: { claim: string; value: string; role: 'admin' | 'member' }[] }

const discovered = new Map<number, { at: number; cfg: oidc.Configuration }>()
async function configFor(p: Provider) {
  const hit = discovered.get(p.id)
  if (hit && Date.now() - hit.at < 3600_000) return hit.cfg
  const secret = p.client_secret_enc ? open(p.client_secret_enc) : undefined
  const cfg = await oidc.discovery(new URL(p.issuer), p.client_id, secret, secret ? oidc.ClientSecretPost(secret) : oidc.None())
  discovered.set(p.id, { at: Date.now(), cfg })
  return cfg
}

/* ── sign in ── */

sso.get('/api/auth/sso/start', async (c) => {
  const domain = (c.req.query('domain') ?? '').toLowerCase().trim()
  const pid = Number(c.req.query('provider') ?? 0)
  const r = await postgres().query<Provider>(
    pid ? `SELECT * FROM oidc_providers WHERE id = $1 AND enabled` : `SELECT * FROM oidc_providers WHERE enabled AND $1 = ANY(domains) ORDER BY id LIMIT 1`,
    [pid || domain],
  )
  if (!r.rowCount) return c.redirect(`${config.appUrl}/?sso=none${domain ? `&domain=${encodeURIComponent(domain)}` : ''}`)
  const p = r.rows[0]
  try {
    const cfg = await configFor(p)
    const verifier = oidc.randomPKCECodeVerifier()
    const state = oidc.randomState()
    const nonce = oidc.randomNonce()
    await valkey().set(`sso:${state}`, JSON.stringify({ provider: p.id, verifier, nonce }), 'EX', 600)
    const url = oidc.buildAuthorizationUrl(cfg, {
      redirect_uri: CALLBACK(),
      scope: 'openid email profile',
      code_challenge: await oidc.calculatePKCECodeChallenge(verifier),
      code_challenge_method: 'S256',
      state,
      nonce,
    })
    return c.redirect(url.href)
  } catch (e) {
    console.error('sso start failed', (e as Error).message)
    return c.redirect(`${config.appUrl}/?sso=unreachable`)
  }
})

sso.get('/api/auth/sso/callback', async (c) => {
  const state = c.req.query('state') ?? ''
  const saved = state ? await valkey().get(`sso:${state}`) : null
  if (!saved) return c.redirect(`${config.appUrl}/?sso=expired`)
  await valkey().del(`sso:${state}`)
  const { provider, verifier, nonce } = JSON.parse(saved) as { provider: number; verifier: string; nonce: string }
  const r = await postgres().query<Provider>(`SELECT * FROM oidc_providers WHERE id = $1 AND enabled`, [provider])
  const p = r.rows[0]
  if (!p) return c.redirect(`${config.appUrl}/?sso=none`)
  try {
    const cfg = await configFor(p)
    // the URL the provider sent us to, rebuilt on PUBLIC_URL (never trusting Host headers)
    const here = new URL(CALLBACK())
    here.search = new URL(c.req.url).search
    const tokens = await oidc.authorizationCodeGrant(cfg, here, { pkceCodeVerifier: verifier, expectedState: state, expectedNonce: nonce })
    const claims = tokens.claims()
    if (!claims) throw new Error('no id token')
    const sub = String(claims.sub)
    const email = String(claims.email ?? '').toLowerCase()
    const name = String(claims.name ?? [claims.given_name, claims.family_name].filter(Boolean).join(' ') ?? '').trim()
    if (!email) return c.redirect(`${config.appUrl}/?sso=no_email`)
    if (claims.email_verified === false) return c.redirect(`${config.appUrl}/?sso=unverified_email`)
    // the role the group rules give (the strongest one that matches)
    const values = (claim: string) => {
      const v = (claims as Record<string, unknown>)[claim]
      return Array.isArray(v) ? v.map(String) : v === undefined ? [] : [String(v)]
    }
    const role = p.role_rules.some((x) => x.role === 'admin' && values(x.claim).includes(x.value)) ? 'admin' : p.role_rules.some((x) => values(x.claim).includes(x.value)) ? 'member' : p.default_role
    const pg = await postgres().connect()
    let uid: number
    try {
      await pg.query('BEGIN')
      const known = await pg.query(`SELECT user_id FROM user_identities WHERE provider_id = $1 AND subject = $2`, [p.id, sub])
      if (known.rowCount) uid = Number(known.rows[0].user_id)
      else {
        const byEmail = await pg.query(`SELECT id FROM users WHERE email = $1`, [email])
        uid = byEmail.rowCount ? Number(byEmail.rows[0].id) : Number((await pg.query(`INSERT INTO users (email, name, email_verified_at) VALUES ($1, $2, now()) RETURNING id`, [email, name || null])).rows[0].id)
        await pg.query(`INSERT INTO user_identities (provider_id, subject, user_id) VALUES ($1, $2, $3)`, [p.id, sub, uid])
      }
      // join on first sign-in; never demote an existing owner through a rule
      const m = await pg.query(`SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = $1 AND m.organisation_id = $2`, [uid, p.organisation_id])
      if (!m.rowCount) await joinOrg(pg, uid, Number(p.organisation_id), role)
      else if (m.rows[0].name !== 'owner' && m.rows[0].name !== role && p.role_rules.length) await joinOrg(pg, uid, Number(p.organisation_id), role)
      await pg.query('COMMIT')
    } catch (e) {
      await pg.query('ROLLBACK')
      throw e
    } finally {
      pg.release()
    }
    await startSession(c, uid, 'sso')
    return c.redirect(`${config.appUrl}/`)
  } catch (e) {
    console.error('sso callback failed', (e as Error).message)
    audit('login_failed', { method: 'sso', provider_id: p.id })
    return c.redirect(`${config.appUrl}/?sso=failed`)
  }
})

/* ── admin: providers per organisation ── */

async function admin(c: Context, orgId: number) {
  const role = await orgRole(c.get('who'), orgId)
  return role === 'owner' || role === 'admin' ? role : null
}

const out = (p: Provider & { enabled: boolean; created_at: string }) => ({ id: Number(p.id), name: p.name, issuer: p.issuer, client_id: p.client_id, has_secret: !!p.client_secret_enc, domains: p.domains, default_role: p.default_role, role_rules: p.role_rules, enabled: p.enabled, created_at: p.created_at })

sso.get('/api/orgs/:oid/sso', async (c) => {
  const orgId = Number(c.req.param('oid'))
  if (!(await admin(c, orgId))) return c.json(bad('not_found', 'Not found.'), 404)
  const r = await postgres().query(`SELECT * FROM oidc_providers WHERE organisation_id = $1 ORDER BY id`, [orgId])
  const o = await postgres().query(`SELECT enforce_sso FROM organisations WHERE id = $1`, [orgId])
  return c.json({ providers: r.rows.map(out), enforce: o.rows[0]?.enforce_sso ?? false, callback: CALLBACK() })
})

const cleanRules = (x: unknown) =>
  (Array.isArray(x) ? x : [])
    .map((r) => ({ claim: String((r as Record<string, unknown>).claim ?? 'groups').slice(0, 60), value: String((r as Record<string, unknown>).value ?? '').slice(0, 200), role: (r as Record<string, unknown>).role === 'admin' ? 'admin' : 'member' }))
    .filter((r) => r.value)
    .slice(0, 50)

sso.post('/api/orgs/:oid/sso', async (c) => {
  const orgId = Number(c.req.param('oid'))
  if (!(await admin(c, orgId))) return c.json(bad('not_found', 'Not found.'), 404)
  const b = (await c.req.json().catch(() => ({}))) as { name?: string; issuer?: string; client_id?: string; client_secret?: string; domains?: string[]; default_role?: string; role_rules?: unknown }
  const name = String(b.name ?? '').trim().slice(0, 80)
  let issuer: URL
  try {
    issuer = new URL(String(b.issuer ?? '').trim())
    if (issuer.protocol !== 'https:' && !/^(localhost|127\.0\.0\.1)$/.test(issuer.hostname)) throw new Error()
  } catch {
    return c.json(bad('invalid_issuer', 'Enter the issuer address, starting with https://.', 'issuer'), 400)
  }
  const clientId = String(b.client_id ?? '').trim()
  if (!name || !clientId) return c.json(bad('missing_fields', 'Give the provider a name and its client ID.', !name ? 'name' : 'client_id'), 400)
  // check it answers before saving, so a typo shows now and not at someone's sign-in
  try {
    const secret = b.client_secret ? String(b.client_secret) : undefined
    await oidc.discovery(issuer, clientId, secret)
  } catch (e) {
    return c.json(bad('discovery_failed', `That issuer did not answer with an OpenID configuration (${(e as Error).message.slice(0, 120)}).`, 'issuer'), 400)
  }
  const domains = [...new Set((b.domains ?? []).map((d) => String(d).trim().toLowerCase().replace(/^@/, '')).filter((d) => /^[a-z0-9.-]+\.[a-z]{2,}$/.test(d)))].slice(0, 20)
  const r = await postgres().query(
    `INSERT INTO oidc_providers (organisation_id, name, issuer, client_id, client_secret_enc, domains, default_role, role_rules) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *`,
    [orgId, name, issuer.href.replace(/\/$/, ''), clientId, b.client_secret ? seal(String(b.client_secret)) : null, domains, b.default_role === 'admin' ? 'admin' : 'member', JSON.stringify(cleanRules(b.role_rules))],
  )
  audit('sso_provider_added', { organisation_id: orgId, provider_id: Number(r.rows[0].id), by: c.get('who').userId })
  return c.json(out(r.rows[0]))
})

sso.delete('/api/orgs/:oid/sso/:pid', async (c) => {
  const orgId = Number(c.req.param('oid'))
  if (!(await admin(c, orgId))) return c.json(bad('not_found', 'Not found.'), 404)
  const left = await postgres().query(`SELECT count(*) AS n FROM oidc_providers WHERE organisation_id = $1 AND enabled AND id <> $2`, [orgId, Number(c.req.param('pid'))])
  const o = await postgres().query(`SELECT enforce_sso FROM organisations WHERE id = $1`, [orgId])
  if (o.rows[0]?.enforce_sso && Number(left.rows[0].n) === 0) return c.json(bad('sso_enforced', 'Turn off "SSO only" before removing the last provider.'), 409)
  await postgres().query(`UPDATE oidc_providers SET enabled = false, updated_at = now() WHERE id = $1 AND organisation_id = $2`, [Number(c.req.param('pid')), orgId])
  discovered.delete(Number(c.req.param('pid')))
  audit('sso_provider_removed', { organisation_id: orgId, provider_id: Number(c.req.param('pid')), by: c.get('who').userId })
  return c.json({ ok: true })
})

/** "SSO only": needs a working provider and an owner who has signed in through it */
sso.patch('/api/orgs/:oid/sso', async (c) => {
  const orgId = Number(c.req.param('oid'))
  if ((await admin(c, orgId)) !== 'owner') return c.json(bad('forbidden', 'Only owners can change how everyone signs in.'), 403)
  const b = (await c.req.json().catch(() => ({}))) as { enforce?: boolean }
  if (b.enforce) {
    const ok = await postgres().query(
      `SELECT 1 FROM memberships m JOIN roles r ON r.id = m.role_id JOIN user_identities i ON i.user_id = m.user_id JOIN oidc_providers p ON p.id = i.provider_id AND p.enabled AND p.organisation_id = m.organisation_id
        WHERE m.organisation_id = $1 AND r.name = 'owner' LIMIT 1`,
      [orgId],
    )
    if (!ok.rowCount) return c.json(bad('owner_without_sso', 'An owner has to sign in with SSO once first, so a broken provider cannot lock everyone out.'), 409)
  }
  await postgres().query(`UPDATE organisations SET enforce_sso = $2, updated_at = now() WHERE id = $1`, [orgId, !!b.enforce])
  audit('sso_enforce_changed', { organisation_id: orgId, enforce: !!b.enforce, by: c.get('who').userId })
  return c.json({ ok: true })
})
