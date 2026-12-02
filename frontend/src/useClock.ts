import { useEffect, useState } from 'react'

/**
 * A ticking clock for the dashboard home: the current local time,
 * refreshed every second while mounted (the cleanup drops the timer).
 */
export function useClock(): Date {
  const [now, setNow] = useState(() => new Date())

  useEffect(() => {
    const iv = setInterval(() => setNow(new Date()), 1000)
    return () => clearInterval(iv)
  }, [])

  return now
}
