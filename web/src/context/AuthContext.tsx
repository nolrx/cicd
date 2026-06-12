import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'

import { Api } from '../api/endpoints'
import { ApiError, setUnauthorizedHandler } from '../api/http'
import type { Me, Role } from '../types'

interface AuthCtx {
  user: Me | null
  role: Role
  can: (action: string) => boolean
  login: (username: string, password: string) => Promise<void>
  logout: () => Promise<void>
  loading: boolean
}

const Ctx = createContext<AuthCtx>({
  user: null,
  role: 'viewer',
  can: () => false,
  login: async () => {},
  logout: async () => {},
  loading: true,
})

export function AuthProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient()
  const [unauthed, setUnauthed] = useState(false)

  const { data, isLoading } = useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      try {
        const me = await Api.me()
        setUnauthed(false)
        return me
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) {
          setUnauthed(true)
          return null
        }
        throw e
      }
    },
    retry: false,
  })

  // Any 401 from a non-auth endpoint (expired session, revoked user) drops the
  // SPA back to the login screen.
  useEffect(() => {
    setUnauthorizedHandler(() => {
      setUnauthed(true)
      qc.setQueryData(['me'], null)
    })
  }, [qc])

  const login = async (username: string, password: string) => {
    const me = await Api.login({ username, password })
    setUnauthed(false)
    qc.setQueryData(['me'], me)
    await qc.invalidateQueries()
  }

  const logout = async () => {
    try {
      await Api.logout()
    } finally {
      setUnauthed(true)
      qc.setQueryData(['me'], null)
      qc.clear()
    }
  }

  const user = unauthed ? null : (data ?? null)
  const value: AuthCtx = {
    user,
    role: user?.role ?? 'viewer',
    can: (action) => user?.permissions?.[action] ?? false,
    login,
    logout,
    loading: isLoading,
  }
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export const useAuth = () => useContext(Ctx)
