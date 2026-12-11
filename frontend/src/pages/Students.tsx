import { useCallback, useState } from 'react'
import { api } from '../api/client'
import type { SetupCode, Student } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { link } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { Empty, Lamp, Plate, PlateKey, Problem, Quiet, Segmented, Signal } from '../components/ui'
import { fromMinor, money, toMinor } from '../money'
import { dayLabel, todayISO } from '../lib'

export function StudentsPage() {
  const [showGone, setShowGone] = useState(false)
  const fetchRoster = useCallback(() => api.students(showGone), [showGone])
  const roster = usePoll<Student[]>(fetchRoster, 60_000)
  const [adding, setAdding] = useState(false)
  const [code, setCode] = useState<SetupCode | null>(null)
  const [editing, setEditing] = useState<Student | null>(null)

  return (
    <div className="stack">
      <div className="row">
        <h1>Students</h1>
        <Signal onClick={() => setAdding(true)}>Add a student</Signal>
      </div>

      {code && <CodeCard code={code} onDone={() => setCode(null)} />}

      {adding && (
        <AddStudent
          onCancel={() => setAdding(false)}
          onAdded={(made) => {
            setAdding(false)
            setCode(made)
            roster.refresh()
          }}
        />
      )}

      {editing && (
        <EditStudent
          student={editing}
          onClose={() => {
            setEditing(null)
            roster.refresh()
          }}
          onCode={(made) => {
            setEditing(null)
            setCode(made)
            roster.refresh()
          }}
        />
      )}

      <Plate
        index={1}
        title="Your students"
        aside={
          <Segmented
            label="Which students"
            value={showGone ? 'all' : 'current'}
            options={[
              { value: 'current', label: 'Current' },
              { value: 'all', label: 'Include past' },
            ]}
            onPick={(v) => setShowGone(v === 'all')}
          />
        }
      >
        <AsyncPanel poll={roster}>
          {(list) =>
            list.length === 0 ? (
              <Empty>Add your first student. You'll get a code to send them on WhatsApp.</Empty>
            ) : (
              <div className="scroll-x">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Account</th>
                      <th className="num">Monthly fee</th>
                      <th>Since</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {list.map((s) => (
                      <tr key={s.id} className={s.archived ? 'muted' : undefined}>
                        <td>
                          <div style={{ fontWeight: 500 }}>{s.name}</div>
                          <div className="mono">
                            {s.username}
                            {s.phone && ` · ${s.phone}`}
                          </div>
                        </td>
                        <td>
                          {s.archived ? (
                            <Lamp>Left</Lamp>
                          ) : s.claimed ? (
                            <Lamp on>Active</Lamp>
                          ) : s.code_live ? (
                            <Lamp hot>Code sent</Lamp>
                          ) : (
                            <Lamp warn>Code expired</Lamp>
                          )}
                        </td>
                        <td className="num">{s.fee_minor > 0 ? money(s.fee_minor, s.currency) : 'Free'}</td>
                        <td>{dayLabel(s.joined_on)}</td>
                        <td style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                          <a className="quiet" href={link('messages', s.id)}>
                            Message
                          </a>
                          {'  '}
                          <Quiet onClick={() => setEditing(s)} style={{ marginLeft: '.8rem' }}>
                            Edit
                          </Quiet>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )
          }
        </AsyncPanel>
      </Plate>
    </div>
  )
}

function CodeCard({ code, onDone }: { code: SetupCode; onDone: () => void }) {
  const [copied, setCopied] = useState(false)
  const origin = window.location.origin
  const text =
    `Hi ${code.student.name.split(' ')[0]}, here is how to join my classes on Deskbridge:\n` +
    `${origin}\nUsername: ${code.student.username}\nSetup code: ${code.setup_code}\n` +
    `Choose "Join with a code", then pick your own password. The code works once, until ${dayLabel(code.expires_at)}.`

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return (
    <Plate title={`Send this to ${code.student.name}`}>
      <div className="stack" style={{ gap: '.8rem' }}>
        <div className="code">{code.setup_code}</div>
        <div className="muted" style={{ fontSize: '.85rem' }}>
          Username <b>{code.student.username}</b> &middot; works once, until {dayLabel(code.expires_at)}. We only show it
          now; if it's lost, make a new one.
        </div>
        <div className="row row--start">
          <PlateKey onClick={copy}>{copied ? 'Copied' : 'Copy invite'}</PlateKey>
          <a className="key" href={`https://wa.me/?text=${encodeURIComponent(text)}`} target="_blank" rel="noreferrer">
            Share on WhatsApp
          </a>
          <Quiet onClick={onDone}>Done</Quiet>
        </div>
      </div>
    </Plate>
  )
}

function AddStudent({ onAdded, onCancel }: { onAdded: (c: SetupCode) => void; onCancel: () => void }) {
  const [name, setName] = useState('')
  const [phone, setPhone] = useState('')
  const [fee, setFee] = useState('')
  const [currency, setCurrency] = useState('INR')
  const [joined, setJoined] = useState(todayISO())
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const save = async (event: React.FormEvent) => {
    event.preventDefault()
    const minor = fee.trim() === '' ? 0 : toMinor(fee)
    if (minor === null) {
      setProblem('the fee should be a plain amount, like 3000 or 2500.50')
      return
    }
    setBusy(true)
    setProblem(null)
    try {
      onAdded(
        await api.addStudent({
          name,
          phone: phone.trim() || null,
          fee_minor: minor,
          currency,
          joined_on: joined,
        }),
      )
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not add them')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Plate title="New student">
      <form className="stack" onSubmit={save}>
        <div className="form-grid">
          <label className="field">
            Full name
            <input value={name} onChange={(e) => setName(e.target.value)} required autoFocus />
          </label>
          <label className="field">
            Phone (optional)
            <input value={phone} onChange={(e) => setPhone(e.target.value)} inputMode="tel" />
          </label>
          <label className="field">
            Monthly fee
            <input value={fee} onChange={(e) => setFee(e.target.value)} inputMode="decimal" placeholder="3000" />
          </label>
          <label className="field">
            Currency
            <input value={currency} onChange={(e) => setCurrency(e.target.value.toUpperCase())} maxLength={3} />
          </label>
          <label className="field">
            Joined on
            <input type="date" value={joined} onChange={(e) => setJoined(e.target.value)} />
          </label>
        </div>
        <div className="row row--start">
          <PlateKey type="submit" disabled={busy || name.trim() === ''}>
            Add and make a code
          </PlateKey>
          <Quiet onClick={onCancel}>Cancel</Quiet>
        </div>
        <Problem text={problem} />
      </form>
    </Plate>
  )
}

function EditStudent({ student, onClose, onCode }: { student: Student; onClose: () => void; onCode: (c: SetupCode) => void }) {
  const [name, setName] = useState(student.name)
  const [phone, setPhone] = useState(student.phone ?? '')
  const [fee, setFee] = useState(fromMinor(student.fee_minor))
  const [note, setNote] = useState(student.note ?? '')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true)
    setProblem(null)
    try {
      await action()
      onClose()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not save')
    } finally {
      setBusy(false)
    }
  }

  const save = (event: React.FormEvent) => {
    event.preventDefault()
    const minor = toMinor(fee || '0')
    if (minor === null) {
      setProblem('the fee should be a plain amount')
      return
    }
    run(() => api.editStudent(student.id, { name, phone: phone || null, fee_minor: minor, note: note || null }))
  }

  return (
    <Plate title={`Edit ${student.name}`}>
      <form className="stack" onSubmit={save}>
        <div className="form-grid">
          <label className="field">
            Full name
            <input value={name} onChange={(e) => setName(e.target.value)} required />
          </label>
          <label className="field">
            Phone
            <input value={phone} onChange={(e) => setPhone(e.target.value)} inputMode="tel" />
          </label>
          <label className="field">
            Monthly fee ({student.currency})
            <input value={fee} onChange={(e) => setFee(e.target.value)} inputMode="decimal" />
          </label>
          <label className="field">
            Private note
            <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="only you see this" />
          </label>
        </div>
        <div className="row">
          <div className="row row--start">
            <PlateKey type="submit" disabled={busy}>
              Save
            </PlateKey>
            <Quiet onClick={onClose}>Cancel</Quiet>
          </div>
          <div className="row row--start">
            <Quiet
              disabled={busy}
              onClick={async () => {
                try {
                  onCode(await api.newCode(student.id))
                } catch (err) {
                  setProblem(err instanceof Error ? err.message : 'could not make a code')
                }
              }}
            >
              {student.claimed ? 'Reset password with a code' : 'Make a new code'}
            </Quiet>
            <Quiet danger disabled={busy} onClick={() => run(() => api.editStudent(student.id, { archived: !student.archived }))}>
              {student.archived ? 'Bring back' : 'Mark as left'}
            </Quiet>
          </div>
        </div>
        <Problem text={problem} />
      </form>
    </Plate>
  )
}
