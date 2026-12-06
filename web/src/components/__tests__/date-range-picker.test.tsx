/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, test } from 'vitest'

import { DateRangePicker, type DayRange } from '@/components/date-picker'
import { getStartOfDay } from '@/lib/time'

function ControlledPicker(props: {
  initial: DayRange
  onSelect: (range: DayRange) => void
  disabled?: (date: Date) => boolean
}) {
  const [selected, setSelected] = useState(props.initial)
  return (
    <DateRangePicker
      selected={selected}
      defaultMonth={new Date(2026, 10, 1)}
      disabled={props.disabled}
      onSelect={(range) => {
        setSelected(range)
        props.onSelect(range)
      }}
    />
  )
}

describe('date range picker', () => {
  test('shows the selected days and applies a completed range', async () => {
    const user = userEvent.setup()
    const calls: DayRange[] = []

    render(
      <ControlledPicker
        initial={{ from: new Date(2026, 10, 1), to: new Date(2026, 10, 3) }}
        onSelect={(range) => calls.push(range)}
        disabled={() => false}
      />
    )

    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveTextContent(
      '2026-11-01 – 2026-11-03'
    )

    await user.click(screen.getByRole('button', { name: 'Date Range' }))
    await user.click(screen.getByRole('button', { name: /November 10th/ }))
    await user.click(screen.getByRole('button', { name: /November 12th/ }))

    expect(calls).toHaveLength(1)
    expect(calls[0]?.from).toEqual(getStartOfDay(new Date(2026, 10, 10)))
    expect(calls[0]?.to).toEqual(getStartOfDay(new Date(2026, 10, 12)))
    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveTextContent(
      '2026-11-10 – 2026-11-12'
    )
  })

  test('does not apply a range that starts on a disabled day', async () => {
    const user = userEvent.setup()
    const calls: DayRange[] = []

    render(
      <ControlledPicker
        initial={{ from: new Date(2026, 10, 2), to: new Date(2026, 10, 4) }}
        onSelect={(range) => calls.push(range)}
        disabled={(date) => date.getDate() === 1}
      />
    )

    await user.click(screen.getByRole('button', { name: 'Date Range' }))
    expect(screen.getByRole('button', { name: /November 1st/ })).toBeDisabled()

    expect(calls).toHaveLength(0)
    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveTextContent(
      '2026-11-02 – 2026-11-04'
    )
  })
})
