/* ─────────────────────────────────────────────────────────
 * SIGN-IN, SESSIONS AND ACCESS (PRD 17.2, 17.3, 17.5)
 *
 *   passwords   Argon2id, at least 12 characters; 5 failed tries per
 *               15 minutes per account and per address, then a
 *               15-minute lock
 *   sessions    an opaque token in an HttpOnly, SameSite=Lax cookie;
 *               only its SHA-256 is stored; idle 14 days, absolute 30
 *   keys        Bearer pat_ (a person's, narrowed by scopes and
 *               projects) or svc_ (a service's, no person)
 *   access      every /api route needs a session or a key; project
 *               routes need a role on that project; a project you
 *               cannot see answers 404, never 403
 *   break glass BREAK_GLASS_PASSWORD lets an instance admin sign in
 *               with a password even when SSO is enforced
 * ───────────────────────────────────────────────────────── */
import { Hono, type Context, type MiddlewareHandler } from 'hono'
import { deleteCookie, getCookie, setCookie } from 'hono/cookie'
import { hash, verify } from '@node-rs/argon2'
import { createHash, randomBytes, timingSafeEqual } from 'node:crypto'
import nodemailer from 'nodemailer'
import { postgres } from './db.ts'
import { config } from './config.ts'

export type ProjectRole = 'admin' | 'editor' | 'viewer'
export type Who = {
  userId: number | null
  email: string
  name: string | null
  admin: boolean
  via: 'session' | 'personal' | 'service'
  /** for keys: what the key may do, and where */
  scopes: string[] | null
  keyProjects: number[] | null
  keyOrg: number | null
  sessionId?: Buffer
}

declare module 'hono' {
  interface ContextVariableMap {
    who: Who
    role: ProjectRole
  }
}

export const COOKIE = 'pp_session'
const IDLE_DAYS = Number(process.env.SESSION_IDLE_DAYS ?? 14)
const ABSOLUTE_DAYS = Number(process.env.SESSION_ABSOLUTE_DAYS ?? 30)
const sha = (s: string) => createHash('sha256').update(s).digest()
const token = (n = 32) => randomBytes(n).toString('base64url')
const bad = (code: string, message: string, field?: string) => ({ code, message, ...(field ? { field } : {}) })
const ipOf = (c: Context) => (c.req.header('x-forwarded-for')?.split(',')[0].trim() || c.req.header('x-real-ip') || 'local').slice(0, 64)
const EMAIL = /^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/

export const hashPassword = (p: string) => hash(p, { algorithm: 2 /* argon2id */, memoryCost: 19456, timeCost: 2, parallelism: 1 })
const passwordProblem = (p: unknown) => (typeof p !== 'string' || p.length < 12 ? 'Use at least 12 characters.' : p.length > 256 ? 'Use at most 256 characters.' : null)

/* ── mail: real when SMTP_URL is set; otherwise the link goes to the server log ── */

export async function sendMail(to: string, subject: string, text: string) {
  if (!config.smtpUrl) {
    console.log(`\n[mail] to ${to}: ${subject}\n${text}\n`)
    return
  }
  await nodemailer.createTransport(config.smtpUrl).sendMail({ from: config.smtpFrom, to, subject, text })
}

async function oneTimeLink(kind: 'verify' | 'reset' | 'invite', fields: { userId?: number; email: string; orgId?: number; orgRole?: string; projectRoles?: Record<string, string>; invitedBy?: number }, hours: number) {
  const t = token()
  await postgres().query(
    `INSERT INTO auth_tokens (token_hash, kind, user_id, email, organisation_id, org_role, project_roles, invited_by, expires_at)
     VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now() + make_interval(hours => $9))`,
    [sha(t), kind, fields.userId ?? null, fields.email, fields.orgId ?? null, fields.orgRole ?? null, JSON.stringify(fields.projectRoles ?? {}), fields.invitedBy ?? null, hours],
  )
  return t
}
export { oneTimeLink }

/* ── sessions ─────────────────────────────────────────── */

export async function startSession(c: Context, userId: number, method: 'password' | 'sso' | 'break_glass') {
  const t = token()
  await postgres().query(
    `INSERT INTO sessions (id, user_id, ip, user_agent, method, expires_at) VALUES ($1, $2, $3, $4, $5, now() + make_interval(days => $6))`,
    [sha(t), userId, ipOf(c), (c.req.header('user-agent') ?? '').slice(0, 300), method, ABSOLUTE_DAYS],
  )
  await postgres().query(`UPDATE users SET last_login_at = now() WHERE id = $1`, [userId])
  setCookie(c, COOKIE, t, { httpOnly: true, sameSite: 'Lax', secure: config.publicUrl.startsWith('https'), path: '/', maxAge: ABSOLUTE_DAYS * 86400 })
  audit('login', { user_id: userId, method, ip: ipOf(c) })
}

/** structured audit lines from v0.1, so history exists before the audit log screen (PRD 17.4) */
export function audit(action: string, fields: Record<string, unknown>) {
  console.log(JSON.stringify({ audit: true, time: new Date().toISOString(), action, ...fields }))
}

async function fromSession(c: Context): Promise<Who | null> {
  const t = getCookie(c, COOKIE)
  if (!t || t.length > 100) return null
  const id = sha(t)
  const r = await postgres().query(
    `SELECT s.id, s.last_seen_at, u.id AS uid, u.email, u.name, u.is_instance_admin FROM sessions s JOIN users u ON u.id = s.user_id
      WHERE s.id = $1 AND s.revoked_at IS NULL AND s.expires_at > now() AND s.last_seen_at > now() - make_interval(days => $2)`,
    [id, IDLE_DAYS],
  )
  const row = r.rows[0]
  if (!row) return null
  // touch at most once a minute
  if (Date.now() - new Date(row.last_seen_at).getTime() > 60_000) postgres().query(`UPDATE sessions SET last_seen_at = now() WHERE id = $1`, [id]).catch(() => {})
  return { userId: Number(row.uid), email: row.email, name: row.name, admin: row.is_instance_admin, via: 'session', scopes: null, keyProjects: null, keyOrg: null, sessionId: id }
}

async function fromKey(c: Context): Promise<Who | null> {
  const h = c.req.header('authorization') ?? ''
  const m = /^Bearer\s+((pat|svc)_[A-Za-z0-9_-]{20,80})$/.exec(h)
  if (!m) return null
  const r = await postgres().query(
    `SELECT k.id, k.kind, k.scopes, k.project_ids, k.project_id, k.organisation_id, u.id AS uid, u.email, u.name, u.is_instance_admin
       FROM api_keys k LEFT JOIN users u ON u.id = k.created_by
      WHERE k.key_hash = $1 AND k.kind IN ('personal','service') AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > now())`,
    [sha(m[1])],
  )
  const k = r.rows[0]
  if (!k) return null
  postgres().query(`UPDATE api_keys SET last_used_at = now() WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, [k.id]).catch(() => {})
  const projects = k.project_ids ? (k.project_ids as string[]).map(Number) : k.project_id ? [Number(k.project_id)] : null
  if (k.kind === 'personal') return { userId: Number(k.uid), email: k.email, name: k.name, admin: k.is_instance_admin, via: 'personal', scopes: k.scopes, keyProjects: projects, keyOrg: null }
  return { userId: null, email: '', name: null, admin: false, via: 'service', scopes: k.scopes, keyProjects: projects, keyOrg: k.organisation_id ? Number(k.organisation_id) : null }
}

/* ── roles ────────────────────────────────────────────── */

const RANK: Record<ProjectRole, number> = { viewer: 1, editor: 2, admin: 3 }
const capByScopes = (role: ProjectRole, scopes: string[] | null): ProjectRole | null => {
  if (!scopes) return role
  if (scopes.includes('settings:write')) return role
  const writes = scopes.some((s) => s.endsWith(':write') || s === '*')
  const reads = scopes.some((s) => s.endsWith(':read'))
  const cap: ProjectRole | null = writes ? 'editor' : reads ? 'viewer' : null
  return cap ? (RANK[cap] < RANK[role] ? cap : role) : null
}

/** what a person or key may do on a project, or null when they cannot see it */
export async function projectRole(who: Who, projectId: number): Promise<ProjectRole | null> {
  if (who.keyProjects && !who.keyProjects.includes(projectId)) return null
  if (who.via === 'service') {
    const p = await postgres().query(`SELECT organisation_id FROM projects WHERE id = $1`, [projectId])
    if (!p.rowCount) return null
    if (!who.keyProjects && Number(p.rows[0].organisation_id) !== who.keyOrg) return null
    return capByScopes('admin', who.scopes)
  }
  const r = await postgres().query(
    `SELECT p.default_member_role, r.name AS org_role, pr.role AS project_role
       FROM projects p
       LEFT JOIN memberships m ON m.organisation_id = p.organisation_id AND m.user_id = $2
       LEFT JOIN roles r ON r.id = m.role_id
       LEFT JOIN project_roles pr ON pr.project_id = p.id AND pr.user_id = $2
      WHERE p.id = $1`,
    [projectId, who.userId],
  )
  const row = r.rows[0]
  if (!row) return null
  let role: ProjectRole | null = null
  if (who.admin || row.org_role === 'owner' || row.org_role === 'admin') role = 'admin'
  else if (row.org_role === 'member') role = (row.project_role as ProjectRole | null) ?? (row.default_member_role === 'none' ? null : (row.default_member_role as ProjectRole))
  return role ? capByScopes(role, who.scopes) : null
}

/** the organisation role, for member and settings screens */
export async function orgRole(who: Who, orgId: number): Promise<'owner' | 'admin' | 'member' | null> {
  if (who.via === 'service') return who.keyOrg === orgId && who.scopes?.includes('members:write') ? 'admin' : null
  if (who.admin) return 'owner'
  const r = await postgres().query(`SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = $1 AND m.organisation_id = $2`, [who.userId, orgId])
  return (r.rows[0]?.name as 'owner' | 'admin' | 'member' | undefined) ?? null
}

/* ── middleware ───────────────────────────────────────── */

const OPEN = [/^\/api\/bootstrap$/, /^\/api\/setup$/, /^\/api\/auth\/(login|logout|signup|forgot|reset|verify|invite-info|sso\/.*)$/]

/** every /api route: a session or a key, or 401 */
export const requireAuth: MiddlewareHandler = async (c, next) => {
  if (OPEN.some((r) => r.test(c.req.path))) return next()
  const who = (await fromKey(c)) ?? (await fromSession(c))
  if (!who) return c.json(bad('signed_out', 'Sign in to continue.'), 401)
  c.set('who', who)
  return next()
}

/** what each project route needs: reading needs viewer, changing needs editor, settings and keys need admin */
function needed(method: string, path: string): ProjectRole {
  if (/\/(keys|members|settings)(\/|$)/.test(path)) return method === 'GET' ? 'viewer' : 'admin'
  if (method === 'GET' || /\/query$/.test(path) || /\/persons\/link-preview$/.test(path)) return 'viewer'
  return 'editor'
}

export const projectGuard: MiddlewareHandler = async (c, next) => {
  const m = /^\/api\/projects\/(\d+)(\/.*)?$/.exec(c.req.path)
  if (!m) return next()
  const who = c.get('who')
  const role = await projectRole(who, Number(m[1]))
  // a project you cannot see does not exist, as far as you can tell
  if (!role) return c.json(bad('not_found', 'That project does not exist.'), 404)
  const need = needed(c.req.method, c.req.path)
  if (RANK[role] < RANK[need]) return c.json(bad('forbidden', need === 'admin' ? 'Only project admins can change this.' : 'Viewers can look but not change things. Ask an admin for editor access.'), 403)
  c.set('role', role)
  return next()
}

/* ── routes ───────────────────────────────────────────── */

export const auth = new Hono()

async function tooManyTries(email: string, ip: string) {
  const r = await postgres().query(
    `SELECT count(*) FILTER (WHERE email = $1) AS by_email, count(*) FILTER (WHERE ip = $2) AS by_ip, max(at) AS last
       FROM login_attempts WHERE NOT ok AND at > now() - interval '15 minutes' AND (email = $1 OR ip = $2)`,
    [email, ip],
  )
  const row = r.rows[0]
  if (Number(row.by_email) < 5 && Number(row.by_ip) < 5) return null
  const mins = Math.max(1, Math.ceil((new Date(row.last).getTime() + 15 * 60_000 - Date.now()) / 60_000))
  return mins
}

auth.post('/api/auth/login', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { email?: string; password?: string }
  const email = String(b.email ?? '').trim().toLowerCase()
  const password = String(b.password ?? '')
  const ip = ipOf(c)
  if (!email || !password) return c.json(bad('missing_fields', 'Enter your email and password.'), 400)
  const locked = await tooManyTries(email, ip)
  if (locked) return c.json(bad('locked', `Too many tries. Try again in ${locked} ${locked === 1 ? 'minute' : 'minutes'}.`), 429)
  const r = await postgres().query(
    `SELECT u.id, u.password_hash, u.is_instance_admin,
            bool_or(o.enforce_sso) AS sso_only
       FROM users u LEFT JOIN memberships m ON m.user_id = u.id LEFT JOIN organisations o ON o.id = m.organisation_id
      WHERE u.email = $1 GROUP BY u.id`,
    [email],
  )
  const u = r.rows[0]
  const glass = process.env.BREAK_GLASS_PASSWORD
  const viaGlass = !!(u?.is_instance_admin && glass && glass.length >= 16 && password.length === glass.length && timingSafeEqual(Buffer.from(password), Buffer.from(glass)))
  const ok = viaGlass || (u?.password_hash ? await verify(u.password_hash, password).catch(() => false) : false)
  await postgres().query(`INSERT INTO login_attempts (email, ip, ok) VALUES ($1, $2, $3)`, [email, ip, ok])
  if (!ok) {
    audit('login_failed', { email, ip })
    return c.json(bad('wrong_password', 'That email and password do not match.'), 401)
  }
  if (u.sso_only && !viaGlass) return c.json(bad('sso_required', 'Your organisation signs in with single sign-on. Use "Continue with SSO".'), 403)
  await startSession(c, Number(u.id), viaGlass ? 'break_glass' : 'password')
  return c.json({ ok: true })
})

auth.post('/api/auth/logout', async (c) => {
  const t = getCookie(c, COOKIE)
  if (t) await postgres().query(`UPDATE sessions SET revoked_at = now() WHERE id = $1`, [sha(t)])
  deleteCookie(c, COOKIE, { path: '/' })
  return c.json({ ok: true })
})

/** sign up: only with an invitation (the first account is made by setup) */
auth.post('/api/auth/signup', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { invite?: string; name?: string; password?: string }
  const problem = passwordProblem(b.password)
  if (problem) return c.json(bad('weak_password', problem, 'password'), 400)
  const t = await postgres().query(`SELECT * FROM auth_tokens WHERE token_hash = $1 AND kind = 'invite' AND used_at IS NULL AND expires_at > now()`, [sha(String(b.invite ?? ''))])
  const inv = t.rows[0]
  if (!inv) return c.json(bad('invite_expired', 'This invitation has expired or was used. Ask for a new one.'), 400)
  const pg = await postgres().connect()
  try {
    await pg.query('BEGIN')
    const existing = await pg.query(`SELECT id FROM users WHERE email = $1`, [inv.email])
    let uid: number
    if (existing.rowCount) uid = Number(existing.rows[0].id)
    else uid = Number((await pg.query(`INSERT INTO users (email, name, password_hash, email_verified_at) VALUES ($1, $2, $3, now()) RETURNING id`, [inv.email, String(b.name ?? '').trim().slice(0, 120) || null, await hashPassword(b.password!)])).rows[0].id)
    await joinOrg(pg, uid, Number(inv.organisation_id), inv.org_role, inv.project_roles)
    await pg.query(`UPDATE auth_tokens SET used_at = now() WHERE token_hash = $1`, [inv.token_hash])
    await pg.query('COMMIT')
    audit('member_joined', { user_id: uid, organisation_id: Number(inv.organisation_id), role: inv.org_role })
    await startSession(c, uid, 'password')
    return c.json({ ok: true })
  } catch (e) {
    await pg.query('ROLLBACK')
    throw e
  } finally {
    pg.release()
  }
})

export async function joinOrg(pg: { query: (q: string, v?: unknown[]) => Promise<{ rows: Record<string, unknown>[] }> }, userId: number, orgId: number, role: string, projectRoles: Record<string, string> = {}) {
  const rid = (await pg.query(`SELECT id FROM roles WHERE organisation_id IS NULL AND name = $1`, [role])).rows[0].id
  await pg.query(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES ($1, $2, $3) ON CONFLICT (user_id, organisation_id) DO UPDATE SET role_id = EXCLUDED.role_id, updated_at = now()`, [userId, orgId, rid])
  for (const [pid, r] of Object.entries(projectRoles ?? {}))
    if (['admin', 'editor', 'viewer'].includes(r)) await pg.query(`INSERT INTO project_roles (project_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role, updated_at = now()`, [Number(pid), userId, r])
}

/** what an invitation is for, so the join page can say it */
auth.get('/api/auth/invite-info', async (c) => {
  const r = await postgres().query(
    `SELECT t.email, o.name AS org, u.name AS inviter, u.email AS inviter_email, (SELECT count(*) FROM users x WHERE x.email = t.email) AS has_account
       FROM auth_tokens t JOIN organisations o ON o.id = t.organisation_id LEFT JOIN users u ON u.id = t.invited_by
      WHERE t.token_hash = $1 AND t.kind = 'invite' AND t.used_at IS NULL AND t.expires_at > now()`,
    [sha(c.req.query('token') ?? '')],
  )
  if (!r.rowCount) return c.json(bad('invite_expired', 'This invitation has expired or was used. Ask for a new one.'), 404)
  const x = r.rows[0]
  return c.json({ email: x.email, org: x.org, inviter: x.inviter || x.inviter_email, has_account: Number(x.has_account) > 0 })
})

auth.post('/api/auth/forgot', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { email?: string }
  const email = String(b.email ?? '').trim().toLowerCase()
  if (EMAIL.test(email)) {
    const u = await postgres().query(`SELECT id FROM users WHERE email = $1`, [email])
    if (u.rowCount) {
      const t = await oneTimeLink('reset', { userId: Number(u.rows[0].id), email }, 1)
      await sendMail(email, 'Reset your password', `Someone asked to reset the password for ${email}.\n\nSet a new one here (the link works for 60 minutes):\n${config.appUrl}/reset?token=${t}\n\nIf it was not you, ignore this email.`).catch((e) => console.error('mail failed', e.message))
    }
  }
  // the same answer either way, so this cannot tell anyone who has an account
  return c.json({ ok: true })
})

auth.post('/api/auth/reset', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { token?: string; password?: string }
  const problem = passwordProblem(b.password)
  if (problem) return c.json(bad('weak_password', problem, 'password'), 400)
  const r = await postgres().query(`UPDATE auth_tokens SET used_at = now() WHERE token_hash = $1 AND kind = 'reset' AND used_at IS NULL AND expires_at > now() RETURNING user_id`, [sha(String(b.token ?? ''))])
  if (!r.rowCount) return c.json(bad('link_expired', 'This link has expired or was used. Ask for a new one.'), 400)
  const uid = Number(r.rows[0].user_id)
  await postgres().query(`UPDATE users SET password_hash = $2, email_verified_at = coalesce(email_verified_at, now()), updated_at = now() WHERE id = $1`, [uid, await hashPassword(b.password!)])
  // a new password signs every other session out
  await postgres().query(`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, [uid])
  audit('password_reset', { user_id: uid })
  await startSession(c, uid, 'password')
  return c.json({ ok: true })
})

auth.get('/api/auth/verify', async (c) => {
  const r = await postgres().query(`UPDATE auth_tokens SET used_at = now() WHERE token_hash = $1 AND kind = 'verify' AND used_at IS NULL AND expires_at > now() RETURNING user_id`, [sha(c.req.query('token') ?? '')])
  if (r.rowCount) await postgres().query(`UPDATE users SET email_verified_at = now() WHERE id = $1`, [r.rows[0].user_id])
  return c.redirect(`${config.appUrl}/?verified=${r.rowCount ? '1' : '0'}`)
})

/** who you are, your organisations and the projects you can open */
auth.get('/api/auth/me', async (c) => {
  const who = c.get('who')
  if (who.via === 'service') return c.json(bad('not_a_person', 'Service keys have no profile.'), 400)
  const u = await postgres().query(`SELECT id, email, name, is_instance_admin, email_verified_at, password_hash IS NOT NULL AS has_password, profile FROM users WHERE id = $1`, [who.userId])
  const orgs = await postgres().query(
    who.admin
      ? `SELECT o.id, o.name, o.enforce_sso, 'owner' AS role FROM organisations o ORDER BY o.id`
      : `SELECT o.id, o.name, o.enforce_sso, r.name AS role FROM memberships m JOIN organisations o ON o.id = m.organisation_id JOIN roles r ON r.id = m.role_id WHERE m.user_id = $1 ORDER BY o.id`,
    who.admin ? [] : [who.userId],
  )
  const projects = await postgres().query(
    `SELECT p.id, p.name, p.timezone, p.tracking_mode_default, p.organisation_id, o.name AS org,
            (SELECT prefix FROM api_keys k WHERE k.project_id = p.id AND k.kind = 'write' AND k.revoked_at IS NULL ORDER BY id LIMIT 1) AS key_prefix
       FROM projects p JOIN organisations o ON o.id = p.organisation_id WHERE p.organisation_id = ANY($1::bigint[]) ORDER BY p.id`,
    [orgs.rows.map((o) => o.id)],
  )
  const visible = []
  for (const p of projects.rows) {
    const role = await projectRole(who, Number(p.id))
    if (role) visible.push({ id: Number(p.id), name: p.name, timezone: p.timezone, trackingMode: p.tracking_mode_default, org: p.org, orgId: Number(p.organisation_id), keyPrefix: p.key_prefix, role })
  }
  const me = u.rows[0]
  return c.json({
    user: { id: Number(me.id), email: me.email, name: me.name, admin: me.is_instance_admin, verified: !!me.email_verified_at, hasPassword: me.has_password, via: who.via, profile: me.profile },
    organisations: orgs.rows.map((o) => ({ id: Number(o.id), name: o.name, role: o.role, enforceSso: o.enforce_sso })),
    projects: visible,
  })
})

auth.patch('/api/auth/me', async (c) => {
  const who = c.get('who')
  const b = (await c.req.json().catch(() => ({}))) as { name?: string; password?: string; current?: string }
  if (b.name !== undefined) await postgres().query(`UPDATE users SET name = $2, updated_at = now() WHERE id = $1`, [who.userId, String(b.name).trim().slice(0, 120) || null])
  if (b.password !== undefined) {
    const problem = passwordProblem(b.password)
    if (problem) return c.json(bad('weak_password', problem, 'password'), 400)
    const u = await postgres().query(`SELECT password_hash FROM users WHERE id = $1`, [who.userId])
    if (u.rows[0].password_hash && !(await verify(u.rows[0].password_hash, String(b.current ?? '')).catch(() => false))) return c.json(bad('wrong_password', 'Your current password is not right.', 'current'), 400)
    await postgres().query(`UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, [who.userId, await hashPassword(b.password)])
    await postgres().query(`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL AND id <> $2`, [who.userId, who.sessionId ?? Buffer.alloc(0)])
    audit('password_changed', { user_id: who.userId })
  }
  return c.json({ ok: true })
})

auth.get('/api/auth/sessions', async (c) => {
  const who = c.get('who')
  const r = await postgres().query(
    `SELECT encode(id, 'hex') AS id, ip, user_agent, method, last_seen_at, created_at, id = $2 AS current FROM sessions
      WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now() ORDER BY last_seen_at DESC`,
    [who.userId, who.sessionId ?? Buffer.alloc(0)],
  )
  return c.json({ sessions: r.rows })
})

auth.delete('/api/auth/sessions/:id', async (c) => {
  const who = c.get('who')
  const id = c.req.param('id')
  if (!/^[a-f0-9]{64}$/.test(id)) return c.json(bad('not_found', 'That session does not exist.'), 404)
  const r = await postgres().query(`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND id = decode($2, 'hex') AND revoked_at IS NULL`, [who.userId, id])
  if (!r.rowCount) return c.json(bad('not_found', 'That session does not exist.'), 404)
  audit('session_revoked', { user_id: who.userId })
  return c.json({ ok: true })
})
