import { useState } from 'react'
import { api } from '../api/client'
import type { Message } from '../api/types'
import type { Poll } from '../hooks/usePoll'
import { Card, CardHeading } from './Card'
import { Button } from './Button'
import { Tag } from './Tag'
import { timeLabel } from '../lib'
import { useSignedIn } from '../me'

export function HelpBanner({ poll }: { poll: Poll<Message[]> }) {
  const unread = poll.data ?? []
  const help = unread.filter((message) => message.kind === 'help_request')

  if (help.length === 0) return null

  return (
    <Card accent>
      <div className="stack" style={{ gap: '.7rem' }}>
        {help.map((message) => (
          <div className="row" key={message.id} style={{ alignItems: 'flex-start' }}>
            <div>
              <Tag tone="live">Help requested &middot; {timeLabel(message.created_at)}</Tag>
              <div style={{ fontSize: '1.2rem', fontWeight: 700, marginTop: '.25rem' }}>
                &ldquo;{message.body}&rdquo;
              </div>
            </div>
            <Button
              small
              weight="hatch"
              onClick={() => api.markMessageRead(message.id).then(poll.refresh)}
            >
              Seen
            </Button>
          </div>
        ))}
      </div>
    </Card>
  )
}

export function RecentMessages({ poll }: { poll: Poll<Message[]> }) {
  const me = useSignedIn()
  const messages = (poll.data ?? []).slice(0, 4)
  const them = me.role === 'student' ? 'Supporter' : 'Student'

  if (messages.length === 0) return null

  return (
    <Card tight alt>
      <CardHeading>Recent messages</CardHeading>
      <div className="stack" style={{ gap: '.35rem', marginTop: '.5rem' }}>
        {messages.map((message) => (
          <div className="row" key={message.id}>
            <span className={message.read ? 'muted' : undefined}>
              <strong>{message.from === me.role ? 'You' : them}:</strong> {message.body}
            </span>
            <span className="mono">{timeLabel(message.created_at)}</span>
          </div>
        ))}
      </div>
    </Card>
  )
}

// The student's half of the help banner. Asking is one box and one button on the
// first screen, because someone who is stuck should not have to go looking for it.
export function AskForHelp({ onSent }: { onSent: () => void }) {
  const [what, setWhat] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const ask = async () => {
    const body = what.trim()
    if (body === '') return

    setBusy(true)
    setProblem(null)
    try {
      await api.sendMessage(body, 'help_request')
      setWhat('')
      setSent(true)
      onSent()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'that did not send')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card accent>
      <form
        className="stack"
        style={{ gap: '.6rem' }}
        onSubmit={(event) => {
          event.preventDefault()
          ask()
        }}
      >
        <CardHeading>Stuck on something?</CardHeading>
        <label>
          <span className="visually-hidden">What are you stuck on</span>
          <textarea
            value={what}
            onChange={(event) => {
              setWhat(event.target.value)
              setSent(false)
            }}
            placeholder="Question 4, the bit about refraction…"
          />
        </label>
        <div className="row" style={{ justifyContent: 'flex-start', gap: '1rem' }}>
          <Button type="submit" weight="hatch" disabled={busy || what.trim() === ''}>
            Ask for help
          </Button>
          {sent && <Tag tone="ok">Sent</Tag>}
        </div>
        {problem && <div className="state state--error">{problem}</div>}
      </form>
    </Card>
  )
}
