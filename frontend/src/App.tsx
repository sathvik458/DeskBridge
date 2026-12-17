import { useEffect, useState, type ReactNode } from 'react'
import { DashboardPage } from './pages/Dashboard'
import { DevicesPage } from './pages/Devices'
import { SessionsPage } from './pages/Sessions'
import { StudyPlanPage } from './pages/StudyPlan'
import { MessagesPage } from './pages/Messages'
import { FilesPage } from './pages/Files'
import { WhiteboardPage } from './pages/Whiteboard'
import { SignInPage } from './pages/SignIn'
import { AccountPage } from './pages/Account'
import { InsightsPage } from './pages/Insights'
import { FocusPage } from './pages/Focus'
import { InfoPage } from './pages/Info'
import { NoticesPage } from './pages/Notices'
import { TodayPage } from './pages/Today'
import { StudentsPage } from './pages/Students'
import { SchedulePage } from './pages/Schedule'
import { ClassRoomPage } from './pages/ClassRoom'
import { LibraryPage } from './pages/Library'
import { PaymentsPage, MyFeesPage } from './pages/Payments'
import { useMe } from './hooks/useMe'
import { useNotices } from './hooks/useNotices'
import { useDesktopNotices } from './hooks/useDesktopNotices'
import { useRoute, link } from './hooks/useRoute'
import { MeContext } from './me'
import { ThemeKeys } from './components/ThemeKeys'
import type { Sender, Workspace } from './api/types'
import { api } from './api/client'
import { usePoll } from './hooks/usePoll'
import { useLiveFeed } from './hooks/useLiveFeed'
import { WorkspaceContext, fallbackWorkspace, plural } from './workspace'
import { ClassworkPage } from './pages/Classwork'
import { ClassworkEditorPage } from './pages/ClassworkEditor'
import { ClassworkResultsPage } from './pages/ClassworkResults'
import { TakeWorkPage } from './pages/TakeWork'
import { WorkspaceSettingsPage } from './pages/WorkspaceSettings'

interface Entry {
  key: string
  name: string
  glyph: string
  // The module a page belongs to; pages without one are part of every workspace.
  module?: string
}

// Daily tools sit at the top; the student's study desk and the settings go under
// "More". The first four that are switched on make the phone's bottom bar.
const menus: Record<Sender, { main: Entry[]; more: Entry[] }> = {
  tutor: {
    main: [
      { key: 'today', name: 'Today', glyph: '◉' },
      { key: 'schedule', name: 'Schedule', glyph: '▦', module: 'classes' },
      { key: 'classwork', name: 'Classwork', glyph: '✓', module: 'classwork' },
      { key: 'messages', name: 'Messages', glyph: '✉' },
      { key: 'students', name: 'Students', glyph: '☰' },
      { key: 'payments', name: 'Payments', glyph: '₹', module: 'fees' },
      { key: 'library', name: 'Library', glyph: '▶', module: 'library' },
    ],
    more: [
      { key: 'notices', name: 'Notices', glyph: '•' },
      { key: 'whiteboard', name: 'Whiteboard', glyph: '✎', module: 'whiteboard' },
      { key: 'files', name: 'Files', glyph: '▤', module: 'files' },
      { key: 'desk', name: 'Student desk', glyph: '◇', module: 'study' },
      { key: 'sessions', name: 'Study sessions', glyph: '◇', module: 'study' },
      { key: 'plan', name: 'Study plan', glyph: '◇', module: 'study' },
      { key: 'insights', name: 'Insights', glyph: '◇', module: 'study' },
      { key: 'workspace', name: 'Workspace', glyph: '⚙' },
      { key: 'account', name: 'Account', glyph: '⚙' },
      { key: 'devices', name: 'Devices', glyph: '⚙' },
      { key: 'info', name: 'About', glyph: 'i' },
    ],
  },
  student: {
    main: [
      { key: 'today', name: 'Today', glyph: '◉' },
      { key: 'classwork', name: 'Classwork', glyph: '✓', module: 'classwork' },
      { key: 'messages', name: 'Messages', glyph: '✉' },
      { key: 'library', name: 'Library', glyph: '▶', module: 'library' },
      { key: 'focus', name: 'Focus', glyph: '◔', module: 'study' },
      { key: 'plan', name: 'Study plan', glyph: '☰', module: 'study' },
    ],
    more: [
      { key: 'schedule', name: 'Schedule', glyph: '▦', module: 'classes' },
      { key: 'sessions', name: 'Study sessions', glyph: '◇', module: 'study' },
      { key: 'insights', name: 'Insights', glyph: '◇', module: 'study' },
      { key: 'whiteboard', name: 'Whiteboard', glyph: '✎', module: 'whiteboard' },
      { key: 'files', name: 'Files', glyph: '▤', module: 'files' },
      { key: 'notices', name: 'Notices', glyph: '•' },
      { key: 'fees', name: 'My fees', glyph: '₹', module: 'fees' },
      { key: 'account', name: 'Account', glyph: '⚙' },
      { key: 'devices', name: 'Devices', glyph: '⚙' },
      { key: 'info', name: 'About', glyph: 'i' },
    ],
  },
}

// Pages reached from inside another page, and the menu entry they light up.
const inner: Record<string, string> = {
  class: 'schedule',
  'classwork-edit': 'classwork',
  'classwork-results': 'classwork',
  work: 'classwork',
}

export function App() {
  const who = useMe()
  const [route] = useRoute()
  const notices = useNotices(who.state === 'in')
  const alerts = useDesktopNotices(notices.data)
  const [moreOpen, setMoreOpen] = useState(false)
  const fetched = usePoll<Workspace>(api.workspace, 300_000, who.state === 'in')
  const [changed, setChanged] = useState<Workspace | null>(null)
  const ws = changed ?? fetched.data ?? fallbackWorkspace
  useLiveFeed({ 'workspace.changed': fetched.refresh }, who.state === 'in')

  // One clock for the whole app, so every "last seen" label re-renders together
  // instead of each row keeping its own timer.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [])

  useEffect(() => setMoreOpen(false), [route.page, route.id])

  if (who.state === 'asking') {
    return <div className="gateway">one moment&hellip;</div>
  }

  if (who.state === 'out' || who.me === null) {
    return <SignInPage onIn={who.arrived} />
  }

  const me = who.me
  const on = (e: Entry) => !e.module || ws.modules.length === 0 || ws.modules.some((m) => m.key === e.module && m.on)
  const full = menus[me.role] ?? menus.student
  const menu = { main: full.main.filter(on), more: full.more.filter(on) }
  const named = (e: Entry): Entry =>
    e.key === 'students'
      ? { ...e, name: plural(ws.words.student) }
      : e.key === 'desk'
        ? { ...e, name: `${ws.words.student} desk` }
        : e
  const waiting = notices.data?.unseen ?? 0
  const current = inner[route.page] ?? route.page
  // A student who types #payments, or anyone reaching a switched-off module, lands
  // on Today rather than a page of errors.
  const allowed = new Set([...menu.main, ...menu.more].map((e) => e.key))
  for (const [page, parent] of Object.entries(inner)) if (allowed.has(parent)) allowed.add(page)

  const page: Record<string, ReactNode> = {
    today: <TodayPage now={now} />,
    schedule: <SchedulePage />,
    class: route.id ? <ClassRoomPage id={route.id} now={now} /> : <SchedulePage />,
    messages: <MessagesPage thread={route.id} />,
    students: <StudentsPage />,
    payments: <PaymentsPage />,
    fees: <MyFeesPage />,
    library: <LibraryPage open={route.id} />,
    notices: <NoticesPage feed={notices} alerts={alerts} now={now} />,
    whiteboard: <WhiteboardPage />,
    files: <FilesPage />,
    desk: <DashboardPage now={now} />,
    sessions: <SessionsPage />,
    plan: <StudyPlanPage />,
    focus: <FocusPage now={now} />,
    insights: <InsightsPage />,
    account: <AccountPage me={me} />,
    devices: <DevicesPage now={now} />,
    info: <InfoPage />,
    classwork: <ClassworkPage />,
    'classwork-edit': route.id ? <ClassworkEditorPage id={route.id} /> : null,
    'classwork-results': route.id ? <ClassworkResultsPage id={route.id} /> : null,
    work: route.id ? <TakeWorkPage id={route.id} /> : null,
    workspace: me.role === 'tutor' ? <WorkspaceSettingsPage onChange={setChanged} /> : null,
  }

  const navLink = (entry: Entry) => {
    const e = named(entry)
    return (
      <li key={e.key}>
        <a href={link(e.key)} aria-current={current === e.key ? 'page' : undefined}>
          <span>{e.name}</span>
          {e.key === 'notices' && waiting > 0 && <span className="count">{waiting}</span>}
        </a>
      </li>
    )
  }

  return (
    <MeContext.Provider value={me}>
      <WorkspaceContext.Provider value={ws}>
        <div className="shell">
          <aside className="sidebar">
            <div className="brand">
              <h1>{ws.words.name}</h1>
              <div className="label" style={{ marginTop: '.2rem' }}>
                {me.role === 'tutor' ? `${ws.words.teacher} desk` : `${ws.words.student} desk`}
              </div>
            </div>

            <nav aria-label="Sections">
              <ul className="nav">
                {menu.main.map(navLink)}
                <li className="nav__group label">More</li>
                {menu.more.map(navLink)}
              </ul>
            </nav>

            <div className="plate" style={{ padding: '.8rem 1rem' }}>
              <div className="row">
                <span style={{ fontSize: '.85rem' }}>{me.display_name}</span>
                <button type="button" className="quiet" onClick={who.left}>
                  Sign out
                </button>
              </div>
              <div style={{ marginTop: '.6rem' }}>
                <ThemeKeys />
              </div>
            </div>
          </aside>

          <main>{(allowed.has(route.page) && page[route.page]) || page.today}</main>
        </div>

        {moreOpen && (
          <div className="more-sheet plate">
            <ul className="nav" style={{ boxShadow: 'none', padding: 0 }}>
              {menu.main.slice(4).concat(menu.more).map(navLink)}
            </ul>
            <div className="row" style={{ marginTop: '.6rem' }}>
              <ThemeKeys />
              <button type="button" className="quiet" onClick={who.left}>
                Sign out
              </button>
            </div>
          </div>
        )}

        <nav className="bottombar" aria-label="Sections">
          {menu.main
            .slice(0, 4)
            .map(named)
            .map((e) => (
              <a key={e.key} href={link(e.key)} aria-current={current === e.key ? 'page' : undefined}>
                <span aria-hidden="true">{e.glyph}</span>
                <span>{e.name}</span>
              </a>
            ))}
          <a
            href="#more"
            aria-expanded={moreOpen}
            onClick={(event) => {
              event.preventDefault()
              setMoreOpen((open) => !open)
            }}
          >
            <span aria-hidden="true">⋯</span>
            <span>More</span>
            {waiting > 0 && <span className="count" aria-label={`${waiting} unseen notices`} />}
          </a>
        </nav>
      </WorkspaceContext.Provider>
    </MeContext.Provider>
  )
}
