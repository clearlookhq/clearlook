import { api } from './api'

/* Passkeys in the browser. The server sends WebAuthn options as JSON (base64url buffers);
 * newer browsers parse them with PublicKeyCredential.parse*OptionsFromJSON and answer with
 * credential.toJSON(); older ones get the same done by hand here. */

const b64u = {
  dec: (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '=')), (c) => c.charCodeAt(0)),
  enc: (b: ArrayBuffer) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''),
}

type PKC = typeof PublicKeyCredential & {
  parseCreationOptionsFromJSON?: (o: unknown) => PublicKeyCredentialCreationOptions
  parseRequestOptionsFromJSON?: (o: unknown) => PublicKeyCredentialRequestOptions
}

/** passkeys work on this page: a browser that has them, on a name (browsers refuse IP addresses) */
export function passkeysPossible() {
  return typeof window !== 'undefined' && 'PublicKeyCredential' in window && !/^\d+\.\d+\.\d+\.\d+$|^\[/.test(location.hostname) && isSecureContext
}

function creationOptions(o: any): PublicKeyCredentialCreationOptions {
  const P = PublicKeyCredential as PKC
  if (P.parseCreationOptionsFromJSON) return P.parseCreationOptionsFromJSON(o)
  return {
    ...o,
    challenge: b64u.dec(o.challenge),
    user: { ...o.user, id: b64u.dec(o.user.id) },
    excludeCredentials: (o.excludeCredentials ?? []).map((c: any) => ({ ...c, id: b64u.dec(c.id) })),
  }
}

function requestOptions(o: any): PublicKeyCredentialRequestOptions {
  const P = PublicKeyCredential as PKC
  if (P.parseRequestOptionsFromJSON) return P.parseRequestOptionsFromJSON(o)
  return { ...o, challenge: b64u.dec(o.challenge), allowCredentials: (o.allowCredentials ?? []).map((c: any) => ({ ...c, id: b64u.dec(c.id) })) }
}

function toJSON(c: PublicKeyCredential): unknown {
  if (typeof (c as any).toJSON === 'function') return (c as any).toJSON()
  const r = c.response as any
  const response: Record<string, unknown> = { clientDataJSON: b64u.enc(r.clientDataJSON) }
  if ('attestationObject' in r) {
    response.attestationObject = b64u.enc(r.attestationObject)
    response.transports = r.getTransports?.() ?? []
  } else {
    response.authenticatorData = b64u.enc(r.authenticatorData)
    response.signature = b64u.enc(r.signature)
    if (r.userHandle) response.userHandle = b64u.enc(r.userHandle)
  }
  return { id: c.id, rawId: b64u.enc(c.rawId), type: c.type, response, clientExtensionResults: c.getClientExtensionResults(), authenticatorAttachment: c.authenticatorAttachment }
}

/** the person's answer, or null when they closed the prompt */
export async function create(options: { publicKey: unknown }) {
  try {
    const c = (await navigator.credentials.create({ publicKey: creationOptions(options.publicKey) })) as PublicKeyCredential | null
    return c ? toJSON(c) : null
  } catch (e) {
    if ((e as DOMException).name === 'NotAllowedError' || (e as DOMException).name === 'AbortError') return null
    throw e
  }
}

export async function get(options: { publicKey: unknown }) {
  try {
    const c = (await navigator.credentials.get({ publicKey: requestOptions(options.publicKey), mediation: 'optional' } as CredentialRequestOptions)) as PublicKeyCredential | null
    return c ? toJSON(c) : null
  } catch (e) {
    if ((e as DOMException).name === 'NotAllowedError' || (e as DOMException).name === 'AbortError') return null
    throw e
  }
}

/** sign in with a passkey; false when the person closed the prompt */
export async function signIn() {
  const { options, ticket } = await api<{ options: { publicKey: unknown }; ticket: string }>('/api/auth/passkey/options', {})
  const credential = await get(options)
  if (!credential) return false
  await api('/api/auth/passkey/login', { ticket, credential })
  return true
}
