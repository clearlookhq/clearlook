import type { ApiError } from '../lib/api'
import type { ArtKey } from '@platform/ui/kit/DotArt'
import { EmptyState } from './EmptyState'

/* Errors are Kit empty states too, never a plain line (the user's rule, 2026-11-21): the art says
 * what kind of trouble it is, the words say what to do (PP-10: never SQL or a stack). */

export function errorArt(e: ApiError): { art: ArtKey; title: string } {
  if (e.code === 'out_of_memory') return { art: 'error500', title: 'Too big to answer here' }
  if (e.code === 'unreachable' || e.code === 'server_down' || e.status === 502 || e.status === 503 || e.status === 504 || e.code === 'timeout')
    return { art: 'satellite', title: e.code === 'timeout' ? 'That took too long' : 'Cannot reach the server' }
  if (e.status === 401 || e.status === 403 || e.code === 'forbidden' || e.code === 'password_needed') return { art: 'lock', title: 'You cannot see this' }
  if (e.status === 404 || e.code === 'not_found') return { art: 'notfound', title: 'Not found' }
  return { art: 'error500', title: 'This could not load' }
}

export function ErrorNote({ error, onRetry }: { error: ApiError; onRetry?: () => void }) {
  const { art, title } = errorArt(error)
  return (
    <div role="alert">
      <EmptyState size="inline" art={art} title={title} body={error.message}>
        {onRetry && (
          <button onClick={onRetry} className="press h-8 rounded-[8px] px-3 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:bg-hover">
            Try again
          </button>
        )}
      </EmptyState>
    </div>
  )
}

/** a failure the person cannot fix in the form: the server is down, the thing is gone, or no access */
export const isSystemError = (e: ApiError) => e.code === 'unreachable' || e.code === 'server_down' || e.code === 'timeout' || e.status >= 500 || e.status === 404 || e.status === 403

/** under a form: a short line for what to fix in the form; the Kit state when the server failed */
export function FormError({ error, className = '' }: { error: ApiError | null | undefined; className?: string }) {
  if (!error) return null
  if (isSystemError(error)) return <ErrorNote error={error} />
  return (
    <p className={`text-md text-danger-text ${className}`} role="alert">
      {error.message}
    </p>
  )
}
