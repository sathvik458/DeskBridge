import { describe, expect, it } from 'vitest'
import { fromMinor, shiftMonth, toMinor } from './money'

describe('toMinor', () => {
  it('reads what people type', () => {
    expect(toMinor('1500')).toBe(150000)
    expect(toMinor('1,500.5')).toBe(150050)
    expect(toMinor(' 3 000 ')).toBe(300000)
  })

  it('refuses anything that is not a plain amount', () => {
    for (const bad of ['', 'abc', '-5', '1.234', '1e3']) expect(toMinor(bad)).toBeNull()
  })

  it('round-trips', () => {
    expect(fromMinor(150050)).toBe('1500.50')
    expect(fromMinor(300000)).toBe('3000')
  })
})

describe('shiftMonth', () => {
  it('crosses the year both ways', () => {
    expect(shiftMonth('2026-01', -1)).toBe('2025-12')
    expect(shiftMonth('2026-12', 1)).toBe('2027-01')
  })
})
