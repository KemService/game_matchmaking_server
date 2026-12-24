import { createContext, useContext } from 'react'
import type { AdminUser } from './api/types'

export const CurrentUserContext = createContext<AdminUser | null>(null)

export function useCurrentUser(): AdminUser | null {
  return useContext(CurrentUserContext)
}

export function isRoot(user: AdminUser | null): boolean {
  return user?.role === 'super_admin'
}

export function useCanWrite(): boolean {
  const user = useCurrentUser()
  if (!user) return false
  return isRoot(user) || user.can_write
}
