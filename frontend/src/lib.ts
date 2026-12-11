import type { Device, Session } from './api/types'

export function sinceLabel(iso: string | null, now: number): string {
  if (iso === null) return 'never seen'

  const seconds = Math.max(0, Math.round((now - Date.parse(iso)) / 1000))

  if (seconds < 5) return 'just now'
  if (seconds < 60) return `${seconds}s ago`
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`

  return `${Math.floor(seconds / 86400)}d ago`
}

export function clockLabel(iso: string | null): string {
  if (iso === null) return 'unknown'
  const d = new Date(iso)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

export function deviceTag(device: Device, now: number): { tone: 'ok' | 'quiet'; text: string } {
  if (device.status === 'online') {
    return { tone: 'ok', text: `Online · last seen ${sinceLabel(device.last_seen_at, now)}` }
  }
  if (device.last_seen_at === null) {
    return { tone: 'quiet', text: 'Never seen' }
  }
  return { tone: 'quiet', text: `Quiet since ${clockLabel(device.last_seen_at)}` }
}

export function formatDuration(totalSeconds: number): string {
  const seconds = Math.max(0, Math.floor(totalSeconds))
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = seconds % 60
  const pad = (n: number) => String(n).padStart(2, '0')

  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`
}

// The server sends elapsed_seconds alongside the instant it measured them. The browser
// only adds the time that has passed locally since, and only while the clock is running,
// so a wrong local clock cannot corrupt the count.
export function liveElapsed(session: Session, now: number): number {
  if (session.status !== 'active') return session.elapsed_seconds

  const drift = (now - Date.parse(session.server_time)) / 1000

  return session.elapsed_seconds + Math.max(0, drift)
}

export function todayISO(): string {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function timeLabel(iso: string): string {
  const d = new Date(iso)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function sizeLabel(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export function dayLabel(iso: string): string {
  const d = new Date(iso)
  const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
  return `${d.getDate()} ${months[d.getMonth()]}`
}

export function hoursLabel(seconds: number): string {
  const mins = Math.round(seconds / 60)
  if (mins < 60) return `${mins}m`
  const h = Math.floor(mins / 60)
  const m = mins % 60
  return m === 0 ? `${h}h` : `${h}h ${m}m`
}

export function shortDay(iso: string): string {
  const d = new Date(iso + 'T12:00:00')
  return ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'][d.getDay()]
}

// "Today", "Tomorrow", or "Mon 7 Sep", for a class card.
export function whenLabel(iso: string, now = Date.now()): string {
  const d = new Date(iso)
  const day = (t: Date) => new Date(t.getFullYear(), t.getMonth(), t.getDate()).getTime()
  const diff = Math.round((day(d) - day(new Date(now))) / 86_400_000)
  if (diff === 0) return 'Today'
  if (diff === 1) return 'Tomorrow'
  if (diff === -1) return 'Yesterday'
  return d.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })
}

// "in 3h 20m", "in 4m", "now".
export function untilLabel(iso: string, now: number): string {
  const mins = Math.round((Date.parse(iso) - now) / 60_000)
  if (mins <= 0) return 'now'
  if (mins < 60) return `in ${mins}m`
  const h = Math.floor(mins / 60)
  if (h < 24) return `in ${h}h ${mins % 60}m`
  return `in ${Math.round(h / 24)}d`
}

export function startOfDay(at = new Date()): Date {
  return new Date(at.getFullYear(), at.getMonth(), at.getDate())
}

export function addDays(at: Date, n: number): Date {
  return new Date(at.getFullYear(), at.getMonth(), at.getDate() + n)
}

export const weekdays = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']
