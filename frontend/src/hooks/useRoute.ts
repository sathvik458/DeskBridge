import { useCallback, useEffect, useState } from 'react'

// The page lives in the hash ("#schedule", "#class/abc123") so the back button,
// a refresh and a link pasted into WhatsApp all land in the same place.
export interface Route {
  page: string
  id: string | null
}

function read(): Route {
  const [page, id] = window.location.hash.replace(/^#\/?/, '').split('/')
  return { page: page || 'today', id: id ? decodeURIComponent(id) : null }
}

export function useRoute(): [Route, (page: string, id?: string) => void] {
  const [route, setRoute] = useState(read)

  useEffect(() => {
    const moved = () => setRoute(read())
    window.addEventListener('hashchange', moved)
    return () => window.removeEventListener('hashchange', moved)
  }, [])

  const go = useCallback((page: string, id?: string) => {
    window.location.hash = id ? `${page}/${encodeURIComponent(id)}` : page
    window.scrollTo(0, 0)
  }, [])

  return [route, go]
}

export function link(page: string, id?: string): string {
  return id ? `#${page}/${encodeURIComponent(id)}` : `#${page}`
}
