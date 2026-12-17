import { useCallback, useEffect, useRef, useState } from 'react'
import { api, handInFile } from '../api/client'
import type { GivenAnswer, Question, Work } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link } from '../hooks/useRoute'
import { Lamp, Plate, PlateKey, Problem, Signal } from '../components/ui'
import { WorkLamp } from './Classwork'
import { clockOffset, dueLabel, secondsLeft } from '../classwork'
import { formatDuration, sizeLabel } from '../lib'

export function TakeWorkPage({ id }: { id: string }) {
  const fetchWork = useCallback(() => api.work(id), [id])
  const work = usePoll<Work>(fetchWork, 3_600_000)
  useLiveFeed({ 'classwork.marked': work.refresh })

  if (!work.data) return <div className="state">{work.error ?? 'loading…'}</div>
  const w = work.data

  if (w.kind === 'test' && !w.attempt) return <BeforeTest work={w} onStarted={work.refresh} />
  if (w.kind === 'test' && w.status === 'in_progress') return <RunningTest work={w} onDone={work.refresh} />
  return <Sheet work={w} onChange={work.refresh} />
}

function BeforeTest({ work: w, onStarted }: { work: Work; onStarted: () => void }) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const closed = w.status === 'missing'

  const start = async () => {
    setBusy(true)
    setProblem(null)
    try {
      // Full screen has to be asked for inside the click, before anything awaits.
      await document.documentElement.requestFullscreen?.().catch(() => undefined)
      await api.startWork(w.id)
      onStarted()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not start')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack" style={{ maxWidth: '40rem' }}>
      <a className="quiet" href={link('classwork')} style={{ justifySelf: 'start' }}>
        ← Classwork
      </a>
      <div>
        <div className="label">Test · {dueLabel(w)}</div>
        <h1>{w.title}</h1>
      </div>
      {w.instructions && (
        <Plate title="Instructions">
          <div style={{ whiteSpace: 'pre-wrap' }}>{w.instructions}</div>
        </Plate>
      )}
      <Plate title="Before you start">
        <ul style={{ margin: 0, paddingLeft: '1.1rem', lineHeight: 1.8 }}>
          <li>
            {w.minutes
              ? `You have ${w.minutes} minutes once you press Start, or until it closes.`
              : 'There is no time limit beyond the closing time.'}
          </li>
          <li>The test opens full screen. Leaving it, or switching tabs, is recorded and your tutor sees it.</li>
          {w.max_leaves > 0 && (
            <li>
              After {w.max_leaves} switch{w.max_leaves === 1 ? '' : 'es'} the test hands itself in.
            </li>
          )}
          <li>Answers save as you go. If your connection drops, carry on; they'll catch up.</li>
          <li>You can start only once.</li>
        </ul>
      </Plate>
      <div className="row row--start">
        <Signal onClick={start} disabled={busy || closed}>
          {closed ? 'This test has closed' : 'Start the test'}
        </Signal>
      </div>
      <Problem text={problem} />
    </div>
  )
}

// A browser can't stop tab switching, so this does the honest version: full screen,
// no paste, every exit sent to the server, which enforces the tutor's limit.
function RunningTest({ work: w, onDone }: { work: Work; onDone: () => void }) {
  const attempt = w.attempt!
  const offset = useRef(clockOffset(attempt.server_time))
  const [left, setLeft] = useState(() =>
    attempt.deadline_at ? secondsLeft(attempt.deadline_at, offset.current) : Infinity,
  )
  const [leaves, setLeaves] = useState(attempt.leaves)
  const [away, setAway] = useState(false)
  const [busy, setBusy] = useState(false)
  const ended = useRef(false)

  const finish = useCallback(async () => {
    if (ended.current) return
    ended.current = true
    setBusy(true)
    try {
      await api.submitWork(attempt.id)
    } catch {
      // Already handed in by the server; either way the test is over.
    }
    await document.exitFullscreen?.().catch(() => undefined)
    onDone()
  }, [attempt.id, onDone])

  const report = useCallback(
    async (kind: string) => {
      if (ended.current) return
      try {
        const r = await api.logEvent(attempt.id, kind)
        setLeaves(r.leaves)
        if (r.submitted) {
          ended.current = true
          await document.exitFullscreen?.().catch(() => undefined)
          onDone()
        }
      } catch {
        // A lost report only means one switch goes uncounted.
      }
    },
    [attempt.id, onDone],
  )

  useEffect(() => {
    if (!attempt.deadline_at) return
    const tick = setInterval(() => {
      const s = secondsLeft(attempt.deadline_at!, offset.current)
      setLeft(s)
      if (s === 0) finish()
    }, 500)
    return () => clearInterval(tick)
  }, [attempt.deadline_at, finish])

  useEffect(() => {
    const hidden = () => {
      if (document.visibilityState === 'hidden') {
        setAway(true)
        report('left')
      } else {
        report('back')
      }
    }
    const fullscreen = () => {
      if (!document.fullscreenElement && !ended.current) report('fullscreen_off')
    }
    const paste = (e: ClipboardEvent) => {
      e.preventDefault()
      report('paste')
    }
    document.addEventListener('visibilitychange', hidden)
    document.addEventListener('fullscreenchange', fullscreen)
    document.addEventListener('paste', paste)
    return () => {
      document.removeEventListener('visibilitychange', hidden)
      document.removeEventListener('fullscreenchange', fullscreen)
      document.removeEventListener('paste', paste)
    }
  }, [report])

  const warn = left < 120

  return (
    <div className="stack" onContextMenu={(e) => e.preventDefault()}>
      <div className="plate row" style={{ position: 'sticky', top: '.5rem', zIndex: 10 }}>
        <div>
          <div className="label">Test in progress</div>
          <div style={{ fontWeight: 500 }}>{w.title}</div>
        </div>
        <div className="row row--start">
          {leaves > 0 && (
            <Lamp hot>
              Left {leaves}
              {w.max_leaves > 0 ? ` of ${w.max_leaves}` : ''} time{(w.max_leaves || leaves) === 1 ? '' : 's'}
            </Lamp>
          )}
          {left !== Infinity && (
            <span
              className={'readout' + (warn ? ' status--unpaid' : '')}
              style={{ fontSize: '1.8rem' }}
              aria-live={warn ? 'polite' : 'off'}
            >
              {formatDuration(left)}
            </span>
          )}
          <Signal
            disabled={busy}
            onClick={() => window.confirm('Hand in now? You cannot change answers afterwards.') && finish()}
          >
            Hand in
          </Signal>
        </div>
      </div>

      {away && (
        <div className="banner" role="alert">
          <span>
            You left the test. That has been recorded
            {w.max_leaves > 0 ? `; after ${w.max_leaves} it hands itself in` : ''}.
          </span>
          <PlateKey
            onClick={() => {
              setAway(false)
              document.documentElement.requestFullscreen?.().catch(() => undefined)
            }}
          >
            Back to full screen
          </PlateKey>
        </div>
      )}

      {w.instructions && (
        <Plate title="Instructions">
          <div style={{ whiteSpace: 'pre-wrap' }}>{w.instructions}</div>
        </Plate>
      )}
      {w.paper && <PaperView work={w} />}
      <Questions work={w} editable />
    </div>
  )
}

// An assignment, or a finished test: answers, the hand-in buttons, and marks when
// they are out.
function Sheet({ work: w, onChange }: { work: Work; onChange: () => void }) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const a = w.attempt
  // Still changeable until the late cut-off, whatever the card says.
  const open = !!w.closes_at && Date.parse(w.closes_at) > Date.now()
    w.status === 'assigned' ||
    w.status === 'in_progress' ||
    (w.status === 'missing' && w.kind === 'assignment' && !!w.closes_at && Date.parse(w.closes_at) > Date.now())
  const editable = w.kind === 'assignment' && !!a && !a.submitted_at && open

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true)
    setProblem(null)
    try {
      await action()
      onChange()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'that did not work')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <a className="quiet" href={link('classwork')} style={{ justifySelf: 'start' }}>
        ← Classwork
      </a>
      <div className="row" style={{ alignItems: 'flex-end' }}>
        <div>
          <div className="label">
            {w.kind === 'test' ? 'Test' : 'Assignment'} · {dueLabel(w)} · {w.points} points
          </div>
          <h1>{w.title}</h1>
        </div>
        <div className="row row--start">
          <WorkLamp work={w} />
          {w.kind === 'assignment' && !a && open && (
            <Signal disabled={busy} onClick={() => run(() => api.startWork(w.id))}>
              Start working
            </Signal>
          )}
          {editable && (
            <Signal disabled={busy} onClick={() => run(() => api.submitWork(a!.id))}>
              Turn in
            </Signal>
          )}
          {w.kind === 'assignment' && a?.submitted_at && !a.graded && open && (
            <PlateKey disabled={busy} onClick={() => run(() => api.unsubmitWork(a.id))}>
              Unsubmit
            </PlateKey>
          )}
        </div>
      </div>
      <Problem text={problem} />

      {a?.feedback && (
        <Plate title="From your tutor">
          <div style={{ whiteSpace: 'pre-wrap' }}>{a.feedback}</div>
        </Plate>
      )}
      {w.instructions && (
        <Plate title="Instructions">
          <div style={{ whiteSpace: 'pre-wrap' }}>{w.instructions}</div>
        </Plate>
      )}
      {w.paper && <PaperView work={w} />}
      {(a || w.kind === 'assignment') && <Questions work={w} editable={editable} />}
    </div>
  )
}

function PaperView({ work: w }: { work: Work }) {
  return (
    <Plate
      title="Question paper"
      aside={
        <a className="quiet" href={api.paperURL(w.id)} target="_blank" rel="noreferrer">
          Open full size
        </a>
      }
    >
      <iframe
        title="Question paper"
        src={api.paperURL(w.id)}
        style={{ width: '100%', height: '70vh', border: 0, borderRadius: 8, background: '#fff' }}
      />
    </Plate>
  )
}

function Questions({ work: w, editable }: { work: Work; editable: boolean }) {
  const given = new Map((w.attempt?.answers ?? []).map((a) => [a.question_id, a]))
  return (
    <div className="stack">
      {(w.questions ?? []).map((q, i) => (
        <QuestionBox
          key={q.id}
          n={i + 1}
          q={q}
          attempt={w.attempt?.id ?? null}
          given={given.get(q.id)}
          editable={editable}
        />
      ))}
    </div>
  )
}

type SaveState = 'idle' | 'saving' | 'saved' | 'failed'

// Each answer saves itself a moment after the student stops typing, and retries,
// so nothing depends on remembering to press Save.
function QuestionBox({
  n,
  q,
  attempt,
  given,
  editable,
}: {
  n: number
  q: Question
  attempt: string | null
  given?: GivenAnswer
  editable: boolean
}) {
  const [picked, setPicked] = useState<number[]>(given?.picked ?? [])
  const [text, setText] = useState(given?.text ?? '')
  const [file, setFile] = useState<{ name: string; size: number } | null>(
    given?.file ? { name: given.file, size: given.file_size ?? 0 } : null,
  )
  const [state, setState] = useState<SaveState>('idle')
  const [progress, setProgress] = useState<number | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)

  const push = (body: { picked?: number[]; text?: string }, tries = 0) => {
    if (!attempt) return
    if (timer.current) clearTimeout(timer.current)
    setState('saving')
    timer.current = setTimeout(
      async () => {
        try {
          await api.saveAnswer(attempt, q.id, body)
          setState('saved')
        } catch {
          setState('failed')
          if (tries < 5) push(body, tries + 1)
        }
      },
      (body.text !== undefined ? 700 : 0) + tries * 2000,
    )
  }

  const choosing = q.kind === 'choice' || q.kind === 'multi'
  const marked = given?.points != null

  return (
    <Plate>
      <div className="row" style={{ alignItems: 'flex-start' }}>
        <div className="legend">
          <b>{String(n).padStart(2, '0')}</b>
          <span>{marked ? `${given!.points} / ${q.points}` : `${q.points} pt${q.points === 1 ? '' : 's'}`}</span>
        </div>
        {editable && state !== 'idle' && (
          <span className={'lamp ' + (state === 'saved' ? 'lamp--on' : state === 'failed' ? 'lamp--warn' : '')}>
            {state === 'saving' ? 'Saving…' : state === 'saved' ? 'Saved' : 'Retrying…'}
          </span>
        )}
      </div>
      <div style={{ margin: '.4rem 0 .7rem', whiteSpace: 'pre-wrap' }}>{q.prompt}</div>

      {choosing && (
        <div className="stack" style={{ gap: '.35rem' }} role={q.kind === 'choice' ? 'radiogroup' : 'group'}>
          {q.choices.map((c, i) => {
            const on = picked.includes(i)
            const right = q.correct?.includes(i)
            return (
              <label
                key={i}
                className="seat"
                aria-pressed={on}
                style={{
                  cursor: editable ? 'pointer' : 'default',
                  boxShadow: right ? '0 0 0 1.5px var(--signal)' : undefined,
                }}
              >
                <span className="row row--start" style={{ flexWrap: 'nowrap' }}>
                  <input
                    type={q.kind === 'choice' ? 'radio' : 'checkbox'}
                    name={q.id}
                    checked={on}
                    disabled={!editable}
                    onChange={() => {
                      const next = q.kind === 'choice' ? [i] : on ? picked.filter((x) => x !== i) : [...picked, i]
                      setPicked(next)
                      push({ picked: next })
                    }}
                  />
                  {c}
                </span>
                {right && <span className="status--paid">✓</span>}
              </label>
            )
          })}
        </div>
      )}

      {(q.kind === 'short' || q.kind === 'long') && (
        <textarea
          className="well"
          rows={q.kind === 'long' ? 6 : 1}
          value={text}
          disabled={!editable}
          placeholder={editable ? 'Your answer' : ''}
          onChange={(e) => {
            setText(e.target.value)
            push({ text: e.target.value })
          }}
          style={{ width: '100%', resize: 'vertical' }}
        />
      )}

      {q.kind === 'file' && (
        <div className="stack" style={{ gap: '.4rem' }}>
          {file && (
            <span>
              ▤ {file.name} <span className="muted">· {sizeLabel(file.size)}</span>
            </span>
          )}
          {editable && attempt && (
            <label className="key" style={{ justifySelf: 'start' }}>
              {file ? 'Replace file' : 'Upload your answer'}
              <input
                type="file"
                hidden
                onChange={async (e) => {
                  const f = e.target.files?.[0]
                  if (!f) return
                  setProgress(0)
                  try {
                    const saved = await handInFile(attempt, q.id, f, setProgress).done
                    setFile({ name: saved.file ?? f.name, size: saved.file_size ?? f.size })
                    setState('saved')
                  } catch {
                    setState('failed')
                  } finally {
                    setProgress(null)
                  }
                }}
              />
            </label>
          )}
          {progress !== null && (
            <div className="meter">
              <span style={{ width: `${Math.round(progress * 100)}%` }} />
            </div>
          )}
        </div>
      )}

      {q.kind === 'short' && q.accepted && q.accepted.length > 0 && (
        <div className="muted" style={{ fontSize: '.8rem', marginTop: '.4rem' }}>
          Accepted: {q.accepted.join(' · ')}
        </div>
      )}
      {given?.note && (
        <div className="muted" style={{ fontSize: '.85rem', marginTop: '.5rem' }}>
          Tutor: {given.note}
        </div>
      )}
    </Plate>
  )
}
