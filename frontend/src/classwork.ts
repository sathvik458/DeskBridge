import type { QuestionKind, Work, WorkStatus } from './api/types'
import { timeLabel, whenLabel } from './lib'

export const kindNames: Record<QuestionKind, string> = {
  choice: 'One answer',
  multi: 'Several answers',
  short: 'Short answer',
  long: 'Written answer',
  file: 'File upload',
}

export const statusWords: Record<WorkStatus, string> = {
  assigned: 'Assigned',
  in_progress: 'In progress',
  missing: 'Missing',
  turned_in: 'Turned in',
  graded: 'Marked',
}

// "Due tomorrow, 18:00", the way Google Classroom says it.
export function dueLabel(w: Pick<Work, 'due_at'>, now = Date.now()): string {
  if (!w.due_at) return 'No due date'
  return `Due ${whenLabel(w.due_at, now)
    .toLowerCase()
    .replace(/^(mon|tue|wed|thu|fri|sat|sun)/, (d) => d[0].toUpperCase() + d.slice(1))}, ${timeLabel(w.due_at)}`
}

// The page's own clock follows the server's: the gap is measured once from the
// attempt's server_time, so a laptop set five minutes fast doesn't steal time.
export function clockOffset(serverTime: string, receivedAt = Date.now()): number {
  return Date.parse(serverTime) - receivedAt
}

export function secondsLeft(deadline: string, offset: number, now = Date.now()): number {
  return Math.max(0, Math.floor((Date.parse(deadline) - (now + offset)) / 1000))
}

export function toCSV(rows: (string | number | null)[][]): string {
  const cell = (v: string | number | null) => {
    const s = v === null ? '' : String(v)
    // A leading = + - @ makes a spreadsheet run the cell as a formula.
    const safe = /^[=+\-@]/.test(s) ? `'${s}` : s
    return /[",\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe
  }
  return rows.map((r) => r.map(cell).join(',')).join('\n')
}

export function toLocalInput(iso: string | null): string {
  if (!iso) return ''
  const d = new Date(iso)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function fromLocalInput(value: string): string | null {
  return value ? new Date(value).toISOString() : null
}
