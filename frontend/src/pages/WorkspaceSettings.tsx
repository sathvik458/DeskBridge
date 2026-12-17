import { useState } from 'react'
import { api } from '../api/client'
import type { Workspace } from '../api/types'
import { Plate, PlateKey, Problem, Switch } from '../components/ui'
import { useWorkspace } from '../workspace'

// The ERP idea, kept small: a workspace switches off what it never uses and calls
// people what it calls them. A dance school isn't a tuition centre.
export function WorkspaceSettingsPage({ onChange }: { onChange: (ws: Workspace) => void }) {
  const ws = useWorkspace()
  const [words, setWords] = useState(ws.words)
  const [busy, setBusy] = useState(false)
  const [saved, setSaved] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const run = async (action: () => Promise<Workspace>) => {
    setBusy(true)
    setProblem(null)
    setSaved(false)
    try {
      onChange(await action())
      return true
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not save that')
      return false
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <h1>Workspace</h1>

      <Plate index={1} title="Name and words">
        <form
          className="stack"
          onSubmit={async (e) => {
            e.preventDefault()
            if (await run(() => api.rename(words))) setSaved(true)
          }}
        >
          <div className="form-grid">
            <label className="field">
              Workspace name
              <input value={words.name} maxLength={40} onChange={(e) => setWords({ ...words, name: e.target.value })} />
            </label>
            <label className="field">
              What you're called
              <input
                value={words.teacher}
                maxLength={40}
                placeholder="Tutor, Teacher, Coach…"
                onChange={(e) => setWords({ ...words, teacher: e.target.value })}
              />
            </label>
            <label className="field">
              What they're called
              <input
                value={words.student}
                maxLength={40}
                placeholder="Student, Pupil, Trainee…"
                onChange={(e) => setWords({ ...words, student: e.target.value })}
              />
            </label>
          </div>
          <div className="row row--start">
            <PlateKey type="submit" disabled={busy}>
              Save
            </PlateKey>
            {saved && <span className="lamp lamp--on">Saved</span>}
          </div>
        </form>
      </Plate>

      <Plate index={2} title="Modules">
        <div className="muted" style={{ fontSize: '.85rem', marginBottom: '.6rem' }}>
          Switch off what you don't use. Nothing is deleted; switching back on brings it all back.
        </div>
        <div>
          {ws.modules.map((m) => {
            const blocked = m.needs.some((n) => !ws.modules.find((x) => x.key === n)?.on)
            return (
              <div className="list-row" key={m.key}>
                <span>
                  <b style={{ fontWeight: 500 }}>{m.name}</b>
                  <div className="muted" style={{ fontSize: '.82rem' }}>
                    {m.about}
                    {blocked && ` · needs ${m.needs.join(', ')}`}
                  </div>
                </span>
                <Switch
                  on={m.on}
                  label={m.name}
                  disabled={busy || blocked}
                  onFlip={() => run(() => api.switchModule(m.key, !m.on))}
                />
              </div>
            )
          })}
        </div>
        <Problem text={problem} />
      </Plate>
    </div>
  )
}
