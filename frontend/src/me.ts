import { createContext, useContext } from 'react'
import type { Me } from './api/types'

export const MeContext = createContext<Me | null>(null)

// Only pages behind the sign-in screen call this, so a missing user is a wiring
// mistake worth failing loudly on rather than a state to render around.
export function useSignedIn(): Me {
  const me = useContext(MeContext)
  if (me === null) throw new Error('useSignedIn used outside the signed-in app')
  return me
}
