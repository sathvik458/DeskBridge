import type { Sitting } from '../api/types'
import { link } from '../hooks/useRoute'
import { timeLabel, untilLabel, whenLabel } from '../lib'
import { Lamp } from './ui'

export function stateLamp(s: Sitting, now: number) {
  switch (s.state) {
    case 'live':
      return <Lamp on>Live</Lamp>
    case 'soon':
      return <Lamp hot>Starts {untilLabel(s.starts_at, now)}</Lamp>
    case 'cancelled':
      return <Lamp warn>Cancelled</Lamp>
    case 'over':
      return <Lamp>Finished</Lamp>
  }
  return <Lamp>{untilLabel(s.starts_at, now)}</Lamp>
}

export function SittingRow({ sitting, now, showDay }: { sitting: Sitting; now: number; showDay?: boolean }) {
  const classes = ['sitting']
  if (sitting.state === 'over') classes.push('sitting--over')
  if (sitting.cancelled) classes.push('sitting--cancelled')

  return (
    <a className={classes.join(' ')} href={link('class', sitting.id)} style={{ textDecoration: 'none', color: 'inherit' }}>
      <div>
        <div className="sitting__time">{timeLabel(sitting.starts_at)}</div>
        {showDay && <div className="muted" style={{ fontSize: '.75rem' }}>{whenLabel(sitting.starts_at, now)}</div>}
      </div>
      <div>
        <div className="sitting__title" style={{ fontWeight: 500 }}>{sitting.title}</div>
        <div style={{ marginTop: '.15rem' }}>{stateLamp(sitting, now)}</div>
      </div>
      <div className="num muted" style={{ textAlign: 'right' }}>
        {sitting.expected !== undefined ? (
          <>
            <span className="big-count" style={{ fontSize: '1.4rem', color: 'var(--ink)' }}>
              {sitting.present}
            </span>
            <span>/{sitting.expected}</span>
            <div style={{ fontSize: '.7rem' }}>present</div>
          </>
        ) : (
          sitting.attended && <Lamp on>Attended</Lamp>
        )}
      </div>
    </a>
  )
}
