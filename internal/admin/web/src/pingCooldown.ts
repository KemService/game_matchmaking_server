import { useEffect, useState } from 'react'
import { ApiError } from './api/client'
import { useCurrentUser } from './auth'

const cooldownMs = 5000
const changeEvent = 'admin-ping-cooldown'

export function usePingCooldown() {
  const user = useCurrentUser()
  const key = `admin:ping:${user?.id ?? ''}`
  const [now, setNow] = useState(Date.now)
  const deadline = () => Number(localStorage.getItem(key)) || 0
  const remaining = Math.max(0, Math.ceil((deadline() - now) / 1000))
  const counting = remaining > 0

  useEffect(() => {
    const refresh = () => setNow(Date.now())
    const sync = (event: StorageEvent) => {
      if (event.key === key || event.key === null) refresh()
    }
    window.addEventListener(changeEvent, refresh)
    window.addEventListener('storage', sync)
    const timer = counting ? window.setInterval(refresh, 200) : undefined
    refresh()
    return () => {
      window.removeEventListener(changeEvent, refresh)
      window.removeEventListener('storage', sync)
      window.clearInterval(timer)
    }
  }, [key, counting])

  function update(until: number) {
    localStorage.setItem(key, String(until))
    window.dispatchEvent(new Event(changeEvent))
  }

  function start() {
    const time = Date.now()
    if (deadline() > time) return false
    update(time + cooldownMs)
    return true
  }

  function syncError(error: unknown) {
    if (error instanceof ApiError && error.code === 'PING_RATE_LIMITED' && error.retryAfterSeconds) {
      update(Date.now() + error.retryAfterSeconds * 1000)
    }
  }

  return { remaining, start, syncError }
}
