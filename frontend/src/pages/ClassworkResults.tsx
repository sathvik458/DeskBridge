import { useCallback, useEffect, useState } from 'react'
import { api } from '../api/client'
import type { Attempt, Question, ResultRow, SimilarPair, Work } from '../api/types'
import { useWorkspace } from '../workspace'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { Empty, Lamp, Plate, PlateKey, Problem, Quiet, Signal } from '../components/ui'
import { WorkLamp } from './Classwork'
import { dueLabel, statusWords, toCSV } from '../classwork'
import { timeLabel, whenLabel } from '../lib'

export function ClassworkResultsPage({ id }: { id: string }) {
  const fetchWork = useCallback(() => api.work(id), [id])
  const fetchRows = useCallback(() => api.results(id), [id])
  const work = usePoll<Work>(fetchWork, 120_000)
  const rows = usePoll<ResultRow[]>(fetchRows, 30_000)
  const [open, setOpen] = useState<string | null>(null)
  const { on } = useWorkspace()

  useLiveFeed({ 'classwork.handed_in': rows.refresh })

  const w = work.data
  const list = rows.data ?? []
  const handedIn = list.filter((r) => r.attempt?.submitted_at)
  const marked = handedIn.filter((r) => r.attempt?.graded)

  const exportCSV = () => {
    if (!w) return
    const header = ['Student', 'Status', 'Score', `Out of ${w.points}`, 'Late', 'Tab switches', 'Handed in']
    const lines = list.map((r) => [
      r.name,
      statusWords[r.status],
      r.attempt?.score ?? null,
      w.points,
      r.attempt?.late ? 'yes' : '',
      r.attempt?.leaves ?? null,
      r.attempt?.submitted_at ?? null,
    ])
    const blob = new Blob([toCSV([header, ...lines])], { type: 'text/csv' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${w.title.replace(/[^\w -]+/g, '')} marks.csv`
    a.click()
    URL.revokeObjectURL(a.href)
  }

  return (
    <div className="stack">
      <a className="quiet" href={link('classwork')} style={{ justifySelf: 'start' }}>
        ← Classwork
      </a>
      <AsyncPanel poll={work}>
        {(w) => (
          <div className="row" style={{ alignItems: 'flex-end' }}>
            <div>
              <div className="label">
                {w.kind === 'test' ? 'Test' : 'Assignment'} · {dueLabel(w)} · {w.points} points
              </div>
              <h1>{w.title}</h1>
            </div>
            <div className="row row--start">
              <a className="key" href={link('classwork-edit', w.id)}>
                Edit
              </a>
              <PlateKey onClick={exportCSV} disabled={list.length === 0}>
                Export marks
              </PlateKey>
              {w.results === 'manual' && (
                <Signal
                  disabled={w.released || marked.length === 0}
                  onClick={async () => {
                    await api.releaseMarks(w.id)
                    work.refresh()
                  }}
                >
                  {w.released ? 'Marks released' : 'Release marks'}
                </Signal>
              )}
            </div>
          </div>
        )}
      </AsyncPanel>

      <div className="tiles">
        <div className="tile">
          <div className="label">Handed in</div>
          <div className="tile__value">
            {handedIn.length}
            <span className="muted" style={{ fontSize: '1rem' }}>
              {' '}
              / {list.length}
            </span>
          </div>
        </div>
        <div className="tile">
          <div className="label">Marked</div>
          <div className="tile__value">{marked.length}</div>
        </div>
        <div className="tile">
          <div className="label">Average</div>
          <div className="tile__value">
            {marked.length
              ? Math.round((marked.reduce((n, r) => n + (r.attempt?.score ?? 0), 0) / marked.length) * 10) / 10
              : '—'}
          </div>
        </div>
      </div>

      {w && w.questions && <QuestionStats work={w} rows={list} />}

      {on('integrity') && w && <CopyCheck id={w.id} handedIn={handedIn.length} />}

      <Plate index={1} title="Students">
        <AsyncPanel poll={rows}>
          {() =>
            list.length === 0 ? (
              <Empty>Nobody is set this yet.</Empty>
            ) : (
              <div className="scroll-x">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Student</th>
                      <th>Status</th>
                      <th className="num">Score</th>
                      <th className="num">Tab switches</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {list.map((r) => (
                      <tr key={r.student_id}>
                        <td>{r.name}</td>
                        <td>
                          <WorkLamp work={{ ...(w as Work), status: r.status, attempt: r.attempt ?? undefined }} />
                          {r.attempt?.auto && (
                            <div className="muted" style={{ fontSize: '.75rem' }}>
                              handed in automatically
                            </div>
                          )}
                        </td>
                        <td className="num">{r.attempt?.score ?? '—'}</td>
                        <td className="num">
                          {r.attempt ? (
                            <span className={r.attempt.leaves > 0 ? 'status--partial' : ''}>{r.attempt.leaves}</span>
                          ) : (
                            '—'
                          )}
                        </td>
                        <td style={{ textAlign: 'right' }}>
                          {r.attempt?.submitted_at && (
                            <Quiet onClick={() => setOpen(open === r.attempt!.id ? null : r.attempt!.id)}>
                              {open === r.attempt.id ? 'Close' : r.attempt.graded ? 'Review' : 'Mark'}
                            </Quiet>
                          )}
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

      {open && w && (
        <MarkingPanel
          key={open}
          attemptID={open}
          work={w}
          onDone={() => {
            rows.refresh()
            const next = list.find((r) => r.attempt?.submitted_at && !r.attempt.graded && r.attempt.id !== open)
            setOpen(next?.attempt?.id ?? null)
          }}
          onReset={() => {
            setOpen(null)
            rows.refresh()
          }}
        />
      )}
    </div>
  )
}

// For choice questions, how many got each one right. A question nobody got is
// usually a badly worded question, not thirty students having a bad day.
function QuestionStats({ work, rows }: { work: Work; rows: ResultRow[] }) {
  const [counts, setCounts] = useState<Record<string, { right: number; seen: number }>>({})
  const done = rows.filter((r) => r.attempt?.submitted_at).map((r) => r.attempt!.id)
  const key = done.join(',')

  useEffect(() => {
    let live = true
    Promise.all(done.map((id) => api.attempt(id).catch(() => null))).then((list) => {
      if (!live) return
      const next: Record<string, { right: number; seen: number }> = {}
      for (const q of work.questions ?? []) {
        if (q.kind !== 'choice' && q.kind !== 'multi' && q.kind !== 'short') continue
        next[q.id] = { right: 0, seen: 0 }
        for (const at of list) {
          const a = at?.answers?.find((x) => x.question_id === q.id)
          if (!at || a?.points == null) continue
          next[q.id].seen++
          if (a.points >= q.points && q.points > 0) next[q.id].right++
        }
      }
      setCounts(next)
    })
    return () => {
      live = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, work.id])

  const auto = (work.questions ?? []).filter((q) => counts[q.id]?.seen)
  if (auto.length === 0) return null

  return (
    <Plate index={2} title="How each question went">
      <div className="stack" style={{ gap: '.5rem' }}>
        {auto.map((q, i) => {
          const c = counts[q.id]
          const pct = Math.round((c.right / c.seen) * 100)
          return (
            <div key={q.id}>
              <div className="row" style={{ fontSize: '.85rem' }}>
                <span>
                  {i + 1}. {q.prompt.slice(0, 80)}
                </span>
                <span className="num muted">
                  {c.right}/{c.seen} right
                </span>
              </div>
              <div className="meter">
                <span style={{ width: `${pct}%`, background: pct < 40 ? 'var(--warn)' : undefined }} />
              </div>
            </div>
          )
        })}
      </div>
    </Plate>
  )
}

function MarkingPanel({
  attemptID,
  work,
  onDone,
  onReset,
}: {
  attemptID: string
  work: Work
  onDone: () => void
  onReset: () => void
}) {
  const [attempt, setAttempt] = useState<Attempt | null>(null)
  const [marks, setMarks] = useState<Record<string, { points: string; note: string }>>({})
  const [feedback, setFeedback] = useState('')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  useEffect(() => {
    api.attempt(attemptID).then(
      (a) => {
        setAttempt(a)
        setFeedback(a.feedback ?? '')
        const m: Record<string, { points: string; note: string }> = {}
        for (const ans of a.answers ?? [])
          m[ans.question_id] = { points: ans.points == null ? '' : String(ans.points), note: ans.note ?? '' }
        setMarks(m)
      },
      (err) => setProblem(err instanceof Error ? err.message : 'could not open it'),
    )
  }, [attemptID])

  if (!attempt)
    return (
      <Plate>
        <Problem text={problem} />
        {!problem && <div className="state">loading…</div>}
      </Plate>
    )

  const save = async (finish: boolean) => {
    setBusy(true)
    setProblem(null)
    try {
      const list = Object.entries(marks)
        .filter(([, m]) => m.points !== '')
        .map(([question_id, m]) => ({ question_id, points: Number(m.points), note: m.note || null }))
      await api.grade(attemptID, list, feedback || null, finish)
      onDone()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not save the marks')
    } finally {
      setBusy(false)
    }
  }

  const total = Object.values(marks).reduce((n, m) => n + (Number(m.points) || 0), 0)

  return (
    <Plate
      title={`Marking ${attempt.student_name}`}
      aside={
        <span className="num">
          {total} / {work.points}
        </span>
      }
    >
      <div className="stack">
        <div className="muted" style={{ fontSize: '.82rem' }}>
          Started {whenLabel(attempt.started_at)} {timeLabel(attempt.started_at)}
          {attempt.submitted_at && ` · handed in ${timeLabel(attempt.submitted_at)}`}
          {attempt.late && ' · late'}
          {attempt.auto && ' · handed in automatically'}
        </div>

        {(attempt.events?.length ?? 0) > 0 && (
          <div className="banner" style={{ fontSize: '.85rem' }}>
            <span>
              <Lamp hot>
                Left the test {attempt.leaves} time{attempt.leaves === 1 ? '' : 's'}
              </Lamp>
              <div className="muted" style={{ marginTop: '.2rem' }}>
                {attempt.events!.map((e) => `${timeLabel(e.at)} ${e.kind.replace('_', ' ')}`).join(' · ')}
              </div>
            </span>
          </div>
        )}

        {(work.questions ?? []).map((q, i) => (
          <AnswerRow
            key={q.id}
            n={i + 1}
            q={q}
            attempt={attempt}
            mark={marks[q.id] ?? { points: '', note: '' }}
            onMark={(m) => setMarks({ ...marks, [q.id]: m })}
          />
        ))}

        <label className="field">
          Feedback for {attempt.student_name.split(' ')[0]}
          <textarea rows={2} value={feedback} onChange={(e) => setFeedback(e.target.value)} />
        </label>

        <div className="row">
          <div className="row row--start">
            <Signal onClick={() => save(true)} disabled={busy}>
              Finish marking
            </Signal>
            <PlateKey onClick={() => save(false)} disabled={busy}>
              Save for later
            </PlateKey>
          </div>
          <Quiet
            danger
            onClick={async () => {
              if (!window.confirm(`Let ${attempt.student_name} start again? Their answers will be cleared.`)) return
              await api.retake(attemptID)
              onReset()
            }}
          >
            Allow a retake
          </Quiet>
        </div>
        <Problem text={problem} />
      </div>
    </Plate>
  )
}

function AnswerRow({
  n,
  q,
  attempt,
  mark,
  onMark,
}: {
  n: number
  q: Question
  attempt: Attempt
  mark: { points: string; note: string }
  onMark: (m: { points: string; note: string }) => void
}) {
  const a = attempt.answers?.find((x) => x.question_id === q.id)
  const choosing = q.kind === 'choice' || q.kind === 'multi'

  return (
    <div className="plate" style={{ background: 'var(--plate-2)' }}>
      <div className="row" style={{ alignItems: 'flex-start' }}>
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="legend">
            <b>{String(n).padStart(2, '0')}</b>
            <span>{q.points} pts</span>
          </div>
          <div style={{ margin: '.3rem 0 .5rem', whiteSpace: 'pre-wrap' }}>{q.prompt}</div>

          {choosing && (
            <div className="stack" style={{ gap: '.2rem' }}>
              {q.choices.map((c, i) => {
                const picked = a?.picked?.includes(i)
                const right = q.correct?.includes(i)
                return (
                  <div
                    key={i}
                    style={{ fontSize: '.9rem' }}
                    className={right ? 'status--paid' : picked ? 'status--unpaid' : 'muted'}
                  >
                    {picked ? '●' : '○'} {c} {right && '✓'}
                  </div>
                )
              })}
            </div>
          )}
          {(q.kind === 'short' || q.kind === 'long') && (
            <div style={{ whiteSpace: 'pre-wrap', padding: '.5rem .7rem', borderRadius: 8, background: 'var(--well)' }}>
              {a?.text?.trim() ? a.text : <span className="muted">No answer</span>}
            </div>
          )}
          {q.kind === 'short' && (q.accepted?.length ?? 0) > 0 && (
            <div className="muted" style={{ fontSize: '.8rem', marginTop: '.3rem' }}>
              Accepted: {q.accepted!.join(' · ')}
            </div>
          )}
          {q.kind === 'file' &&
            (a?.file ? (
              <a className="quiet" href={api.answerFileURL(attempt.id, q.id)} target="_blank" rel="noreferrer">
                ▤ {a.file}
              </a>
            ) : (
              <span className="muted">Nothing uploaded</span>
            ))}
        </div>

        <div className="stack" style={{ gap: '.3rem', width: '9rem' }}>
          <label className="row row--start" style={{ gap: '.3rem', fontSize: '.8rem' }}>
            <input
              className="well"
              type="number"
              min={0}
              max={q.points}
              style={{ width: '4.5rem', padding: '.3rem .5rem' }}
              value={mark.points}
              onChange={(e) => onMark({ ...mark, points: e.target.value })}
              aria-label={`Points for question ${n}`}
            />
            / {q.points}
          </label>
          <input
            className="well"
            style={{ padding: '.3rem .5rem', fontSize: '.8rem' }}
            placeholder="Note"
            value={mark.note}
            onChange={(e) => onMark({ ...mark, note: e.target.value })}
          />
        </div>
      </div>
    </div>
  )
}

// Run on demand rather than on every visit: it reads every written answer.
function CopyCheck({ id, handedIn }: { id: string; handedIn: number }) {
  const [pairs, setPairs] = useState<SimilarPair[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const run = async () => {
    setBusy(true)
    setProblem(null)
    try {
      setPairs(await api.similar(id))
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not run the check')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Plate
      index={3}
      title="Answer check"
      aside={
        <PlateKey small onClick={run} disabled={busy || handedIn < 2}>
          {pairs ? 'Run again' : 'Check written answers'}
        </PlateKey>
      }
    >
      {pairs === null ? (
        <div className="muted" style={{ fontSize: '.85rem' }}>
          Compares written answers between students, question by question. Wording from the question and phrasing most
          of the class used are ignored. It flags; you decide.
        </div>
      ) : pairs.length === 0 ? (
        <Empty>No answers look copied.</Empty>
      ) : (
        <div>
          {pairs.map((p) => (
            <div className="list-row" key={`${p.question_id}-${p.a.id}-${p.b.id}`} style={{ alignItems: 'flex-start' }}>
              <span style={{ minWidth: 0 }}>
                <b style={{ fontWeight: 500 }}>
                  {p.a.name} &amp; {p.b.name}
                </b>{' '}
                <span className="muted">· question {p.question}</span>
                <div className="muted" style={{ fontSize: '.82rem', marginTop: '.2rem' }}>
                  “{p.shared.length > 160 ? p.shared.slice(0, 160) + '…' : p.shared}”
                </div>
              </span>
              <Lamp hot={p.score >= 0.85}>{Math.round(p.score * 100)}% shared</Lamp>
            </div>
          ))}
        </div>
      )}
      <Problem text={problem} />
    </Plate>
  )
}
