import { useCallback, useEffect, useRef, useState } from 'react'
import { api, uploadPaper } from '../api/client'
import type { QuestionDraft, QuestionKind, Student, Work, WorkForm } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { link, useRoute } from '../hooks/useRoute'
import { Empty, Plate, PlateKey, Problem, Quiet, Segmented, Signal, Switch } from '../components/ui'
import { fromLocalInput, kindNames, toLocalInput } from '../classwork'

const blankQuestion = (kind: QuestionKind): QuestionDraft => ({
  kind,
  prompt: '',
  choices: kind === 'choice' || kind === 'multi' ? ['', ''] : [],
  correct: [],
  accepted: [],
  points: kind === 'long' || kind === 'file' ? 5 : 1,
})

function formOf(w: Work): WorkForm {
  return {
    kind: w.kind,
    title: w.title,
    instructions: w.instructions,
    opens_at: w.opens_at,
    due_at: w.due_at,
    late_until: w.late_until,
    minutes: w.minutes,
    students: w.everyone ? [] : (w.students ?? []),
    shuffle: w.shuffle,
    results: w.results,
    max_leaves: w.max_leaves,
    questions: (w.questions ?? []).map((q) => ({
      kind: q.kind,
      prompt: q.prompt,
      choices: q.choices,
      correct: q.correct ?? [],
      accepted: q.accepted ?? [],
      points: q.points,
    })),
  }
}

export function ClassworkEditorPage({ id }: { id: string }) {
  const fresh = id.startsWith('new-')
  const fetchWork = useCallback(() => api.work(id), [id])
  const existing = usePoll<Work>(fetchWork, 3_600_000, !fresh)

  if (fresh) return <Editor start={null} kind={id === 'new-test' ? 'test' : 'assignment'} />
  if (!existing.data) return <div className="state">{existing.error ?? 'loading…'}</div>
  return <Editor key={existing.data.id} start={existing.data} kind={existing.data.kind} />
}

function Editor({ start, kind }: { start: Work | null; kind: 'assignment' | 'test' }) {
  const [, go] = useRoute()
  const roster = usePoll<Student[]>(api.students, 300_000)
  const [work, setWork] = useState<Work | null>(start)
  const [form, setForm] = useState<WorkForm>(
    start
      ? formOf(start)
      : {
          kind,
          title: '',
          instructions: '',
          opens_at: null,
          due_at: null,
          late_until: null,
          minutes: kind === 'test' ? 30 : 0,
          students: [],
          shuffle: false,
          results: kind === 'test' ? 'after_due' : 'on_submit',
          max_leaves: kind === 'test' ? 2 : 0,
          questions: [],
        },
  )
  const [who, setWho] = useState<'everyone' | 'picked'>(form.students.length > 0 ? 'picked' : 'everyone')
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const [locked, setLocked] = useState(false)
  const paperPicker = useRef<HTMLInputElement>(null)

  const set = <K extends keyof WorkForm>(key: K, value: WorkForm[K]) => setForm((f) => ({ ...f, [key]: value }))
  const questions = form.questions ?? []
  const setQuestion = (i: number, q: QuestionDraft) =>
    set(
      'questions',
      questions.map((x, j) => (j === i ? q : x)),
    )
  const total = questions.reduce((n, q) => n + (Number(q.points) || 0), 0)
  const published = work?.state === 'published'

  // Leaving with unsaved edits loses them, so the browser asks first.
  const dirty = useRef(false)
  useEffect(() => {
    dirty.current = true
  }, [form])
  useEffect(() => {
    dirty.current = false
    const warn = (e: BeforeUnloadEvent) => {
      if (dirty.current) e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [])

  const body = (withQuestions: boolean): WorkForm => ({
    ...form,
    students: who === 'everyone' ? [] : form.students,
    late_until: form.kind === 'test' ? null : form.late_until,
    questions: withQuestions ? questions : undefined,
  })

  const save = async (): Promise<Work | null> => {
    setBusy(true)
    setProblem(null)
    setNote(null)
    let message = 'Saved'
    try {
      let saved: Work
      if (work) {
        try {
          saved = await api.saveWork(work.id, body(!locked))
        } catch (err) {
          // Someone has started, so the questions are frozen. Save the rest.
          if (err instanceof Error && /locked/.test(err.message)) {
            setLocked(true)
            saved = await api.saveWork(work.id, body(false))
            message = 'Saved the settings. Questions are locked because a student has started.'
          } else throw err
        }
      } else {
        saved = await api.addWork(body(true))
        window.history.replaceState(null, '', link('classwork-edit', saved.id))
      }
      setWork(saved)
      dirty.current = false
      setNote(message)
      return saved
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not save')
      return null
    } finally {
      setBusy(false)
    }
  }

  const publish = async () => {
    const saved = await save()
    if (!saved) return
    setBusy(true)
    try {
      await api.publishWork(saved.id)
      dirty.current = false
      go('classwork-results', saved.id)
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not publish')
    } finally {
      setBusy(false)
    }
  }

  const attachPaper = async (file: File) => {
    const saved = work ?? (await save())
    if (!saved) return
    setBusy(true)
    try {
      setWork(await uploadPaper(saved.id, file, () => undefined).done)
      setNote('Question paper attached')
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not attach the paper')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <a className="quiet" href={link('classwork')} style={{ justifySelf: 'start' }}>
        ← Classwork
      </a>
      <div className="row">
        <h1>{work ? (published ? 'Edit' : 'Draft') : form.kind === 'test' ? 'New test' : 'New assignment'}</h1>
        <div className="row row--start">
          <PlateKey onClick={save} disabled={busy}>
            {published ? 'Save changes' : 'Save draft'}
          </PlateKey>
          {!published && (
            <Signal onClick={publish} disabled={busy || !form.title.trim() || !form.due_at}>
              Publish
            </Signal>
          )}
          {work && published && (
            <a className="quiet" href={link('classwork-results', work.id)}>
              Results →
            </a>
          )}
        </div>
      </div>
      {note && <div className="muted">{note}</div>}
      <Problem text={problem} />

      <Plate index={1} title="About it">
        <div className="stack">
          <Segmented
            label="Kind"
            value={form.kind}
            options={[
              { value: 'assignment', label: 'Assignment' },
              { value: 'test', label: 'Timed test' },
            ]}
            onPick={(k) => set('kind', k)}
          />
          <label className="field">
            Title
            <input
              value={form.title}
              maxLength={120}
              onChange={(e) => set('title', e.target.value)}
              placeholder="Chapter 4: Light"
            />
          </label>
          <label className="field">
            Instructions
            <textarea
              rows={3}
              value={form.instructions}
              onChange={(e) => set('instructions', e.target.value)}
              placeholder="What to do, what to read first, how it's marked."
            />
          </label>
          <div className="row row--start">
            <PlateKey type="button" onClick={() => paperPicker.current?.click()} disabled={busy}>
              {work?.paper ? 'Replace question paper' : 'Attach a question paper (PDF)'}
            </PlateKey>
            {work?.paper && (
              <a className="quiet" href={api.paperURL(work.id)} target="_blank" rel="noreferrer">
                {work.paper}
              </a>
            )}
            <input
              ref={paperPicker}
              type="file"
              accept="application/pdf"
              hidden
              onChange={(e) => e.target.files?.[0] && attachPaper(e.target.files[0])}
            />
          </div>
        </div>
      </Plate>

      <Plate index={2} title="When">
        <div className="form-grid">
          <label className="field">
            Opens (optional)
            <input
              type="datetime-local"
              value={toLocalInput(form.opens_at)}
              onChange={(e) => set('opens_at', fromLocalInput(e.target.value))}
            />
          </label>
          <label className="field">
            Due
            <input
              type="datetime-local"
              value={toLocalInput(form.due_at)}
              onChange={(e) => set('due_at', fromLocalInput(e.target.value))}
            />
          </label>
          {form.kind === 'assignment' ? (
            <label className="field">
              Accept late until (optional)
              <input
                type="datetime-local"
                value={toLocalInput(form.late_until)}
                onChange={(e) => set('late_until', fromLocalInput(e.target.value))}
              />
            </label>
          ) : (
            <label className="field">
              Time limit (minutes, 0 for none)
              <input
                type="number"
                min={0}
                max={600}
                value={form.minutes}
                onChange={(e) => set('minutes', Number(e.target.value))}
              />
            </label>
          )}
        </div>
      </Plate>

      <Plate index={3} title="Who and how">
        <div className="stack">
          <Segmented
            label="Who"
            value={who}
            options={[
              { value: 'everyone', label: 'Everyone' },
              { value: 'picked', label: 'Pick students' },
            ]}
            onPick={setWho}
          />
          {who === 'picked' && (
            <div className="register">
              {(roster.data ?? []).map((s) => {
                const picked = form.students.includes(s.id)
                return (
                  <button
                    key={s.id}
                    type="button"
                    className="seat"
                    aria-pressed={picked}
                    onClick={() =>
                      set('students', picked ? form.students.filter((x) => x !== s.id) : [...form.students, s.id])
                    }
                  >
                    <span>{s.name}</span>
                  </button>
                )
              })}
            </div>
          )}
          <div className="field">
            Marks show to students
            <Segmented
              label="Results"
              value={form.results}
              options={[
                { value: 'on_submit', label: 'As soon as marked' },
                { value: 'after_due', label: 'After the due time' },
                { value: 'manual', label: 'When I release them' },
              ]}
              onPick={(r) => set('results', r)}
            />
          </div>
          <div className="list-row">
            <span>Shuffle question order for each student</span>
            <Switch on={form.shuffle} label="Shuffle" onFlip={() => set('shuffle', !form.shuffle)} />
          </div>
          {form.kind === 'test' && (
            <div className="list-row">
              <span>
                Hand in automatically after this many tab switches
                <div className="muted" style={{ fontSize: '.8rem' }}>
                  0 counts them without acting. Every switch is shown to you either way.
                </div>
              </span>
              <input
                className="well"
                type="number"
                min={0}
                max={50}
                style={{ width: '5rem' }}
                value={form.max_leaves}
                onChange={(e) => set('max_leaves', Number(e.target.value))}
              />
            </div>
          )}
        </div>
      </Plate>

      <Plate index={4} title={`Questions · ${total} points`}>
        <div className="stack">
          {locked && <div className="muted">Locked: a student has started.</div>}
          {questions.length === 0 && (
            <Empty>Add questions, or attach a PDF paper and a file question for the answer sheet.</Empty>
          )}
          {questions.map((q, i) => (
            <QuestionCard
              key={i}
              n={i + 1}
              q={q}
              disabled={locked}
              onChange={(next) => setQuestion(i, next)}
              onMove={(by) => {
                const j = i + by
                if (j < 0 || j >= questions.length) return
                const next = [...questions]
                ;[next[i], next[j]] = [next[j], next[i]]
                set('questions', next)
              }}
              onRemove={() =>
                set(
                  'questions',
                  questions.filter((_, j) => j !== i),
                )
              }
            />
          ))}
          {!locked && (
            <div className="row row--start">
              <span className="label">Add</span>
              {(Object.keys(kindNames) as QuestionKind[]).map((k) => (
                <PlateKey
                  key={k}
                  small
                  type="button"
                  onClick={() => set('questions', [...questions, blankQuestion(k)])}
                >
                  {kindNames[k]}
                </PlateKey>
              ))}
            </div>
          )}
        </div>
      </Plate>

      {work && (
        <div className="row row--start">
          <Quiet
            danger
            onClick={async () => {
              if (!window.confirm(`Remove "${form.title}"? Students' work on it stays on the server.`)) return
              await api.removeWork(work.id)
              dirty.current = false
              go('classwork')
            }}
          >
            Remove this {form.kind}
          </Quiet>
        </div>
      )}
    </div>
  )
}

function QuestionCard({
  n,
  q,
  disabled,
  onChange,
  onMove,
  onRemove,
}: {
  n: number
  q: QuestionDraft
  disabled: boolean
  onChange: (q: QuestionDraft) => void
  onMove: (by: number) => void
  onRemove: () => void
}) {
  const choosing = q.kind === 'choice' || q.kind === 'multi'

  const flip = (i: number) => {
    if (q.kind === 'choice') onChange({ ...q, correct: [i] })
    else onChange({ ...q, correct: q.correct.includes(i) ? q.correct.filter((x) => x !== i) : [...q.correct, i] })
  }

  return (
    <fieldset className="plate" disabled={disabled} style={{ background: 'var(--plate-2)', border: 0, margin: 0 }}>
      <div className="row">
        <span className="legend">
          <b>{String(n).padStart(2, '0')}</b>
          <span>{kindNames[q.kind]}</span>
        </span>
        <span className="row row--start">
          <label className="row row--start" style={{ gap: '.3rem', fontSize: '.8rem' }}>
            <input
              className="well"
              type="number"
              min={0}
              max={1000}
              style={{ width: '4.5rem', padding: '.3rem .5rem' }}
              value={q.points}
              onChange={(e) => onChange({ ...q, points: Number(e.target.value) })}
            />
            pts
          </label>
          <Quiet onClick={() => onMove(-1)} aria-label="Move up">
            ↑
          </Quiet>
          <Quiet onClick={() => onMove(1)} aria-label="Move down">
            ↓
          </Quiet>
          <Quiet danger onClick={onRemove}>
            Remove
          </Quiet>
        </span>
      </div>

      <label className="field" style={{ marginTop: '.6rem' }}>
        <span className="visually-hidden">Question</span>
        <textarea
          rows={2}
          value={q.prompt}
          onChange={(e) => onChange({ ...q, prompt: e.target.value })}
          placeholder="Write the question"
        />
      </label>

      {choosing && (
        <div className="stack" style={{ gap: '.4rem', marginTop: '.6rem' }}>
          {q.choices.map((c, i) => (
            <div className="row row--start" key={i} style={{ flexWrap: 'nowrap' }}>
              <input
                type={q.kind === 'choice' ? 'radio' : 'checkbox'}
                checked={q.correct.includes(i)}
                onChange={() => flip(i)}
                aria-label={`Choice ${i + 1} is correct`}
              />
              <input
                className="well"
                value={c}
                placeholder={`Choice ${i + 1}`}
                onChange={(e) => onChange({ ...q, choices: q.choices.map((x, j) => (j === i ? e.target.value : x)) })}
              />
              {q.choices.length > 2 && (
                <Quiet
                  onClick={() =>
                    onChange({
                      ...q,
                      choices: q.choices.filter((_, j) => j !== i),
                      correct: q.correct.filter((x) => x !== i).map((x) => (x > i ? x - 1 : x)),
                    })
                  }
                >
                  ✕
                </Quiet>
              )}
            </div>
          ))}
          {q.choices.length < 10 && (
            <Quiet onClick={() => onChange({ ...q, choices: [...q.choices, ''] })} style={{ justifySelf: 'start' }}>
              + Add a choice
            </Quiet>
          )}
          <span className="muted" style={{ fontSize: '.78rem' }}>
            Tick the right answer{q.kind === 'multi' ? 's' : ''}; it's marked for you.
          </span>
        </div>
      )}

      {q.kind === 'short' && (
        <label className="field" style={{ marginTop: '.6rem' }}>
          Accepted answers, separated by | (leave empty to mark by hand)
          <input
            value={q.accepted.join(' | ')}
            placeholder="photosynthesis | photo-synthesis"
            onChange={(e) => onChange({ ...q, accepted: e.target.value.split('|').map((x) => x.trim()) })}
          />
        </label>
      )}

      {(q.kind === 'long' || q.kind === 'file') && (
        <div className="muted" style={{ fontSize: '.8rem', marginTop: '.5rem' }}>
          {q.kind === 'file'
            ? 'Students upload a file (PDF, photo of their working…), up to 25 MB.'
            : 'You mark this one.'}
        </div>
      )}
    </fieldset>
  )
}
