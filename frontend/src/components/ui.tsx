import type { ButtonHTMLAttributes, ReactNode } from 'react'

// The control set from the design pass: one signal key per screen, plate buttons
// for the rest, quiet links for "go somewhere", lamps that always carry a word.

export function Plate({ children, index, title, aside }: { children: ReactNode; index?: number; title?: string; aside?: ReactNode }) {
  return (
    <section className="plate">
      {title && (
        <div className="row" style={{ marginBottom: '.8rem' }}>
          <div className="legend">
            {index !== undefined && <b>{String(index).padStart(2, '0')}</b>}
            <span>{title}</span>
          </div>
          {aside}
        </div>
      )}
      {children}
    </section>
  )
}

type Key = ButtonHTMLAttributes<HTMLButtonElement>

export function Signal({ className, ...rest }: Key) {
  return <button className={'signal ' + (className ?? '')} {...rest} />
}

export function PlateKey({ small, className, ...rest }: Key & { small?: boolean }) {
  return <button className={['key', small ? 'btn--small' : '', className ?? ''].join(' ')} {...rest} />
}

export function Quiet({ danger, className, ...rest }: Key & { danger?: boolean }) {
  return <button type="button" className={['quiet', danger ? 'quiet--danger' : '', className ?? ''].join(' ')} {...rest} />
}

export function Lamp({ on, hot, warn, children }: { on?: boolean; hot?: boolean; warn?: boolean; children: ReactNode }) {
  const tone = hot ? 'lamp--hot' : warn ? 'lamp--warn' : on ? 'lamp--on' : ''
  return <span className={'lamp ' + tone}>{children}</span>
}

export function Segmented<T extends string | number>({
  value,
  options,
  onPick,
  label,
}: {
  value: T
  options: { value: T; label: string }[]
  onPick: (v: T) => void
  label: string
}) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={String(o.value)} type="button" aria-pressed={o.value === value} onClick={() => onPick(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

export function Switch({ on, onFlip, label, disabled }: { on: boolean; onFlip: () => void; label: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className="switch" disabled={disabled} onClick={onFlip}>
      <span className="switch__track" />
      <span>{on ? 'On' : 'Off'}</span>
    </button>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return (
    <div className="empty">
      <span>{children}</span>
    </div>
  )
}

export function Problem({ text }: { text: string | null }) {
  return text ? <div className="state state--error" role="alert">{text}</div> : null
}
