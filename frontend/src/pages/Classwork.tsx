import { useState } from 'react'
import { api } from '../api/client'
import type { Work, WorkStatus } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link, useRoute } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { Empty, Lamp, Plate, PlateKey, Quiet, Segmented, Signal } from '../components/ui'
import { dueLabel, statusWords } from '../classwork'
import { useSignedIn } from '../me'

export function ClassworkPage() {
  return useSignedIn().role === 'tutor' ? <TutorClasswork /> : <StudentClasswork />
}

function TutorClasswork() {
  const list = usePoll<Work[]>(api.classwork, 60_000)
  const [, go] = useRoute()
  const [busy, setBusy] = useState(false)

  useLiveFeed({ 'classwork.handed_in': list.refresh, 'classwork.set': list.refresh })

  const copy = async (id: string) => {
    setBusy(true)
    try {
      const made = await api.duplicateWork(id)
      go('classwork-edit', made.id)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <div className="row">
        <h1>Classwork</h1>
        <div className="row row--start">
          <PlateKey onClick={() => go('classwork-edit', 'new-assignment')}>New assignment</PlateKey>
          <Signal onClick={() => go('classwork-edit', 'new-test')}>New test</Signal>
        </div>
      </div>

      <Plate index={1} title="Everything you've set">
        <AsyncPanel poll={list}>
          {(items) =>
            items.length === 0 ? (
              <Empty>Set homework with a deadline, or a timed test that locks to one tab.</Empty>
            ) : (
              <div className="scroll-x">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Title</th>
                      <th>When</th>
                      <th className="num">Handed in</th>
                      <th className="num">To mark</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {items.map((w) => (
                      <tr key={w.id}>
                        <td>
                          <a
                            className="quiet"
                            href={link(w.state === 'draft' ? 'classwork-edit' : 'classwork-results', w.id)}
                          >
                            {w.title}
                          </a>
                          <div className="muted" style={{ fontSize: '.78rem' }}>
                            {w.kind === 'test' ? `Test${w.minutes ? ` · ${w.minutes} min` : ''}` : 'Assignment'} ·{' '}
                            {w.points} pts
                          </div>
                        </td>
                        <td>
                          {w.state === 'draft' ? (
                            <Lamp>Draft</Lamp>
                          ) : (
                            <span style={{ fontSize: '.85rem' }}>{dueLabel(w)}</span>
                          )}
                        </td>
                        <td className="num">{w.state === 'draft' ? '—' : `${w.submitted} / ${w.assigned}`}</td>
                        <td className="num">{w.to_mark ? <span className="lamp lamp--hot">{w.to_mark}</span> : '—'}</td>
                        <td style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                          <a className="quiet" href={link('classwork-edit', w.id)}>
                            Edit
                          </a>
                          <Quiet style={{ marginLeft: '.8rem' }} disabled={busy} onClick={() => copy(w.id)}>
                            Copy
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

type Tab = 'todo' | 'done' | 'missing'

const tabOf: Record<WorkStatus, Tab> = {
  assigned: 'todo',
  in_progress: 'todo',
  missing: 'missing',
  turned_in: 'done',
  graded: 'done',
}

function StudentClasswork() {
  const list = usePoll<Work[]>(api.classwork, 60_000)
  const [tab, setTab] = useState<Tab>('todo')
  const now = Date.now()

  useLiveFeed({ 'classwork.set': list.refresh, 'classwork.marked': list.refresh, 'classwork.due': list.refresh })

  const items = (list.data ?? []).filter((w) => w.status && tabOf[w.status] === tab)
  const count = (t: Tab) => (list.data ?? []).filter((w) => w.status && tabOf[w.status] === t).length

  return (
    <div className="stack">
      <div className="row">
        <h1>Classwork</h1>
        <Segmented<Tab>
          label="Show"
          value={tab}
          options={[
            { value: 'todo', label: `To do · ${count('todo')}` },
            { value: 'done', label: 'Done' },
            { value: 'missing', label: `Missing · ${count('missing')}` },
          ]}
          onPick={setTab}
        />
      </div>

      <Plate>
        <AsyncPanel poll={list}>
          {() =>
            items.length === 0 ? (
              <Empty>
                {tab === 'todo'
                  ? 'Nothing due. Nice.'
                  : tab === 'done'
                    ? 'Work you hand in shows up here.'
                    : 'Nothing missing.'}
              </Empty>
            ) : (
              <div>
                {items.map((w) => (
                  <a key={w.id} href={link('work', w.id)} className="list-row" style={{ textDecoration: 'none' }}>
                    <span>
                      <span style={{ fontWeight: 500 }}>{w.title}</span>
                      <div className="muted" style={{ fontSize: '.8rem' }}>
                        {w.kind === 'test' ? `Test${w.minutes ? ` · ${w.minutes} min` : ''}` : 'Assignment'} ·{' '}
                        {dueLabel(w, now)}
                      </div>
                    </span>
                    <WorkLamp work={w} />
                  </a>
                ))}
              </div>
            )
          }
        </AsyncPanel>
      </Plate>
    </div>
  )
}

export function WorkLamp({ work: w }: { work: Work }) {
  const word = w.status ? statusWords[w.status] : ''
  switch (w.status) {
    case 'graded':
      return (
        <Lamp on>
          {w.attempt?.score ?? '–'} / {w.points}
        </Lamp>
      )
    case 'turned_in':
      return <Lamp on>{w.attempt?.late ? 'Turned in late' : word}</Lamp>
    case 'missing':
      return <Lamp warn>{word}</Lamp>
    case 'in_progress':
      return <Lamp hot>{word}</Lamp>
  }
  return <Lamp>{word}</Lamp>
}
