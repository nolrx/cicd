// Compatibility shim: pages consume `useRole()` for UX gating (`can`). Identity
// now lives in AuthContext; this re-export keeps page imports stable.
import { useAuth } from './AuthContext'
import type { Role } from '../types'

export function useRole(): { role: Role; can: (action: string) => boolean } {
  const { role, can } = useAuth()
  return { role, can }
}
