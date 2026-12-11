import { Card, CardHeading, Rule } from '../components/Card'
import { api } from '../api/client'
import type { ServerStatus } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { ServerCard } from './Dashboard'

const audiences = [
  ['Tutors with a batch', 'Set tuition hours once; every student gets the timetable, the reminders and the join button.'],
  ['One-to-one teachers', 'Students ask for a slot, you book it with one tap, and it runs like any other class.'],
  ['Families helping from afar', 'A parent or relative keeps up with study time, goals and questions from another city.'],
]

const features = [
  ['Classes and reminders', 'a message 5 minutes before and at the start'],
  ['Attendance', 'counted when students press Join'],
  ['Recordings and notes', 'streamed in the app, never handed out as files'],
  ['Fees', 'a hand-kept ledger with monthly totals'],
  ['Study sessions', 'start, pause, resume — timed by the server'],
  ['Daily goals', 'subject, topic, target minutes, progress'],
  ['Messages and help requests', 'the student asks, you get told'],
  ['Shared whiteboard', 'draw the diagram, they see it appear'],
  ['Files', 'worksheets, notes, photos of homework'],
  ['Focus mode', 'Pomodoro cycles, synced on both screens'],
  ['Study statistics', 'hours by subject, by day, by week'],
]

export function InfoPage() {
  const status = usePoll<ServerStatus>(api.status, 30_000)

  return (
    <div className="stack">
      <ServerCard status={status} />
      <div>
        <h1>
          Run your tuition
          <br />
          from one desk.
        </h1>
        <p style={{ fontSize: '1.1rem', maxWidth: '52ch', marginTop: '.6rem' }}>
          Deskbridge keeps your timetable, reminders, attendance, class recordings, notes and fee
          records together, and gives each student a quiet place to ask questions and keep up.
        </p>
      </div>

      <Card>
        <CardHeading>Who it’s for</CardHeading>
        <Rule />
        <div className="stack" style={{ gap: '.85rem' }}>
          {audiences.map(([who, what]) => (
            <div key={who}>
              <strong>{who}</strong>
              <div className="muted">{what}</div>
            </div>
          ))}
        </div>
      </Card>

      <Card>
        <CardHeading>What it does</CardHeading>
        <Rule />
        <div className="stack" style={{ gap: '.5rem' }}>
          {features.map(([name, detail]) => (
            <div key={name}>
              <strong>{name}</strong> <span className="muted">— {detail}</span>
            </div>
          ))}
        </div>
      </Card>

      <Card accent>
        <CardHeading>What it is not</CardHeading>
        <Rule />
        <p style={{ margin: '.2rem 0' }}>
          Deskbridge is not monitoring software. There is no attention scoring, no face or emotion
          detection, no hidden recording, and no report on a person’s behaviour. The camera shows a
          desk, and it says so loudly whenever it is on. Help is <em>asked for</em> by the student —
          never extracted.
        </p>
        <p className="muted" style={{ margin: '.2rem 0' }}>
          Both people should be comfortable with every screen. That is the design rule.
        </p>
      </Card>

      <Card>
        <CardHeading>Yours, on your own hardware</CardHeading>
        <Rule />
        <p style={{ margin: '.2rem 0' }}>
          Deskbridge runs on a computer you already own — an old laptop or desktop is plenty. Nothing
          is stored on anyone else’s servers. Study records, photographs and messages stay on your
          machine, and the two ends connect over a private network rather than the open internet.
        </p>
        <div className="mono" style={{ marginTop: '.5rem' }}>
          windows · macos · linux &nbsp;|&nbsp; go · sqlite · react
        </div>
      </Card>
    </div>
  )
}
