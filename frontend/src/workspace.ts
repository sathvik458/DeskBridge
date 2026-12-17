import { createContext, useContext } from 'react'
import type { Workspace } from './api/types'

// Until the server answers, everything counts as on and the words are the
// defaults, so the first paint matches what most workspaces will see.
export const fallbackWorkspace: Workspace = {
  words: { name: 'Deskbridge', teacher: 'Tutor', student: 'Student' },
  modules: [],
}

export const WorkspaceContext = createContext<Workspace>(fallbackWorkspace)

export function useWorkspace() {
  const ws = useContext(WorkspaceContext)
  const on = (key: string) => ws.modules.length === 0 || ws.modules.some((m) => m.key === key && m.on)
  return { ...ws, on }
}

export function plural(word: string): string {
  if (/[^aeiou]y$/i.test(word)) return word.slice(0, -1) + 'ies'
  if (/(s|x|ch|sh)$/i.test(word)) return word + 'es'
  return word + 's'
}
