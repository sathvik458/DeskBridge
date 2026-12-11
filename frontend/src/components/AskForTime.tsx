import { useState } from 'react'
import { api } from '../api/client'
import { Lamp, PlateKey, Problem } from './ui'

// A one-to-one student asks for a slot; the tutor books it with one press, and
// it becomes a class like any other, reminders and all.
export function AskForTime({ onSent }: { onSent?: () => void }) {
  const [open, setOpen] = useState(false)
  const [when, setWhen] = useState('')
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  if (!open) {
    return (
      <div className="row row--start">
        <PlateKey type="button" onClick={() => setOpen(true)}>
          Ask for a class time
        </PlateKey>
        {sent && <Lamp on>Sent</Lamp>}
      </div>
    )
  }

  const send = async (event: React.FormEvent) => {
    event.preventDefault()
    if (when === '') return
    setBusy(true)
    setProblem(null)
    try {
      await api.sendMessage(note.trim(), 'timing_request', { proposed_at: new Date(when).toISOString() })
      setSent(true)
      setOpen(false)
      setWhen('')
      setNote('')
      onSent?.()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'that did not send')
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="stack" style={{ gap: '.7rem' }} onSubmit={send}>
      <label className="field">
        When would suit you?
        <input type="datetime-local" value={when} onChange={(e) => setWhen(e.target.value)} required />
      </label>
      <label className="field">
        Anything to add (optional)
        <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="e.g. before Friday's test" />
      </label>
      <div className="row row--start">
        <PlateKey type="submit" disabled={busy || when === ''}>
          Send request
        </PlateKey>
        <button type="button" className="quiet" onClick={() => setOpen(false)}>
          Cancel
        </button>
      </div>
      <Problem text={problem} />
    </form>
  )
}
