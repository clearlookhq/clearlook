import { Button } from '@platform/ui/components/primitives'
import { LogOut } from 'lucide-react'
import { api } from '../lib/api'
import { AuthShell } from './Auth'
import { AuthenticatorApp, Passkeys } from './Settings'

/* An admin of real data whose session has no second step (security PRD 4.1, B11) sees this
 * instead of the app until they add one (mfa_required), or until they sign in again with the
 * one they have (mfa_step_up). Everything else waits; nothing is lost. */
export function SecondStep({ code, onDone, onSignedOut }: { code: string; onDone: () => void; onSignedOut: () => void }) {
  const out = async () => {
    await api('/api/auth/logout', {}).catch(() => {})
    onSignedOut()
  }
  if (code === 'mfa_step_up')
    return (
      <AuthShell k="step-up" art="lock" title="Sign in again" help="You look after real data here, so this session needs your passkey or your authenticator app. Sign in once more with either.">
        <Button variant="primary" size="lg" className="w-full" leading={<LogOut />} onClick={out}>
          Sign in again
        </Button>
      </AuthShell>
    )
  return (
    <div className="min-h-dvh bg-panel">
      <div className="mx-auto flex max-w-[760px] flex-col gap-6 px-4 py-14 sm:px-8">
        <div className="flex flex-col gap-2">
          <h1 className="text-xl font-medium text-fg-1">Add a second step to your account</h1>
          <p className="text-md text-pretty text-fg-3">You look after real data here, so signing in needs more than a password or an email code. Add a passkey or an authenticator app, then carry on where you were.</p>
        </div>
        <Passkeys />
        <AuthenticatorApp note={false} />
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" onClick={onDone}>
            I've added one, carry on
          </Button>
          <Button leading={<LogOut />} onClick={out}>
            Sign out
          </Button>
        </div>
      </div>
    </div>
  )
}
