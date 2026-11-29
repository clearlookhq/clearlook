/* ─────────────────────────────────────────────────────────
 * MEMBERS AND KEYS (PRD 17.3, 17.5)
 *   members     organisation role (owner, admin, member) plus a role
 *               per project; invitations by email or a copied link;
 *               the last owner can never be removed or demoted
 *   keys        personal (pat_) and service (svc_) keys with scopes,
 *               shown once, stored as SHA-256; viewers cannot make
 *               secret keys; revoking is immediate
 *   write keys  per project; rotation keeps the old key working for
 *               an overlap window of up to 30 days
 * ───────────────────────────────────────────────────────── */
import { Hono, type Context } from 'hono'
import { createHash, randomBytes } from 'node:crypto'
import { postgres } from './db.ts'
import { config } from './config.ts'
import { audit, oneTimeLink, orgRole, projectRole, sendMail, type Who } from './auth.ts'
import { hashKey, newWriteKey } from './keys.ts'

export const orgs = new Hono()

const bad = (code: string, message: string, field?: string) => ({ code, message, ...(field ? { field } : {}) })
const EMAIL = /^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/
const ORG_ROLES = ['owner', 'admin', 'member'] as const
const PROJECT_ROLES = ['admin', 'editor', 'viewer'] as const
export const SCOPES = [
  'events:write', 'query:read', 'insights:read', 'insights:write', 'dashboards:read', 'dashboards:write', 'users:read', 'users:delete',
  'exports:read', 'exports:write', 'imports:write', 'audit:read', 'members:write', 'settings:write',
] as const

/** organisation admins and owners only; anyone else sees 404 */
async function needOrgAdmin(c: Context, orgId: number) {
  const role = await orgRole(c.get('who'), orgId)
  if (role === 'owner' || role === 'admin') return role
  if (role) return c.json(bad('forbidden', 'Only organisation admins can manage members.'), 403)
  return c.json(bad('not_found', 'That organisation does not exist.'), 404)
}
const isResponse = (x: unknown): x is Response => x instanceof Response

async function ownerCount(orgId: number) {
  const r = await postgres().query(`SELECT count(*) AS n FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.organisation_id = $1 AND r.name = 'owner'`, [orgId])
  return Number(r.rows[0].n)
}

/* ── members ──────────────────────────────────────────── */

orgs.get('/api/orgs/:oid/members', async (c) => {
  const orgId = Number(c.req.param('oid'))
  const role = await orgRole(c.get('who'), orgId)
  if (!role) return c.json(bad('not_found', 'That organisation does not exist.'), 404)
  const members = await postgres().query(
    `SELECT u.id, u.email, u.name, u.last_login_at, u.password_hash IS NOT NULL AS has_password, r.name AS role,
            EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id) AS sso,
            coalesce((SELECT jsonb_object_agg(pr.project_id, pr.role) FROM project_roles pr JOIN projects p ON p.id = pr.project_id WHERE pr.user_id = u.id AND p.organisation_id = $1), '{}') AS projects
       FROM memberships m JOIN users u ON u.id = m.user_id JOIN roles r ON r.id = m.role_id
      WHERE m.organisation_id = $1 ORDER BY CASE r.name WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, lower(coalesce(u.name, u.email))`,
    [orgId],
  )
  const invites = role === 'member' ? { rows: [] } : await postgres().query(
    `SELECT encode(token_hash, 'hex') AS id, email, org_role, project_roles, expires_at, created_at FROM auth_tokens
      WHERE organisation_id = $1 AND kind = 'invite' AND used_at IS NULL AND expires_at > now() ORDER BY created_at DESC`,
    [orgId],
  )
  const projects = await postgres().query(`SELECT id, name, default_member_role FROM projects WHERE organisation_id = $1 ORDER BY id`, [orgId])
  return c.json({
    you: role,
    members: members.rows.map((m) => ({ ...m, id: Number(m.id), login: m.sso ? (m.has_password ? 'password and SSO' : 'SSO') : 'password' })),
    invites: invites.rows,
    projects: projects.rows.map((p) => ({ id: Number(p.id), name: p.name, defaultRole: p.default_member_role })),
  })
})

orgs.post('/api/orgs/:oid/invites', async (c) => {
  const orgId = Number(c.req.param('oid'))
  const me = await needOrgAdmin(c, orgId)
  if (isResponse(me)) return me
  const b = (await c.req.json().catch(() => ({}))) as { email?: string; role?: string; project_roles?: Record<string, string> }
  const email = String(b.email ?? '').trim().toLowerCase()
  if (!EMAIL.test(email)) return c.json(bad('invalid_email', 'Enter a valid email address.', 'email'), 400)
  const role = (ORG_ROLES as readonly string[]).includes(String(b.role)) ? String(b.role) : 'member'
  if (role === 'owner' && me !== 'owner') return c.json(bad('forbidden', 'Only owners can invite owners.'), 403)
  const known = await postgres().query(`SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.email = $1 AND m.organisation_id = $2`, [email, orgId])
  if (known.rowCount) return c.json(bad('already_member', `${email} is already a member.`, 'email'), 409)
  const pr: Record<string, string> = {}
  for (const [k, v] of Object.entries(b.project_roles ?? {})) if ((PROJECT_ROLES as readonly string[]).includes(v)) pr[String(Number(k))] = v
  const who = c.get('who')
  const t = await oneTimeLink('invite', { email, orgId, orgRole: role, projectRoles: pr, invitedBy: who.userId ?? undefined }, 24 * 7)
  const org = (await postgres().query(`SELECT name FROM organisations WHERE id = $1`, [orgId])).rows[0].name
  const link = `${config.appUrl}/join?token=${t}`
  await sendMail(email, `Join ${org}`, `${who.name || who.email} invited you to ${org}.\n\nAccept here (the link works for 7 days):\n${link}\n`).catch((e) => console.error('mail failed', e.message))
  audit('member_invited', { organisation_id: orgId, email, role, by: who.userId })
  // admins can also copy the link and send it themselves
  return c.json({ ok: true, link, emailed: !!config.smtpUrl })
})

orgs.delete('/api/orgs/:oid/invites/:id', async (c) => {
  const orgId = Number(c.req.param('oid'))
  const me = await needOrgAdmin(c, orgId)
  if (isResponse(me)) return me
  const id = c.req.param('id')
  if (!/^[a-f0-9]{64}$/.test(id)) return c.json(bad('not_found', 'That invitation does not exist.'), 404)
  await postgres().query(`UPDATE auth_tokens SET used_at = now() WHERE token_hash = decode($1, 'hex') AND organisation_id = $2 AND kind = 'invite'`, [id, orgId])
  return c.json({ ok: true })
})

orgs.patch('/api/orgs/:oid/members/:uid', async (c) => {
  const orgId = Number(c.req.param('oid'))
  const uid = Number(c.req.param('uid'))
  const me = await needOrgAdmin(c, orgId)
  if (isResponse(me)) return me
  const b = (await c.req.json().catch(() => ({}))) as { role?: string; project_roles?: Record<string, string | null> }
  const cur = await postgres().query(`SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = $1 AND m.organisation_id = $2`, [uid, orgId])
  if (!cur.rowCount) return c.json(bad('not_found', 'That member does not exist.'), 404)
  if (b.role !== undefined) {
    if (!(ORG_ROLES as readonly string[]).includes(b.role)) return c.json(bad('invalid_role', 'Pick owner, admin or member.'), 400)
    if ((b.role === 'owner' || cur.rows[0].name === 'owner') && me !== 'owner') return c.json(bad('forbidden', 'Only owners can change who is an owner.'), 403)
    if (cur.rows[0].name === 'owner' && b.role !== 'owner' && (await ownerCount(orgId)) <= 1) return c.json(bad('last_owner', 'Every organisation needs an owner. Make someone else an owner first.'), 409)
    await postgres().query(`UPDATE memberships SET role_id = (SELECT id FROM roles WHERE organisation_id IS NULL AND name = $3), updated_at = now() WHERE user_id = $1 AND organisation_id = $2`, [uid, orgId, b.role])
    audit('member_role_changed', { organisation_id: orgId, user_id: uid, from: cur.rows[0].name, to: b.role, by: c.get('who').userId })
  }
  for (const [pid, r] of Object.entries(b.project_roles ?? {})) {
    const p = await postgres().query(`SELECT 1 FROM projects WHERE id = $1 AND organisation_id = $2`, [Number(pid), orgId])
    if (!p.rowCount) continue
    if (r === null || r === 'default') await postgres().query(`DELETE FROM project_roles WHERE project_id = $1 AND user_id = $2`, [Number(pid), uid])
    else if ((PROJECT_ROLES as readonly string[]).includes(r))
      await postgres().query(`INSERT INTO project_roles (project_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role, updated_at = now()`, [Number(pid), uid, r])
  }
  return c.json({ ok: true })
})

orgs.delete('/api/orgs/:oid/members/:uid', async (c) => {
  const orgId = Number(c.req.param('oid'))
  const uid = Number(c.req.param('uid'))
  const me = await needOrgAdmin(c, orgId)
  if (isResponse(me)) return me
  const cur = await postgres().query(`SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = $1 AND m.organisation_id = $2`, [uid, orgId])
  if (!cur.rowCount) return c.json(bad('not_found', 'That member does not exist.'), 404)
  if (cur.rows[0].name === 'owner' && me !== 'owner') return c.json(bad('forbidden', 'Only owners can remove an owner.'), 403)
  if (cur.rows[0].name === 'owner' && (await ownerCount(orgId)) <= 1) return c.json(bad('last_owner', 'Every organisation needs an owner. Make someone else an owner first.'), 409)
  await postgres().query(`DELETE FROM project_roles WHERE user_id = $1 AND project_id IN (SELECT id FROM projects WHERE organisation_id = $2)`, [uid, orgId])
  await postgres().query(`DELETE FROM memberships WHERE user_id = $1 AND organisation_id = $2`, [uid, orgId])
  // nothing left to reach: their keys and sessions end too
  const left = await postgres().query(`SELECT 1 FROM memberships WHERE user_id = $1`, [uid])
  if (!left.rowCount) {
    await postgres().query(`UPDATE api_keys SET revoked_at = now() WHERE created_by = $1 AND kind = 'personal' AND revoked_at IS NULL`, [uid])
    await postgres().query(`UPDATE sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, [uid])
  }
  audit('member_removed', { organisation_id: orgId, user_id: uid, by: c.get('who').userId })
  return c.json({ ok: true })
})

/** what organisation members get on a project when nobody set it */
orgs.patch('/api/projects/:id/settings', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { default_member_role?: string; name?: string; timezone?: string }
  const pid = Number(c.req.param('id'))
  if (b.default_member_role !== undefined) {
    if (!['none', 'viewer', 'editor'].includes(b.default_member_role)) return c.json(bad('invalid_role', 'Pick none, viewer or editor.'), 400)
    await postgres().query(`UPDATE projects SET default_member_role = $2, updated_at = now() WHERE id = $1`, [pid, b.default_member_role])
  }
  if (b.name !== undefined && String(b.name).trim()) await postgres().query(`UPDATE projects SET name = $2, updated_at = now() WHERE id = $1`, [pid, String(b.name).trim().slice(0, 120)])
  if (b.timezone !== undefined) {
    try {
      new Intl.DateTimeFormat('en', { timeZone: String(b.timezone) })
    } catch {
      return c.json(bad('invalid_timezone', 'That timezone is not known.'), 400)
    }
    await postgres().query(`UPDATE projects SET timezone = $2, updated_at = now() WHERE id = $1`, [pid, String(b.timezone)])
  }
  audit('project_settings_changed', { project_id: pid, by: c.get('who').userId, changes: b })
  return c.json({ ok: true })
})

/* ── personal and service keys ────────────────────────── */

const ALPHA = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'
const secret = (prefix: 'pat' | 'svc') => `${prefix}_${Array.from(randomBytes(32), (x) => ALPHA[x % ALPHA.length]).join('')}`
const sha = (s: string) => createHash('sha256').update(s).digest()

orgs.get('/api/keys', async (c) => {
  const who = c.get('who')
  const orgsAdmin = await postgres().query(`SELECT m.organisation_id FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = $1 AND r.name IN ('owner','admin')`, [who.userId])
  const r = await postgres().query(
    `SELECT k.id, k.kind, k.name, k.prefix, k.scopes, k.project_ids, k.organisation_id, k.expires_at, k.last_used_at, k.created_at, u.name AS creator, u.email AS creator_email
       FROM api_keys k LEFT JOIN users u ON u.id = k.created_by
      WHERE k.revoked_at IS NULL AND ((k.kind = 'personal' AND k.created_by = $1) OR (k.kind = 'service' AND k.organisation_id = ANY($2::bigint[])))
      ORDER BY k.created_at DESC`,
    [who.userId, orgsAdmin.rows.map((x) => x.organisation_id)],
  )
  return c.json({ keys: r.rows.map((k) => ({ ...k, id: Number(k.id), project_ids: k.project_ids?.map(Number) ?? null })), scopes: SCOPES })
})

orgs.post('/api/keys', async (c) => {
  const who = c.get('who')
  if (who.via !== 'session') return c.json(bad('session_needed', 'Make keys from the app, signed in.'), 403)
  const b = (await c.req.json().catch(() => ({}))) as { kind?: string; name?: string; scopes?: string[]; project_ids?: number[]; org_id?: number; expires_days?: number }
  const name = String(b.name ?? '').trim().slice(0, 80)
  if (!name) return c.json(bad('missing_name', 'Give the key a name, so you know what uses it.', 'name'), 400)
  const scopes = [...new Set((b.scopes ?? []).filter((s) => (SCOPES as readonly string[]).includes(s)))]
  if (!scopes.length) return c.json(bad('missing_scopes', 'Pick at least one thing the key can do.', 'scopes'), 400)
  const projects = [...new Set((b.project_ids ?? []).map(Number).filter(Number.isInteger))]
  const days = b.expires_days ? Math.min(365 * 2, Math.max(1, Math.trunc(b.expires_days))) : null
  let orgId: number | null = null
  if (b.kind === 'service') {
    orgId = Number(b.org_id)
    const role = await orgRole(who, orgId)
    if (role !== 'owner' && role !== 'admin') return c.json(bad('forbidden', 'Only organisation admins can make service keys.'), 403)
    for (const p of projects) if ((await postgres().query(`SELECT 1 FROM projects WHERE id = $1 AND organisation_id = $2`, [p, orgId])).rowCount === 0) return c.json(bad('invalid_project', 'A project is not in this organisation.'), 400)
  } else if (b.kind === 'personal') {
    // viewers cannot make secret keys: every project needs editor or admin
    const list = projects.length ? projects : (await postgres().query(`SELECT p.id FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id WHERE m.user_id = $1`, [who.userId])).rows.map((x) => Number(x.id))
    const roles = await Promise.all(list.map((p) => projectRole(who, p)))
    if (!roles.some((r) => r === 'editor' || r === 'admin') || (projects.length && roles.some((r) => !r || r === 'viewer'))) return c.json(bad('forbidden', 'Viewers cannot make secret keys. Ask an admin for editor access.'), 403)
  } else return c.json(bad('invalid_kind', 'A key is personal or a service key.'), 400)
  const key = secret(b.kind === 'service' ? 'svc' : 'pat')
  const r = await postgres().query(
    `INSERT INTO api_keys (kind, name, prefix, key_hash, scopes, project_ids, organisation_id, created_by, expires_at)
     VALUES ($1, $2, $3, $4, $5, $6, $7, $8, CASE WHEN $9::int IS NULL THEN NULL ELSE now() + make_interval(days => $9::int) END) RETURNING id`,
    [b.kind, name, key.slice(0, 12), sha(key), scopes, projects.length ? projects : null, orgId, who.userId, days],
  )
  audit('key_created', { key_id: Number(r.rows[0].id), kind: b.kind, scopes, by: who.userId })
  // shown once: only the hash stays
  return c.json({ id: Number(r.rows[0].id), key })
})

orgs.delete('/api/keys/:id', async (c) => {
  const who = c.get('who')
  const id = Number(c.req.param('id'))
  const k = await postgres().query(`SELECT kind, created_by, organisation_id FROM api_keys WHERE id = $1 AND revoked_at IS NULL AND kind IN ('personal','service')`, [id])
  const row = k.rows[0]
  const mine = row && row.kind === 'personal' && Number(row.created_by) === who.userId
  const admin = row && row.kind === 'service' && ['owner', 'admin'].includes((await orgRole(who, Number(row.organisation_id))) ?? '')
  if (!mine && !admin) return c.json(bad('not_found', 'That key does not exist.'), 404)
  await postgres().query(`UPDATE api_keys SET revoked_at = now() WHERE id = $1`, [id])
  audit('key_revoked', { key_id: id, by: who.userId })
  return c.json({ ok: true })
})

/* ── project write keys ───────────────────────────────── */

orgs.get('/api/projects/:id/keys', async (c) => {
  const r = await postgres().query(
    `SELECT id, name, prefix, allowed_origins, expires_at, last_used_at, created_at FROM api_keys
      WHERE project_id = $1 AND kind = 'write' AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now()) ORDER BY created_at`,
    [Number(c.req.param('id'))],
  )
  return c.json({ keys: r.rows.map((k) => ({ ...k, id: Number(k.id) })) })
})

/** a new write key; the old one keeps working for the overlap, then stops */
orgs.post('/api/projects/:id/keys/:kid/rotate', async (c) => {
  const pid = Number(c.req.param('id'))
  const kid = Number(c.req.param('kid'))
  const b = (await c.req.json().catch(() => ({}))) as { overlap_days?: number }
  const days = Math.min(30, Math.max(0, Math.trunc(b.overlap_days ?? 7)))
  const old = await postgres().query(`SELECT organisation_id, allowed_origins, name FROM api_keys WHERE id = $1 AND project_id = $2 AND kind = 'write' AND revoked_at IS NULL`, [kid, pid])
  if (!old.rowCount) return c.json(bad('not_found', 'That key does not exist.'), 404)
  const key = newWriteKey()
  await postgres().query(
    `INSERT INTO api_keys (project_id, organisation_id, kind, name, prefix, key_hash, allowed_origins, created_by, rotated_from) VALUES ($1, $2, 'write', $3, $4, $5, $6, $7, $8)`,
    [pid, old.rows[0].organisation_id, old.rows[0].name ?? 'Write key', key.slice(0, 12), hashKey(key), old.rows[0].allowed_origins, c.get('who').userId, kid],
  )
  if (days === 0) await postgres().query(`UPDATE api_keys SET revoked_at = now() WHERE id = $1`, [kid])
  else await postgres().query(`UPDATE api_keys SET expires_at = now() + make_interval(days => $2) WHERE id = $1`, [kid, days])
  audit('write_key_rotated', { project_id: pid, key_id: kid, overlap_days: days, by: c.get('who').userId })
  return c.json({ key, overlap_days: days })
})

orgs.delete('/api/projects/:id/keys/:kid', async (c) => {
  const r = await postgres().query(`UPDATE api_keys SET revoked_at = now() WHERE id = $1 AND project_id = $2 AND kind = 'write' AND revoked_at IS NULL`, [Number(c.req.param('kid')), Number(c.req.param('id'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That key does not exist.'), 404)
  audit('write_key_revoked', { project_id: Number(c.req.param('id')), key_id: Number(c.req.param('kid')), by: c.get('who').userId })
  return c.json({ ok: true })
})

export type { Who }
