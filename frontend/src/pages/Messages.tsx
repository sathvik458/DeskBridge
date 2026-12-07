import { useState } from 'react'
import { api } from '../api/client'
import type { Message, MessageKind } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { AsyncPanel } from '../components/AsyncPanel'
import { Card, CardHeading, Rule } from '../components/Card'
import { Button } from '../components/Button'
import { Tag } from '../components/Tag'
import { timeLabel } from '../lib'
import { useSignedIn } from '../me'

export function MessagesPage() {
  const me = useSignedIn()
  const messages = usePoll<Message[]>(api.messages, 5000)
  const [draft, setDraft] = useState('')
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  // Says whether it worked, so a failed send can leave the draft where it was.
  const run = async (action: () => Promise<unknown>): Promise<boolean> => {
    setBusy(true)
    setProblem(null)
    try {
      await action()
      messages.refresh()
      return true
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'that did not send')
      return false
    } finally {
      setBusy(false)
    }
  }

  const send = async () => {
    const body = draft.trim()
    if (body === '') return

    const kind: MessageKind = asking ? 'help_request' : 'message'
    if (await run(() => api.sendMessage(body, kind))) {
      setDraft('')
      setAsking(false)
    }
  }

  // The server marks each message from the viewer's side, so "mine" is whatever
  // carries my own role, whichever of the two people is signed in.
  const unreadFromThem = (messages.data ?? []).filter((m) => !m.read && m.from !== me.role)
  const them = me.role === 'student' ? 'supporter' : 'student'

  return (
    <div className="stack">
      <div className="row">
        <h1>Messages</h1>
        {unreadFromThem.length > 0 && (
          <Button small disabled={busy} onClick={() => run(api.markAllMessagesRead)}>
            Mark all read
          </Button>
        )}
      </div>

      <Card>
        <CardHeading>Conversation</CardHeading>
        <Rule />

        <AsyncPanel poll={messages} isEmpty={(list) => list.length === 0} empty="no messages yet">
          {(list) => (
            <div className="thread">
              {/* The API returns newest first for the limit to be useful; a conversation
                  reads oldest first, so it is reversed here rather than in the query. */}
              {[...list].reverse().map((message) => {
                const mine = message.from === me.role
                const classes = ['bubble', mine ? 'bubble--mine' : 'bubble--theirs']
                if (message.kind === 'help_request') classes.push('bubble--help')

                return (
                  <div className={classes.join(' ')} key={message.id}>
                    {message.kind === 'help_request' && <Tag tone="live">Help requested</Tag>}
                    <div>{message.body}</div>
                    <div className="mono">
                      {mine ? 'you' : them} &middot; {timeLabel(message.created_at)}
                      {!message.read && !mine && ' · unread'}
                    </div>
                  </div>
                )
              })}
            </div>
          )}
        </AsyncPanel>

        <Rule />

        <form
          className="composer stack"
          style={{ gap: '.6rem' }}
          onSubmit={(event) => {
            event.preventDefault()
            send()
          }}
        >
          <label>
            <span className="visually-hidden">Message</span>
            <textarea
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              placeholder={asking ? 'What are you stuck on?' : 'Write a message…'}
            />
          </label>
          <div className="row" style={{ justifyContent: 'flex-start', gap: '1rem' }}>
            <Button type="submit" weight="hatch" disabled={busy}>
              {asking ? 'Ask for help' : 'Send'}
            </Button>
            {/* Only the student raises help. The server refuses it from anyone else,
                so the switch is not shown where it could only fail. */}
            {me.role === 'student' && (
              <label className="mono">
                <input type="checkbox" checked={asking} onChange={(e) => setAsking(e.target.checked)} /> this
                is a help request
              </label>
            )}
          </div>
        </form>

        {problem && <div className="state state--error">{problem}</div>}
      </Card>
    </div>
  )
}
