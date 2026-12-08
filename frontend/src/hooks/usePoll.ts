import { useCallback, useEffect, useRef, useState } from 'react'
import { RequestFailed } from '../api/client'
import { lostSignIn } from './useMe'

export interface Poll<T> {
  data: T | null
  error: string | null
  loading: boolean
  stale: boolean
  refresh: () => void
}

// Keeps the last good value on screen when a request fails, and flags it as stale,
// because a dropped VPN should not blank the dashboard.
//
// The fetcher has to be stable (an api.* function or a useCallback), because a new
// one starts a new poll. That is the point: picking another shelf or date fetches
// straight away instead of showing the old list under the new label.
export function usePoll<T>(fetcher: () => Promise<T>, intervalMs: number, enabled = true): Poll<T> {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(enabled)

  const [tick, setTick] = useState(0)
  const refresh = useCallback(() => setTick((n) => n + 1), [])

  // A different question means the old answer is wrong, not just old.
  const asked = useRef(fetcher)
  useEffect(() => {
    if (asked.current === fetcher) return
    asked.current = fetcher
    setData(null)
    setError(null)
  }, [fetcher])

  useEffect(() => {
    // Signed out, nothing here belongs to anyone any more. Keeping it would show the
    // last person's data to whoever signs in next on the same tab.
    if (!enabled) {
      setData(null)
      setError(null)
      setLoading(false)
      return
    }

    let active = true
    setLoading(true)

    const run = async () => {
      try {
        const next = await fetcher()
        if (!active) return
        setData(next)
        setError(null)
      } catch (err) {
        if (!active) return
        if (err instanceof RequestFailed && err.status === 401) lostSignIn()
        setError(err instanceof Error ? err.message : 'request failed')
      } finally {
        if (active) setLoading(false)
      }
    }

    run()
    const id = setInterval(run, intervalMs)

    return () => {
      active = false
      clearInterval(id)
    }
  }, [enabled, fetcher, intervalMs, tick])

  return { data, error, loading, stale: error !== null && data !== null, refresh }
}
