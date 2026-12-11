import { useMemo, useState } from 'react'
import { api } from '../api/client'
import type { Material } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { link } from '../hooks/useRoute'
import { AsyncPanel } from '../components/AsyncPanel'
import { Player } from '../components/Player'
import { Empty, Plate, Segmented } from '../components/ui'
import { sizeLabel, whenLabel } from '../lib'

type Show = 'all' | 'recording' | 'note'

export function LibraryPage({ open }: { open: string | null }) {
  const library = usePoll<Material[]>(api.library, 120_000)
  const [show, setShow] = useState<Show>('all')
  const [query, setQuery] = useState('')

  useLiveFeed({ 'material.added': library.refresh })

  const playing = (library.data ?? []).find((m) => m.id === open && m.kind === 'recording')

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (library.data ?? []).filter(
      (m) => (show === 'all' || m.kind === show) && (q === '' || `${m.title} ${m.class_title}`.toLowerCase().includes(q)),
    )
  }, [library.data, show, query])

  return (
    <div className="stack">
      <h1>Library</h1>

      {playing && (
        <Plate title={playing.title} aside={<a className="quiet" href={link('library')}>Close</a>}>
          <Player material={playing} />
          <div className="muted" style={{ fontSize: '.8rem', marginTop: '.6rem' }}>
            {playing.class_title} &middot; {playing.held_at && whenLabel(playing.held_at)}. For watching here only.
          </div>
        </Plate>
      )}

      <Plate
        index={1}
        title="From your classes"
        aside={
          <Segmented<Show>
            label="Show"
            value={show}
            options={[
              { value: 'all', label: 'All' },
              { value: 'recording', label: 'Recordings' },
              { value: 'note', label: 'Notes' },
            ]}
            onPick={setShow}
          />
        }
      >
        <input className="well" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search by title or class" style={{ marginBottom: '.6rem' }} />
        <AsyncPanel poll={library}>
          {() =>
            shown.length === 0 ? (
              <Empty>Recordings and notes from your classes show up here.</Empty>
            ) : (
              <div>
                {shown.map((m) => (
                  <a
                    key={m.id}
                    className="list-row"
                    style={{ textDecoration: 'none' }}
                    href={m.kind === 'recording' ? link('library', m.id) : api.viewURL(m.id)}
                    target={m.kind === 'note' ? '_blank' : undefined}
                    rel="noreferrer"
                  >
                    <span>
                      <span aria-hidden="true">{m.kind === 'recording' ? '▶ ' : '▤ '}</span>
                      {m.title}
                      <div className="muted" style={{ fontSize: '.8rem' }}>
                        {m.class_title} &middot; {m.held_at && whenLabel(m.held_at)}
                      </div>
                    </span>
                    <span className="muted num" style={{ fontSize: '.8rem' }}>
                      {sizeLabel(m.size_bytes)}
                    </span>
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
