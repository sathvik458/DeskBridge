import { useCallback, useState } from 'react'
import { api } from '../api/client'
import type { FeeSheet, Material, Message, Session, Sitting, Thread, Work } from '../api/types'
import { useWorkspace } from '../workspace'
import { WorkLamp } from './Classwork'
import { dueLabel } from '../classwork'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { Empty, Lamp, Plate, Problem, Signal } from '../components/ui'
import { SessionCard } from '../components/SessionCard'
import { AskForHelp } from '../components/HelpBanner'
import { AskForTime } from '../components/AskForTime'
import { SittingRow } from '../components/SittingRow'
import { addDays, startOfDay, timeLabel, untilLabel, whenLabel } from '../lib'
import { money, monthOf } from '../money'
import { useSignedIn } from '../me'

export function TodayPage({ now }: { now: number }) {
  return useSignedIn().role === 'tutor' ? <TutorToday now={now} /> : <StudentToday now={now} />
}

// The next week of classes, refreshed whenever the timetable or the bell moves.
function useWeek(enabled: boolean) {
  const day = startOfDay().getTime()
  const week = useCallback(() => api.meetings(new Date(day), addDays(new Date(day), 7)), [day])
  return usePoll<Sitting[]>(week, 60_000, enabled)
}

function greeting(now: number): string {
  const h = new Date(now).getHours()
  return h < 12 ? 'Good morning' : h < 17 ? 'Good afternoon' : 'Good evening'
}

function TutorToday({ now }: { now: number }) {
  const me = useSignedIn()
  const { on } = useWorkspace()
  const meetings = useWeek(on('classes'))
  const work = usePoll<Work[]>(api.classwork, 120_000, on('classwork'))
  const unread = usePoll<Message[]>(api.unreadMessages, 15_000)
  const threads = usePoll<Thread[]>(api.threads, 30_000)
  const month = monthOf(new Date(now))
  const sheetFor = useCallback(() => api.feeSheet(month), [month])
  const sheet = usePoll<FeeSheet>(sheetFor, 120_000, on('fees'))

  useLiveFeed({
    'class.changed': meetings.refresh,
    'class.soon': meetings.refresh,
    'class.starting': meetings.refresh,
    'class.attended': meetings.refresh,
    'help.raised': () => {
      unread.refresh()
      threads.refresh()
    },
    'timing.asked': () => {
      unread.refresh()
      threads.refresh()
    },
    'message.sent': threads.refresh,
    'payment.logged': sheet.refresh,
    'classwork.handed_in': work.refresh,
  })

  const toMark = (work.data ?? []).filter((w) => (w.to_mark ?? 0) > 0)

  const today = (meetings.data ?? []).filter((m) => whenLabel(m.starts_at, now) === 'Today')
  const asks = (unread.data ?? []).filter((m) => m.kind === 'help_request' || m.kind === 'timing_request')
  const names = new Map((threads.data ?? []).map((t) => [t.student_id, t.name]))
  const waiting = (threads.data ?? []).filter((t) => t.unread > 0)

  return (
    <div className="stack">
      <div>
        <div className="label">
          {new Date(now).toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' })}
        </div>
        <h1>
          {greeting(now)}, {me.display_name.split(' ')[0]}
        </h1>
      </div>

      {asks.map((m) => (
        <div className="banner" key={m.id} role="status">
          <div>
            <Lamp hot>{m.kind === 'help_request' ? 'Asking for help' : 'Asking for a class time'}</Lamp>
            <div style={{ marginTop: '.2rem' }}>
              <b>{names.get(m.student_id) ?? 'A student'}</b> &middot; {m.body}
              {m.proposed_at && (
                <span className="muted">
                  {' '}
                  &middot; {whenLabel(m.proposed_at, now)} {timeLabel(m.proposed_at)}
                </span>
              )}
            </div>
          </div>
          <a className="signal" href={link('messages', m.student_id)}>
            Open thread
          </a>
        </div>
      ))}

      {toMark.length > 0 && (
        <Plate
          title="Waiting to be marked"
          aside={
            <a className="quiet" href={link('classwork')}>
              Classwork →
            </a>
          }
        >
          {toMark.map((w) => (
            <a
              key={w.id}
              className="list-row"
              href={link('classwork-results', w.id)}
              style={{ textDecoration: 'none' }}
            >
              <span>{w.title}</span>
              <span className="lamp lamp--hot">{w.to_mark} to mark</span>
            </a>
          ))}
        </Plate>
      )}

      {on('classes') && (
        <Plate
          index={1}
          title="Today's classes"
          aside={
            <a className="quiet" href={link('schedule')}>
              Schedule →
            </a>
          }
        >
          <AsyncPanel poll={meetings}>
            {() =>
              today.length === 0 ? (
                <Empty>No classes today. Plan your week in Schedule.</Empty>
              ) : (
                <div>
                  {today.map((m) => (
                    <SittingRow key={m.id} sitting={m} now={now} />
                  ))}
                </div>
              )
            }
          </AsyncPanel>
        </Plate>
      )}

      <div className="grid-2">
        <Plate index={2} title="Waiting for a reply">
          <AsyncPanel poll={threads}>
            {() =>
              waiting.length === 0 ? (
                <Empty>All caught up.</Empty>
              ) : (
                <div>
                  {waiting.map((t) => (
                    <a
                      key={t.student_id}
                      className="list-row"
                      href={link('messages', t.student_id)}
                      style={{ textDecoration: 'none' }}
                    >
                      <span>
                        <b>{t.name}</b>
                        <div className="muted" style={{ fontSize: '.85rem' }}>
                          {t.last?.body.slice(0, 70)}
                        </div>
                      </span>
                      <span className="lamp lamp--hot">{t.unread} new</span>
                    </a>
                  ))}
                </div>
              )
            }
          </AsyncPanel>
        </Plate>

        {on('fees') && (
          <Plate
            index={3}
            title="This month's fees"
            aside={
              <a className="quiet" href={link('payments')}>
                Payments →
              </a>
            }
          >
            <AsyncPanel poll={sheet}>
              {(s) =>
                s.lines.length === 0 ? (
                  <Empty>Add students with their monthly fee to see this fill in.</Empty>
                ) : (
                  <div className="stack" style={{ gap: '.7rem' }}>
                    {s.totals.map((t) => (
                      <div key={t.currency} className="tiles">
                        <div className="tile">
                          <div className="label">Received</div>
                          <div className="tile__value">{money(t.paid_minor, t.currency)}</div>
                        </div>
                        <div className="tile">
                          <div className="label">Expected</div>
                          <div className="tile__value">{money(t.due_minor, t.currency)}</div>
                        </div>
                      </div>
                    ))}
                    <div className="muted" style={{ fontSize: '.85rem' }}>
                      {s.lines.filter((l) => l.status === 'unpaid' || l.status === 'partial').length} still to pay
                    </div>
                  </div>
                )
              }
            </AsyncPanel>
          </Plate>
        )}
      </div>
    </div>
  )
}

function StudentToday({ now }: { now: number }) {
  const me = useSignedIn()
  const { on } = useWorkspace()
  const meetings = useWeek(on('classes'))
  const library = usePoll<Material[]>(api.library, 120_000, on('library'))
  const session = usePoll<Session | null>(api.currentSession, 10_000, on('study'))
  const work = usePoll<Work[]>(api.classwork, 120_000, on('classwork'))

  useLiveFeed({
    'class.changed': meetings.refresh,
    'class.soon': meetings.refresh,
    'class.starting': meetings.refresh,
    'material.added': library.refresh,
    'classwork.set': work.refresh,
    'classwork.marked': work.refresh,
    'session.started': session.refresh,
    'session.paused': session.refresh,
    'session.resumed': session.refresh,
    'session.ended': session.refresh,
  })

  const dueSoon = (work.data ?? []).filter((w) => w.status === 'assigned' || w.status === 'in_progress').slice(0, 4)
  const upcoming = (meetings.data ?? []).filter((m) => m.state !== 'over' && m.state !== 'cancelled')
  const next = upcoming[0]
  const rest = (meetings.data ?? []).filter((m) => m !== next && m.state !== 'over')

  return (
    <div className="stack">
      <div>
        <div className="label">
          {new Date(now).toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' })}
        </div>
        <h1>
          {greeting(now)}, {me.display_name.split(' ')[0]}
        </h1>
      </div>

      {dueSoon.length > 0 && (
        <Plate
          title="Due soon"
          aside={
            <a className="quiet" href={link('classwork')}>
              Classwork →
            </a>
          }
        >
          {dueSoon.map((w) => (
            <a key={w.id} className="list-row" href={link('work', w.id)} style={{ textDecoration: 'none' }}>
              <span>
                {w.title}
                <div className="muted" style={{ fontSize: '.8rem' }}>
                  {dueLabel(w, now)}
                </div>
              </span>
              <WorkLamp work={w} />
            </a>
          ))}
        </Plate>
      )}

      {on('classes') && (
        <Plate index={1} title="Next class">
          <AsyncPanel poll={meetings}>
            {() =>
              next ? (
                <NextClass sitting={next} now={now} onJoined={meetings.refresh} />
              ) : (
                <Empty>No classes this week yet.</Empty>
              )
            }
          </AsyncPanel>
        </Plate>
      )}

      <div className="grid-2">
        <Plate index={2} title="Ask your tutor">
          <div className="stack" style={{ gap: '1.2rem' }}>
            <AskForHelp onSent={() => undefined} />
            <AskForTime />
          </div>
        </Plate>

        <Plate index={3} title="Later this week">
          {rest.length === 0 ? (
            <Empty>Nothing else planned.</Empty>
          ) : (
            <div>
              {rest.map((m) => (
                <SittingRow key={m.id} sitting={m} now={now} />
              ))}
            </div>
          )}
        </Plate>
      </div>

      {on('library') && (
        <Plate
          index={4}
          title="New in your library"
          aside={
            <a className="quiet" href={link('library')}>
              Library →
            </a>
          }
        >
          <AsyncPanel poll={library}>
            {(list) =>
              list.length === 0 ? (
                <Empty>Notes and recordings from your classes will appear here.</Empty>
              ) : (
                <div>
                  {list.slice(0, 4).map((m) => (
                    <a key={m.id} href={link('library', m.id)} className="list-row" style={{ textDecoration: 'none' }}>
                      <span>
                        {m.kind === 'recording' ? '▶ ' : '▤ '}
                        {m.title}
                      </span>
                      <span className="muted" style={{ fontSize: '.8rem' }}>
                        {m.class_title} &middot; {m.held_at && whenLabel(m.held_at, now)}
                      </span>
                    </a>
                  ))}
                </div>
              )
            }
          </AsyncPanel>
        </Plate>
      )}

      {on('study') && <SessionCard poll={session} now={now} />}
    </div>
  )
}

// The one big control on a student's day. Pressing Join is what counts them in, so
// the link is fetched at that moment rather than shown ahead of time.
export function NextClass({ sitting, now, onJoined }: { sitting: Sitting; now: number; onJoined: () => void }) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const [noLink, setNoLink] = useState(false)

  const join = async () => {
    setBusy(true)
    setProblem(null)
    // Opened first, inside the click, or the browser treats it as a popup.
    const tab = window.open('', '_blank')
    try {
      const { join_link } = await api.joinMeeting(sitting.id)
      if (join_link) {
        // Cut the link back to this page before handing the tab to someone else's site.
        if (tab) {
          tab.opener = null
          tab.location.href = join_link
        } else window.location.href = join_link
      } else {
        tab?.close()
        setNoLink(true)
      }
      onJoined()
    } catch (err) {
      tab?.close()
      setProblem(err instanceof Error ? err.message : 'could not join')
    } finally {
      setBusy(false)
    }
  }

  const live = sitting.state === 'live'

  return (
    <div className="stack" style={{ gap: '.9rem' }}>
      <div className="row" style={{ alignItems: 'flex-end' }}>
        <div>
          <div style={{ fontSize: '1.1rem', fontWeight: 500 }}>{sitting.title}</div>
          <div className="muted">
            {whenLabel(sitting.starts_at, now)} &middot; {timeLabel(sitting.starts_at)}–{timeLabel(sitting.ends_at)}
          </div>
        </div>
        <div className="readout">
          {live ? 'Live' : untilLabel(sitting.starts_at, now).replace('in ', '')}
          {!live && <small>to go</small>}
        </div>
      </div>

      <div className="row row--start">
        <Signal onClick={join} disabled={busy || !sitting.can_join}>
          {sitting.attended ? 'Join again' : 'Join class'}
        </Signal>
        {!sitting.can_join && (
          <span className="muted" style={{ fontSize: '.85rem' }}>
            Opens 10 minutes before the start
          </span>
        )}
        {sitting.attended && <Lamp on>You're marked present</Lamp>}
      </div>
      {noLink && (
        <div className="muted">You're counted in. Your tutor hasn't added a meeting link yet, so watch Messages.</div>
      )}
      <Problem text={problem} />
    </div>
  )
}
