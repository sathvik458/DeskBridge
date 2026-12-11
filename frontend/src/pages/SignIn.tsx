import { useState } from 'react'
import { api, RequestFailed } from '../api/client'
import type { Me } from '../api/types'
import { Plate, Problem, Segmented, Signal } from '../components/ui'

type Mode = 'in' | 'code' | 'setup'

const hints: Record<Mode, string> = {
  in: 'Welcome back.',
  code: 'Your tutor sent you a username and a code. Use them once to choose your own password.',
  setup: 'First run on a new server: the tutor account (username "tutor") picks its password here.',
}

export function SignInPage({ onIn }: { onIn: (me: Me) => void }) {
  const [mode, setMode] = useState<Mode>(() => (window.location.hash.startsWith('#join') ? 'code' : 'in'))
  const [name, setName] = useState('')
  const [code, setCode] = useState('')
  const [word, setWord] = useState('')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const go = async (event: React.FormEvent) => {
    event.preventDefault()
    if (busy) return

    setBusy(true)
    setProblem(null)

    try {
      const label = `${navigator.platform || 'a device'} browser`
      const who = name.trim().toLowerCase()
      const me =
        mode === 'code'
          ? await api.join(who, code, word, label)
          : mode === 'setup'
            ? await api.claim(who, word, label)
            : await api.signIn(who, word, label)
      onIn(me)
    } catch (err) {
      // A 409 means somebody already set this account up, which is worth saying
      // plainly rather than showing as a generic failure.
      if (err instanceof RequestFailed && err.status === 409) {
        setProblem('that account is already set up — sign in instead')
        setMode('in')
      } else {
        setProblem(err instanceof Error ? err.message : 'that did not work')
      }
      setWord('')
    } finally {
      setBusy(false)
    }
  }

  const choosing = mode !== 'in'

  return (
    <div className="gateway">
      <div className="stack" style={{ maxWidth: '25rem', width: '100%' }}>
        <div className="brand">
          <h1>Deskbridge</h1>
          <div className="label" style={{ marginTop: '.2rem' }}>
            Classes, notes and fees in one place
          </div>
        </div>

        <Plate>
          <form className="stack" onSubmit={go}>
            <Segmented<Mode>
              label="How are you signing in"
              value={mode}
              options={[
                { value: 'in', label: 'Sign in' },
                { value: 'code', label: 'Join with a code' },
              ]}
              onPick={(m) => {
                setMode(m)
                setProblem(null)
              }}
            />
            <div className="muted" style={{ fontSize: '.85rem' }}>
              {hints[mode]}
            </div>

            <label className="field">
              Username
              <input value={name} autoComplete="username" autoCapitalize="none" autoFocus onChange={(e) => setName(e.target.value)} />
            </label>

            {mode === 'code' && (
              <label className="field">
                Setup code
                <input
                  value={code}
                  autoComplete="one-time-code"
                  autoCapitalize="characters"
                  placeholder="XXXX-XXXX"
                  onChange={(e) => setCode(e.target.value.toUpperCase())}
                  style={{ fontFamily: 'var(--mono)', letterSpacing: '.1em' }}
                />
              </label>
            )}

            <label className="field">
              {choosing ? 'Choose a password (10 characters or more)' : 'Password'}
              <input
                type="password"
                value={word}
                autoComplete={choosing ? 'new-password' : 'current-password'}
                onChange={(e) => setWord(e.target.value)}
              />
            </label>

            <Signal type="submit" disabled={busy || name === '' || word === '' || (mode === 'code' && code.length < 8)}>
              {busy ? 'One moment…' : mode === 'in' ? 'Sign in' : 'Set my password'}
            </Signal>

            <Problem text={problem} />
          </form>
        </Plate>

        <button
          type="button"
          className="quiet"
          style={{ justifySelf: 'center', fontSize: '.8rem' }}
          onClick={() => setMode(mode === 'setup' ? 'in' : 'setup')}
        >
          {mode === 'setup' ? 'Back to sign in' : 'Setting up a new server?'}
        </button>
      </div>
    </div>
  )
}
