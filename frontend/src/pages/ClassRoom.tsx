import { useCallback, useRef, useState } from 'react'
import { api, uploadMaterial } from '../api/client'
import type { Material, Meeting } from '../api/types'
import { usePoll, type Poll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { Recorder } from '../components/Recorder'
import { Player } from '../components/Player'
import { stateLamp } from '../components/SittingRow'
import { Empty, Lamp, Plate, Problem, Quiet, Signal } from '../components/ui'
import { NextClass } from './Today'
import { sizeLabel, timeLabel, whenLabel } from '../lib'
import { useSignedIn } from '../me'

export function ClassRoomPage({ id, now }: { id: string; now: number }) {
  const me = useSignedIn()
  const fetchMeeting = useCallback(() => api.meeting(id), [id])
  const fetchMaterials = useCallback(() => api.materials(id), [id])
  const meeting = usePoll<Meeting>(fetchMeeting, 30_000)
  const materials = usePoll<Material[]>(fetchMaterials, 60_000)

  useLiveFeed({
    'class.attended': meeting.refresh,
    'class.changed': meeting.refresh,
    'class.starting': meeting.refresh,
    'material.added': materials.refresh,
  })

  return (
    <div className="stack">
      <a className="quiet" href={link('schedule')} style={{ justifySelf: 'start' }}>
        ← Schedule
      </a>
      <AsyncPanel poll={meeting}>
        {(m) =>
          me.role === 'tutor' ? (
            <TutorRoom meeting={m} now={now} materials={materials} onChange={meeting.refresh} />
          ) : (
            <div className="stack">
              <h1>{m.title}</h1>
              <Plate index={1} title="Class">
                <NextClass sitting={m} now={now} onJoined={meeting.refresh} />
              </Plate>
              <Plate index={2} title="Notes and recordings">
                <MaterialList poll={materials} canDelete={false} />
              </Plate>
            </div>
          )
        }
      </AsyncPanel>
    </div>
  )
}

function TutorRoom({
  meeting: m,
  now,
  materials,
  onChange,
}: {
  meeting: Meeting
  now: number
  materials: Poll<Material[]>
  onChange: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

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

  const seats = m.register ?? []
  const present = seats.filter((s) => s.present).length

  return (
    <div className="stack">
      <div className="row" style={{ alignItems: 'flex-end' }}>
        <div>
          <div className="label">
            {whenLabel(m.starts_at, now)} &middot; {timeLabel(m.starts_at)}–{timeLabel(m.ends_at)}
          </div>
          <h1>{m.title}</h1>
          <div style={{ marginTop: '.3rem' }}>{stateLamp(m, now)}</div>
        </div>
        <div className="row row--start">
          {m.join_link && !m.cancelled && m.state !== 'over' && (
            <a className="signal" href={m.join_link} target="_blank" rel="noreferrer">
              Open meeting
            </a>
          )}
          {m.state !== 'over' && (
            <Quiet danger={!m.cancelled} disabled={busy} onClick={() => run(() => api.cancelMeeting(m.id, !m.cancelled))}>
              {m.cancelled ? 'Put it back on' : 'Cancel this class'}
            </Quiet>
          )}
        </div>
      </div>
      <Problem text={problem} />

      <Plate
        index={1}
        title="Who's here"
        aside={
          <span className="num">
            <span className="big-count" style={{ fontSize: '1.6rem' }}>{present}</span>
            <span className="muted"> / {seats.length}</span>
          </span>
        }
      >
        {seats.length === 0 ? (
          <Empty>Nobody is expected at this class yet.</Empty>
        ) : (
          <>
            <div className="register">
              {seats.map((s) => (
                <button
                  key={s.student_id}
                  type="button"
                  className="seat"
                  aria-pressed={s.present}
                  disabled={busy}
                  onClick={() => run(() => api.mark(m.id, s.student_id, !s.present))}
                >
                  <span>{s.name}</span>
                  {s.present ? (
                    <Lamp on>{s.how === 'joined' && s.joined_at ? timeLabel(s.joined_at) : 'Here'}</Lamp>
                  ) : (
                    <Lamp>Absent</Lamp>
                  )}
                </button>
              ))}
            </div>
            <div className="muted" style={{ fontSize: '.8rem', marginTop: '.7rem' }}>
              Students are counted when they press Join. Tap a name to mark someone by hand.
            </div>
          </>
        )}
      </Plate>

      <Plate index={2} title="Record this class">
        <Recorder meeting={m.id} onSaved={materials.refresh} />
      </Plate>

      <Plate index={3} title="Notes and recordings">
        <div className="stack">
          <MaterialList poll={materials} canDelete />
          <UploadMaterial meeting={m.id} onDone={materials.refresh} />
        </div>
      </Plate>
    </div>
  )
}

function MaterialList({ poll, canDelete }: { poll: Poll<Material[]>; canDelete: boolean }) {
  const [playing, setPlaying] = useState<string | null>(null)

  return (
    <AsyncPanel poll={poll}>
      {(list) =>
        list.length === 0 ? (
          <Empty>Nothing shared from this class yet.</Empty>
        ) : (
          <div>
            {list.map((mt) => (
              <div key={mt.id}>
                <div className="list-row">
                  <span>
                    {mt.kind === 'recording' ? '▶ ' : '▤ '}
                    {mt.title}
                    <span className="muted" style={{ fontSize: '.8rem' }}> &middot; {sizeLabel(mt.size_bytes)}</span>
                  </span>
                  <span className="row row--start">
                    {mt.state === 'writing' ? (
                      <Lamp hot>Recording</Lamp>
                    ) : mt.kind === 'recording' ? (
                      <Quiet onClick={() => setPlaying(playing === mt.id ? null : mt.id)}>{playing === mt.id ? 'Close' : 'Play'}</Quiet>
                    ) : (
                      <a className="quiet" href={api.viewURL(mt.id)} target="_blank" rel="noreferrer">
                        Open
                      </a>
                    )}
                    {canDelete && mt.state === 'ready' && (
                      <Quiet
                        danger
                        onClick={async () => {
                          if (!window.confirm(`Delete "${mt.title}"? Students will lose access to it.`)) return
                          await api.deleteMaterial(mt.id)
                          poll.refresh()
                        }}
                      >
                        Delete
                      </Quiet>
                    )}
                  </span>
                </div>
                {playing === mt.id && <Player material={mt} />}
              </div>
            ))}
          </div>
        )
      }
    </AsyncPanel>
  )
}

function UploadMaterial({ meeting, onDone }: { meeting: string; onDone: () => void }) {
  const picker = useRef<HTMLInputElement>(null)
  const [title, setTitle] = useState('')
  const [progress, setProgress] = useState<number | null>(null)
  const [problem, setProblem] = useState<string | null>(null)

  const send = async (file: File) => {
    setProblem(null)
    setProgress(0)
    try {
      await uploadMaterial(meeting, file, title, setProgress).done
      setTitle('')
      onDone()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'upload failed')
    } finally {
      setProgress(null)
      if (picker.current) picker.current.value = ''
    }
  }

  return (
    <div className="stack" style={{ gap: '.6rem' }}>
      <div className="row row--start">
        <input className="well" style={{ maxWidth: '18rem' }} value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Title (optional)" />
        <Signal className="signal--quiet" onClick={() => picker.current?.click()} disabled={progress !== null}>
          Add notes or a video
        </Signal>
        <input
          ref={picker}
          type="file"
          hidden
          accept=".pdf,.doc,.docx,.ppt,.pptx,.txt,image/*,video/*,audio/*"
          onChange={(e) => e.target.files?.[0] && send(e.target.files[0])}
        />
      </div>
      {progress !== null && (
        <div className="meter" aria-label="Upload progress">
          <span style={{ width: `${Math.round(progress * 100)}%` }} />
        </div>
      )}
      <Problem text={problem} />
    </div>
  )
}
