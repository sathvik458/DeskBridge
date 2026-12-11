export type Theme = 'auto' | 'light' | 'dark'

const key = 'deskbridge.theme'

export function savedTheme(): Theme {
  try {
    const t = localStorage.getItem(key)
    return t === 'light' || t === 'dark' ? t : 'auto'
  } catch {
    return 'auto'
  }
}

export function applyTheme(t: Theme) {
  if (t === 'auto') document.documentElement.removeAttribute('data-theme')
  else document.documentElement.setAttribute('data-theme', t)
  try {
    localStorage.setItem(key, t)
  } catch {
    // private window; the choice lasts for this visit
  }
}
