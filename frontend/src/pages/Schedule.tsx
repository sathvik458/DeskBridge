import { useCallback, useState } from 'react'
import { api, localZone } from '../api/client'
import type { ClassForm, ClassPlan, Sitting, Student } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { AsyncPanel } from '../components/AsyncPanel'
import { SittingRow } from '../components/SittingRow'
import { Empty, Plate, PlateKey, Problem, Quiet, Segmented, Signal } from '../components/ui'
import { addDays, startOfDay, todayISO, weekdays, whenLabel } from '../lib'
import { useSignedIn } from '../me'

export function SchedulePage() {
  const me = useSignedIn()
  const [weekOffset, setWeekOffset] = useState(0)
  const from = addDays(startOfDay(), weekOffset * 7).getTime()
  const fetchWeek = useCallback(() => api.meetings(new Date(from), addDays(new Date(from), 7)), [from])
  const week = usePoll<Sitting[]>(fetchWeek, 60_000)
  const plans = usePoll<ClassPlan[]>(api.classes, 120_000)
  const [editing, setEditing] = useState<ClassPlan | 'new' | null>(null)
  const now = Date.now()

  useLiveFeed({
    'class.changed': () => {
      week.refresh()
      plans.refresh()
    },
    'class.attended': week.refresh,
  })

  const tutor = me.role === 'tutor'

  // Group the week by day so it reads like a diary, not a log.
  const days = new Map<string, Sitting[]>()
  for (const m of week.data ?? []) {
    const key = new Date(m.starts_at).toDateString()
    days.set(key, [...(days.get(key) ?? []), m])
  }

  return (
    <div className="stack">
      <div className="row">
        <h1>Schedule</h1>
        {tutor && <Signal onClick={() => setEditing('new')}>New class</Signal>}
      </div>

      {editing && (
        <ClassEditor
          plan={editing === 'new' ? null : editing}
          onDone={() => {
            setEditing(null)
            plans.refresh()
            week.refresh()
          }}
        />
      )}

      <Plate
        index={1}
        title={weekOffset === 0 ? 'Next seven days' : `From ${whenLabel(new Date(from).toISOString(), now)}`}
        aside={
          <div className="row row--start">
            <Quiet onClick={() => setWeekOffset((w) => w - 1)} aria-label="Previous week">
              ← Earlier
            </Quiet>
            {weekOffset !== 0 && <Quiet onClick={() => setWeekOffset(0)}>Now</Quiet>}
            <Quiet onClick={() => setWeekOffset((w) => w + 1)} aria-label="Next week">
              Later →
            </Quiet>
          </div>
        }
      >
        <AsyncPanel poll={week}>
          {() =>
            days.size === 0 ? (
              <Empty>{tutor ? 'No classes in this week. Add one with "New class".' : 'No classes in this week.'}</Empty>
            ) : (
              <div className="stack" style={{ gap: '1.1rem' }}>
                {[...days.entries()].map(([key, list]) => (
                  <div key={key}>
                    <div className="label">{whenLabel(list[0].starts_at, now)}</div>
                    {list.map((m) => (
                      <SittingRow key={m.id} sitting={m} now={now} />
                    ))}
                  </div>
                ))}
              </div>
            )
          }
        </AsyncPanel>
      </Plate>

      <Plate index={2} title={tutor ? 'Your classes' : 'Your classes'}>
        <AsyncPanel poll={plans}>
          {(list) =>
            list.length === 0 ? (
              <Empty>{tutor ? 'A class is a repeating slot, like Mon–Fri at 4pm.' : 'Your tutor has not set up any classes yet.'}</Empty>
            ) : (
              <div>
                {list.map((p) => (
                  <div className="list-row" key={p.id}>
                    <div>
                      <div style={{ fontWeight: 500 }}>{p.title}</div>
                      <div className="muted" style={{ fontSize: '.85rem' }}>
                        {describe(p)}
                        {!p.everyone && ` · ${p.students.length} student${p.students.length === 1 ? '' : 's'}`}
                      </div>
                    </div>
                    {tutor && <Quiet onClick={() => setEditing(p)}>Edit</Quiet>}
                  </div>
                ))}
              </div>
            )
          }
        </AsyncPanel>
      </Plate>
    </div>
  )
}

function describe(p: ClassPlan): string {
  const when = p.days.length === 0 ? `on ${p.first_day}` : p.days.length === 7 ? 'every day' : p.days.map((d) => weekdays[d]).join(', ')
  return `${when} at ${p.starts_at} for ${p.minutes} min`
}

function ClassEditor({ plan, onDone }: { plan: ClassPlan | null; onDone: () => void }) {
  const roster = usePoll<Student[]>(api.students, 300_000)
  const [form, setForm] = useState<ClassForm>(
    plan ?? {
      title: '',
      days: [1, 2, 3, 4, 5],
      starts_at: '16:00',
      minutes: 60,
      zone: localZone(),
      first_day: todayISO(),
      last_day: null,
      join_link: '',
      students: [],
    },
  )
  const [who, setWho] = useState<'everyone' | 'picked'>(plan && !plan.everyone ? 'picked' : 'everyone')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const set = <K extends keyof ClassForm>(key: K, value: ClassForm[K]) => setForm((f) => ({ ...f, [key]: value }))
  const flipDay = (d: number) => set('days', form.days.includes(d) ? form.days.filter((x) => x !== d) : [...form.days, d].sort())

  const save = async (event: React.FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setProblem(null)
    // Named field by field: the server refuses unknown keys, and a plan carries an id.
    const body: ClassForm = {
      title: form.title,
      days: form.days,
      starts_at: form.starts_at,
      minutes: form.minutes,
      zone: form.zone,
      first_day: form.first_day,
      last_day: form.last_day,
      join_link: form.join_link?.trim() || null,
      students: who === 'everyone' ? [] : form.students,
    }
    try {
      if (plan) await api.editClass(plan.id, body)
      else await api.addClass(body)
      onDone()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not save the class')
    } finally {
      setBusy(false)
    }
  }

  const end = async () => {
    if (!plan || !window.confirm(`End ${plan.title}? Past notes and recordings stay.`)) return
    setBusy(true)
    try {
      await api.endClass(plan.id)
      onDone()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not end the class')
      setBusy(false)
    }
  }

  return (
    <Plate title={plan ? `Edit ${plan.title}` : 'New class'}>
      <form className="stack" onSubmit={save}>
        <div className="form-grid">
          <label className="field">
            Name
            <input value={form.title} onChange={(e) => set('title', e.target.value)} placeholder="Class 10 Maths" required />
          </label>
          <label className="field">
            Starts at
            <input type="time" value={form.starts_at} onChange={(e) => set('starts_at', e.target.value)} required />
          </label>
          <label className="field">
            Minutes
            <input type="number" min={5} max={600} value={form.minutes} onChange={(e) => set('minutes', Number(e.target.value))} />
          </label>
          <label className="field">
            From
            <input type="date" value={form.first_day} onChange={(e) => set('first_day', e.target.value)} required />
          </label>
          <label className="field">
            Until (optional)
            <input type="date" value={form.last_day ?? ''} onChange={(e) => set('last_day', e.target.value || null)} />
          </label>
        </div>

        <div className="field">
          Repeats on
          <div className="days" role="group" aria-label="Days of the week">
            {weekdays.map((name, d) => (
              <button key={name} type="button" aria-pressed={form.days.includes(d)} onClick={() => flipDay(d)}>
                {name.slice(0, 2)}
              </button>
            ))}
          </div>
          <span className="muted" style={{ fontSize: '.78rem' }}>
            {form.days.length === 0 ? 'No days picked: a one-off class on the "From" date.' : `Times are in ${form.zone}.`}
          </span>
        </div>

        <label className="field">
          Meeting link (Google Meet, Zoom or Teams)
          <input
            value={form.join_link ?? ''}
            onChange={(e) => set('join_link', e.target.value)}
            placeholder="https://meet.google.com/…"
            inputMode="url"
          />
        </label>

        <div className="field">
          Who comes
          <Segmented
            label="Who comes"
            value={who}
            options={[
              { value: 'everyone', label: 'All my students' },
              { value: 'picked', label: 'Pick students' },
            ]}
            onPick={setWho}
          />
          {who === 'picked' && (
            <div className="register" style={{ marginTop: '.5rem' }}>
              {(roster.data ?? []).map((s) => {
                const picked = form.students.includes(s.id)
                return (
                  <button
                    key={s.id}
                    type="button"
                    className="seat"
                    aria-pressed={picked}
                    onClick={() => set('students', picked ? form.students.filter((x) => x !== s.id) : [...form.students, s.id])}
                  >
                    <span>{s.name}</span>
                    <span className="mono">{picked ? 'in' : ''}</span>
                  </button>
                )
              })}
            </div>
          )}
        </div>

        <div className="row">
          <div className="row row--start">
            <PlateKey type="submit" disabled={busy || form.title.trim() === '' || (who === 'picked' && form.students.length === 0)}>
              {plan ? 'Save changes' : 'Add class'}
            </PlateKey>
            <Quiet onClick={onDone}>Cancel</Quiet>
          </div>
          {plan && (
            <Quiet danger onClick={end} disabled={busy}>
              End this class
            </Quiet>
          )}
        </div>
        <span className="muted" style={{ fontSize: '.8rem' }}>
          Students get a message about it, and reminders 5 minutes before and at the start of every class.
        </span>
        <Problem text={problem} />
      </form>
    </Plate>
  )
}
