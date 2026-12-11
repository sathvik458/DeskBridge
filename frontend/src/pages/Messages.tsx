import { useCallback, useEffect, useRef, useState } from 'react'
import { api, RequestFailed } from '../api/client'
import type { Message, MessageKind, Thread } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { AskForTime } from '../components/AskForTime'
import { Empty, Lamp, Plate, PlateKey, Problem, Quiet, Signal } from '../components/ui'
import { timeLabel, whenLabel } from '../lib'
import { useSignedIn } from '../me'

export function MessagesPage({ thread }: { thread: string | null }) {
  const me = useSignedIn()
  return me.role === 'tutor' ? <TutorInbox open={thread} /> : <StudentThread />
}

function TutorInbox({ open }: { open: string | null }) {
  const threads = usePoll<Thread[]>(api.threads, 20_000)
  const [announcing, setAnnouncing] = useState(false)

  useLiveFeed({ 'message.sent': threads.refresh, 'help.raised': threads.refresh, 'timing.asked': threads.refresh })

  const list = threads.data ?? []
  const current = open ?? list[0]?.student_id ?? null
  const name = list.find((t) => t.student_id === current)?.name

  return (
    <div className="stack">
      <div className="row">
        <h1>Messages</h1>
        <PlateKey onClick={() => setAnnouncing((a) => !a)}>Message everyone</PlateKey>
      </div>

      {announcing && <Announce onDone={() => setAnnouncing(false)} />}

      <div className="threads">
        <Plate title="Students">
          <AsyncPanel poll={threads}>
            {() =>
              list.length === 0 ? (
                <Empty>Add a student to start a conversation.</Empty>
              ) : (
                <div>
                  {list.map((t) => (
                    <a
                      key={t.student_id}
                      href={link('messages', t.student_id)}
                      className="list-row"
                      aria-current={t.student_id === current ? 'true' : undefined}
                      style={{
                        textDecoration: 'none',
                        background: t.student_id === current ? 'var(--well)' : undefined,
                        borderRadius: 8,
                        padding: '.6rem',
                      }}
                    >
                      <span style={{ minWidth: 0 }}>
                        <div style={{ fontWeight: t.unread > 0 ? 600 : 500 }}>{t.name}</div>
                        <div className="muted" style={{ fontSize: '.8rem', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                          {t.last ? t.last.body : 'No messages yet'}
                        </div>
                      </span>
                      {t.unread > 0 && <span className="lamp lamp--hot num">{t.unread}</span>}
                    </a>
                  ))}
                </div>
              )
            }
          </AsyncPanel>
        </Plate>

        {current ? (
          <Conversation key={current} student={current} title={name ?? 'Conversation'} onRead={threads.refresh} />
        ) : (
          <Plate>
            <Empty>Pick a student.</Empty>
          </Plate>
        )}
      </div>
    </div>
  )
}

function StudentThread() {
  return (
    <div className="stack">
      <h1>Messages</h1>
      <Conversation title="With your tutor" />
      <Plate index={2} title="Need a class at another time?">
        <AskForTime />
      </Plate>
    </div>
  )
}

function Conversation({ student, title, onRead }: { student?: string; title: string; onRead?: () => void }) {
  const me = useSignedIn()
  const fetchThread = useCallback(() => api.messages(student), [student])
  const messages = usePoll<Message[]>(fetchThread, 15_000)
  const [draft, setDraft] = useState('')
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const bottom = useRef<HTMLDivElement>(null)

  useLiveFeed({
    'message.sent': messages.refresh,
    'help.raised': messages.refresh,
    'timing.asked': messages.refresh,
    'class.changed': messages.refresh,
  })

  const list = messages.data ?? []
  const unread = list.filter((m) => !m.read && m.sender_id !== me.id).length

  // Opening the thread is reading it.
  useEffect(() => {
    if (unread === 0) return
    api
      .markAllMessagesRead(student)
      .then(() => onRead?.())
      .catch(() => undefined)
  }, [unread, student, onRead])

  useEffect(() => {
    bottom.current?.scrollIntoView({ block: 'nearest' })
  }, [list.length])

  const send = async (event: { preventDefault(): void }) => {
    event.preventDefault()
    const body = draft.trim()
    if (body === '') return
    const kind: MessageKind = asking ? 'help_request' : 'message'

    setBusy(true)
    setProblem(null)
    try {
      await api.sendMessage(body, kind, student ? { student_id: student } : {})
      setDraft('')
      setAsking(false)
      messages.refresh()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'that did not send')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Plate index={1} title={title}>
      <AsyncPanel poll={messages}>
        {() =>
          list.length === 0 ? (
            <Empty>No messages yet. Say hello.</Empty>
          ) : (
            <div className="thread">
              {/* Newest first from the API so a limit keeps the latest; read oldest first. */}
              {[...list].reverse().map((m) => (
                <Bubble key={m.id} message={m} mine={m.sender_id === me.id} onBooked={messages.refresh} />
              ))}
              <div ref={bottom} />
            </div>
          )
        }
      </AsyncPanel>

      <hr className="rule" />

      <form className="composer stack" style={{ gap: '.6rem' }} onSubmit={send}>
        <label>
          <span className="visually-hidden">Message</span>
          <textarea
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder={asking ? 'What are you stuck on?' : 'Write a message…'}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) send(e)
            }}
          />
        </label>
        <div className="row row--start">
          <Signal type="submit" disabled={busy || draft.trim() === ''}>
            {asking ? 'Ask for help' : 'Send'}
          </Signal>
          {me.role === 'student' && (
            <label className="row row--start" style={{ gap: '.4rem', fontSize: '.85rem' }}>
              <input type="checkbox" checked={asking} onChange={(e) => setAsking(e.target.checked)} />
              This is a help request
            </label>
          )}
        </div>
        <Problem text={problem} />
      </form>
    </Plate>
  )
}

function Bubble({ message: m, mine, onBooked }: { message: Message; mine: boolean; onBooked: () => void }) {
  const me = useSignedIn()

  if (m.kind === 'announcement') {
    return (
      <div className="bubble bubble--note">
        {m.body}
        <div className="mono">{whenLabel(m.created_at)} {timeLabel(m.created_at)}</div>
      </div>
    )
  }

  const classes = ['bubble', mine ? 'bubble--mine' : 'bubble--theirs']
  if (m.kind === 'help_request' || m.kind === 'timing_request') classes.push('bubble--help')

  return (
    <div className={classes.join(' ')}>
      {m.kind === 'help_request' && <Lamp hot>Asking for help</Lamp>}
      {m.kind === 'timing_request' && m.proposed_at && (
        <Lamp hot>
          Asks for {whenLabel(m.proposed_at)} at {timeLabel(m.proposed_at)}
        </Lamp>
      )}
      <div>{m.body}</div>
      {m.kind === 'timing_request' && me.role === 'tutor' && m.proposed_at && Date.parse(m.proposed_at) > Date.now() && (
        <BookIt message={m} onBooked={onBooked} />
      )}
      <div className="mono">
        {mine ? 'you' : m.from} &middot; {whenLabel(m.created_at)} {timeLabel(m.created_at)}
        {mine && m.read && ' · seen'}
      </div>
    </div>
  )
}

function BookIt({ message, onBooked }: { message: Message; onBooked: () => void }) {
  const [minutes, setMinutes] = useState(60)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  if (done) return <Lamp on>Booked</Lamp>

  return (
    <div className="row row--start" style={{ margin: '.4rem 0' }}>
      <select className="well" style={{ width: 'auto' }} value={minutes} onChange={(e) => setMinutes(Number(e.target.value))} aria-label="Length">
        {[30, 45, 60, 90, 120].map((n) => (
          <option key={n} value={n}>
            {n} min
          </option>
        ))}
      </select>
      <PlateKey
        small
        disabled={busy}
        onClick={async () => {
          setBusy(true)
          setProblem(null)
          try {
            await api.acceptTime(message.id, minutes, null)
            setDone(true)
            onBooked()
          } catch (err) {
            if (err instanceof RequestFailed && err.status === 409) {
              setDone(true)
              return
            }
            setProblem(err instanceof Error ? err.message : 'could not book it')
          } finally {
            setBusy(false)
          }
        }}
      >
        Book it
      </PlateKey>
      <Problem text={problem} />
    </div>
  )
}

function Announce({ onDone }: { onDone: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  return (
    <Plate title="Message every student">
      <form
        className="composer stack"
        style={{ gap: '.6rem' }}
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          setProblem(null)
          try {
            await api.announce(text.trim())
            onDone()
          } catch (err) {
            setProblem(err instanceof Error ? err.message : 'that did not send')
          } finally {
            setBusy(false)
          }
        }}
      >
        <textarea value={text} onChange={(e) => setText(e.target.value)} placeholder="No class on Friday — exam prep on Saturday at 10 instead." />
        <div className="row row--start">
          <Signal type="submit" disabled={busy || text.trim() === ''}>
            Send to all
          </Signal>
          <Quiet onClick={onDone}>Cancel</Quiet>
        </div>
        <Problem text={problem} />
      </form>
    </Plate>
  )
}
