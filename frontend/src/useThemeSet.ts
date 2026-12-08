import { useCallback, useEffect, useState } from 'react'
import {
  applyThemeSet,
  initialThemeSet,
  isThemeSetId,
  storeThemeSet,
} from './theme'

/**
 * Theme set state (the board's look: the default family theme or one of
 * the seasonal / ambient sets). The value starts from the persisted
 * choice (or the default set), is applied to <html> on every change, and
 * a user pick is persisted. Unlike light/dark there is no OS dimension:
 * the set is a deliberate pick (the default is the current look).
 */
export function useThemeSet(): [string, (id: string) => void] {
  const [set, setSetState] = useState<string>(initialThemeSet)

  useEffect(() => {
    applyThemeSet(set)
  }, [set])

  const pickSet = useCallback((id: string) => {
    // Only registry ids (the dropdown can only offer those; this also
    // guards any future direct call).
    if (!isThemeSetId(id)) return
    storeThemeSet(id)
    setSetState(id)
  }, [])

  return [set, pickSet]
}
