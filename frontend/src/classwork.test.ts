import { describe, expect, it } from 'vitest'
import { clockOffset, secondsLeft, toCSV } from './classwork'

describe('the test clock', () => {
  it('follows the server even when the laptop is wrong', () => {
    const laptopFast = Date.parse('2026-09-07T10:05:00Z')
    const offset = clockOffset('2026-09-07T10:00:00Z', laptopFast)
    expect(secondsLeft('2026-09-07T10:30:00Z', offset, laptopFast)).toBe(30 * 60)
  })

  it('never goes below zero', () => {
    expect(secondsLeft('2026-09-07T10:00:00Z', 0, Date.parse('2026-09-07T11:00:00Z'))).toBe(0)
  })
})

describe('toCSV', () => {
  it('quotes what needs quoting', () => {
    expect(
      toCSV([
        ['Name', 'Score'],
        ['Rao, Aarav', 7],
      ]),
    ).toBe('Name,Score\n"Rao, Aarav",7')
  })

  it('defuses spreadsheet formulas', () => {
    expect(toCSV([['=HYPERLINK("x")']])).toBe(`"'=HYPERLINK(""x"")"`)
  })
})
