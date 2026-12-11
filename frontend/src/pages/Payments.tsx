import { useCallback, useState } from 'react'
import { api } from '../api/client'
import { payMethods, type FeeLine, type FeeSheet, type Payment, type PayMethod, type Received } from '../api/types'
import { usePoll } from '../hooks/usePoll'
import { useLiveFeed } from '../hooks/useLiveFeed'
import { AsyncPanel } from '../components/AsyncPanel'
import { Empty, Plate, PlateKey, Problem, Quiet, Segmented } from '../components/ui'
import { fromMinor, money, monthName, monthOf, shiftMonth, toMinor } from '../money'
import { dayLabel, todayISO } from '../lib'

const statusWord: Record<FeeLine['status'], string> = {
  paid: 'Paid',
  partial: 'Part paid',
  unpaid: 'Not paid',
  free: 'No fee',
}

export function PaymentsPage() {
  const [month, setMonth] = useState(() => monthOf(new Date()))
  const fetchSheet = useCallback(() => api.feeSheet(month), [month])
  const sheet = usePoll<FeeSheet>(fetchSheet, 120_000)
  const year = usePoll<Received[]>(api.received, 300_000)
  const [paying, setPaying] = useState<FeeLine | null>(null)

  useLiveFeed({
    'payment.logged': () => {
      sheet.refresh()
      year.refresh()
    },
  })

  const thisMonth = monthOf(new Date())

  return (
    <div className="stack">
      <div className="row">
        <h1>Payments</h1>
        <div className="row row--start">
          <Quiet onClick={() => setMonth((m) => shiftMonth(m, -1))} aria-label="Previous month">
            ←
          </Quiet>
          <span style={{ minWidth: '9rem', textAlign: 'center', fontWeight: 500 }}>{monthName(month)}</span>
          <Quiet onClick={() => setMonth((m) => shiftMonth(m, 1))} disabled={month >= thisMonth} aria-label="Next month">
            →
          </Quiet>
        </div>
      </div>

      {paying && (
        <RecordPayment
          line={paying}
          month={month}
          onDone={() => {
            setPaying(null)
            sheet.refresh()
            year.refresh()
          }}
        />
      )}

      <AsyncPanel poll={sheet}>
        {(s) => (
          <>
            {s.totals.length > 0 && (
              <div className="tiles">
                {s.totals.map((t) => (
                  <div className="tile" key={t.currency}>
                    <div className="label">Received · {t.currency}</div>
                    <div className="tile__value">{money(t.paid_minor, t.currency)}</div>
                    <div className="muted" style={{ fontSize: '.8rem' }}>
                      of {money(t.due_minor, t.currency)} expected
                    </div>
                    <div className="meter" style={{ marginTop: '.5rem' }}>
                      <span style={{ width: `${t.due_minor === 0 ? 100 : Math.min(100, (t.paid_minor / t.due_minor) * 100)}%` }} />
                    </div>
                  </div>
                ))}
              </div>
            )}

            <Plate index={1} title="Fees this month">
              {s.lines.length === 0 ? (
                <Empty>No one was charged this month. Fees come from each student's page.</Empty>
              ) : (
                <div className="scroll-x">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>Student</th>
                        <th className="num">Fee</th>
                        <th className="num">Paid</th>
                        <th>Status</th>
                        <th />
                      </tr>
                    </thead>
                    <tbody>
                      {s.lines.map((l) => (
                        <LineRow key={l.student_id} line={l} onPay={() => setPaying(l)} onChange={sheet.refresh} />
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Plate>
          </>
        )}
      </AsyncPanel>

      <Plate index={2} title="Money in, by month">
        <AsyncPanel poll={year}>{(rows) => <YearChart rows={rows} />}</AsyncPanel>
      </Plate>
    </div>
  )
}

function LineRow({ line: l, onPay, onChange }: { line: FeeLine; onPay: () => void; onChange: () => void }) {
  const [open, setOpen] = useState(false)

  return (
    <>
      <tr>
        <td>
          <button type="button" className="quiet" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
            {l.name}
          </button>
        </td>
        <td className="num">{l.fee_minor > 0 ? money(l.fee_minor, l.currency) : '—'}</td>
        <td className="num">{money(l.paid_minor, l.currency)}</td>
        <td className={`status--${l.status}`} style={{ fontWeight: 500, fontSize: '.85rem' }}>
          {statusWord[l.status]}
        </td>
        <td style={{ textAlign: 'right' }}>
          {l.status !== 'paid' && l.status !== 'free' && (
            <PlateKey small onClick={onPay}>
              Record
            </PlateKey>
          )}
        </td>
      </tr>
      {open &&
        l.payments.map((p) => (
          <tr key={p.id} className="muted" style={{ fontSize: '.85rem' }}>
            <td style={{ paddingLeft: '1.5rem' }}>
              {dayLabel(p.paid_on)} &middot; {p.method.toUpperCase()}
              {p.note && ` · ${p.note}`}
            </td>
            <td />
            <td className="num">{money(p.amount_minor, p.currency)}</td>
            <td colSpan={2} style={{ textAlign: 'right' }}>
              <Quiet
                danger
                onClick={async () => {
                  if (!window.confirm('Remove this payment from the record?')) return
                  await api.deletePayment(p.id)
                  onChange()
                }}
              >
                Remove
              </Quiet>
            </td>
          </tr>
        ))}
      {open && l.payments.length === 0 && (
        <tr>
          <td colSpan={5} className="muted" style={{ paddingLeft: '1.5rem', fontSize: '.85rem' }}>
            Nothing recorded for this month.
          </td>
        </tr>
      )}
    </>
  )
}

function RecordPayment({ line, month, onDone }: { line: FeeLine; month: string; onDone: () => void }) {
  const owed = Math.max(0, line.fee_minor - line.paid_minor)
  const [amount, setAmount] = useState(owed > 0 ? fromMinor(owed) : '')
  const [method, setMethod] = useState<PayMethod>('upi')
  const [paidOn, setPaidOn] = useState(todayISO())
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const save = async (event: React.FormEvent) => {
    event.preventDefault()
    const minor = toMinor(amount)
    if (minor === null || minor === 0) {
      setProblem('type the amount, like 3000 or 1500.50')
      return
    }
    setBusy(true)
    setProblem(null)
    try {
      await api.addPayment({
        student_id: line.student_id,
        amount_minor: minor,
        currency: line.currency,
        method,
        paid_on: paidOn,
        for_month: month,
        note: note.trim() || null,
      })
      onDone()
    } catch (err) {
      setProblem(err instanceof Error ? err.message : 'could not record it')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Plate title={`${line.name} paid for ${monthName(month)}`}>
      <form className="stack" onSubmit={save}>
        <div className="form-grid">
          <label className="field">
            Amount ({line.currency})
            <input value={amount} onChange={(e) => setAmount(e.target.value)} inputMode="decimal" autoFocus />
          </label>
          <label className="field">
            Paid on
            <input type="date" value={paidOn} max={todayISO()} onChange={(e) => setPaidOn(e.target.value)} />
          </label>
          <label className="field">
            Note (optional)
            <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="UPI ref, cheque no…" />
          </label>
        </div>
        <div className="field">
          How
          <Segmented<PayMethod>
            label="How it was paid"
            value={method}
            options={payMethods.map((m) => ({ value: m, label: m === 'upi' ? 'UPI' : m[0].toUpperCase() + m.slice(1) }))}
            onPick={setMethod}
          />
        </div>
        <div className="row row--start">
          <PlateKey type="submit" disabled={busy}>
            Save payment
          </PlateKey>
          <Quiet onClick={onDone}>Cancel</Quiet>
        </div>
        <Problem text={problem} />
      </form>
    </Plate>
  )
}

// A bar per month for the main currency. Months with nothing still get a stub,
// so a quiet month reads as quiet rather than missing.
function YearChart({ rows }: { rows: Received[] }) {
  const currencies = [...new Set(rows.flatMap((r) => Object.keys(r.totals)))]
  const [pick, setPick] = useState<string | null>(null)
  const cur = pick ?? currencies[0]

  if (!cur) return <Empty>Payments you record show up here month by month.</Empty>

  const values = rows.map((r) => r.totals[cur] ?? 0)
  const top = Math.max(...values, 1)
  const total = values.reduce((a, b) => a + b, 0)
  const w = 100 / rows.length

  return (
    <div>
      <div className="row">
        <div>
          <div className="label">Last {rows.length} months</div>
          <div className="tile__value">{money(total, cur)}</div>
        </div>
        {currencies.length > 1 && (
          <Segmented label="Currency" value={cur} options={currencies.map((c) => ({ value: c, label: c }))} onPick={setPick} />
        )}
      </div>
      <div className="chart">
        <svg viewBox="0 0 100 40" preserveAspectRatio="none" role="img" aria-label={`Money received per month in ${cur}`}>
          {values.map((v, i) => {
            const h = v === 0 ? 0.8 : Math.max(1.5, (v / top) * 38)
            return (
              <rect key={rows[i].month} className={v === 0 ? 'bar bar--none' : 'bar'} x={i * w + w * 0.18} width={w * 0.64} y={40 - h} height={h} rx={0.6}>
                <title>
                  {monthName(rows[i].month)}: {money(v, cur)}
                </title>
              </rect>
            )
          })}
        </svg>
        <div className="chart__feet">
          {rows.map((r) => (
            <span key={r.month}>{monthName(r.month).slice(0, 3)}</span>
          ))}
        </div>
      </div>
    </div>
  )
}

export function MyFeesPage() {
  const mine = usePoll<Payment[]>(api.myPayments, 300_000)

  return (
    <div className="stack">
      <h1>My fees</h1>
      <Plate index={1} title="What your tutor has recorded">
        <AsyncPanel poll={mine}>
          {(list) =>
            list.length === 0 ? (
              <Empty>No payments recorded yet.</Empty>
            ) : (
              <table className="table">
                <thead>
                  <tr>
                    <th>For</th>
                    <th>Paid on</th>
                    <th>How</th>
                    <th className="num">Amount</th>
                  </tr>
                </thead>
                <tbody>
                  {list.map((p) => (
                    <tr key={p.id}>
                      <td>{monthName(p.for_month)}</td>
                      <td>{dayLabel(p.paid_on)}</td>
                      <td>{p.method.toUpperCase()}</td>
                      <td className="num">{money(p.amount_minor, p.currency)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )
          }
        </AsyncPanel>
        <div className="muted" style={{ fontSize: '.8rem', marginTop: '.7rem' }}>
          If something is missing, message your tutor; only they can change this list.
        </div>
      </Plate>
    </div>
  )
}
