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
import { describe, expect, test } from 'vitest'

import {
  buildCumulativeConsumptionSeries,
  buildCumulativeConsumptionSpec,
  buildDailyTokenSeries,
  buildDailyUnitCostSeries,
  buildHourlyUnitCostSeries,
  dailyTokenSpan,
  defaultDailyTokenPeriod,
  formatCumulativeDayLabel,
  getCumulativeQueryRange,
  isSelectableCompareDay,
  isSelectableDailyTokenDay,
  quotaPerHundredMillionTokens,
  summarizeDailyUnitCost,
} from '@/features/dashboard/lib/cumulative-consumption'

const labels = {
  today: 'Today',
  yesterday: 'Yesterday',
  lastWeek: 'Same day last week',
}

function unix(date: Date): number {
  return Math.floor(date.getTime() / 1000)
}

describe('cumulative consumption comparison', () => {
  const now = new Date(2026, 9, 29, 15, 30, 0)

  test('accumulates today through the current hour and keeps yesterday full', () => {
    const series = buildCumulativeConsumptionSeries({
      now,
      metric: 'quota',
      labels,
      points: [
        { created_at: unix(new Date(2026, 9, 29, 10, 0, 0)), quota: 100 },
        { created_at: unix(new Date(2026, 9, 29, 10, 0, 0)), quota: 20 },
        { created_at: unix(new Date(2026, 9, 29, 15, 0, 0)), quota: 50 },
        { created_at: unix(new Date(2026, 9, 29, 16, 0, 0)), quota: 999 },
        { created_at: unix(new Date(2026, 9, 28, 8, 0, 0)), quota: 10 },
        { created_at: unix(new Date(2026, 9, 28, 20, 0, 0)), quota: 40 },
        { created_at: unix(new Date(2026, 9, 27, 1, 0, 0)), quota: 5 },
      ],
    })

    const today = series.filter((point) => point.kind === 'today')
    const yesterday = series.filter((point) => point.kind === 'yesterday')

    expect(today).toHaveLength(16)
    expect(today[10]).toMatchObject({ hour: '10:00', value: 120, hourly: 120 })
    expect(today[14]).toMatchObject({ hour: '14:00', value: 120, hourly: 0 })
    expect(today[15]).toMatchObject({ hour: '15:00', value: 170, hourly: 50 })
    expect(yesterday).toHaveLength(24)
    expect(yesterday[8]).toMatchObject({ hour: '08:00', value: 10, hourly: 10 })
    expect(yesterday[20]).toMatchObject({
      hour: '20:00',
      value: 50,
      hourly: 40,
    })
    expect(yesterday[23]).toMatchObject({ hour: '23:00', value: 50, hourly: 0 })
    expect(series.some((point) => point.kind === 'compare')).toBe(false)
  })

  test('adds a zero-filled curve for another day inside the last month', () => {
    const series = buildCumulativeConsumptionSeries({
      now,
      metric: 'quota',
      labels,
      compareDate: new Date(2026, 9, 27, 18, 0, 0),
      points: [
        { created_at: unix(new Date(2026, 9, 27, 1, 0, 0)), quota: 5 },
        { created_at: unix(new Date(2026, 9, 26, 1, 0, 0)), quota: 80 },
      ],
    })

    const compare = series.filter((point) => point.kind === 'compare')
    expect(compare).toHaveLength(24)
    expect(compare[0]?.series).toBe('2026-10-27')
    expect(compare[1]).toMatchObject({ hour: '01:00', value: 5, hourly: 5 })
    expect(compare[23]).toMatchObject({ hour: '23:00', value: 5, hourly: 0 })
  })

  test('adds a full-day curve for the same weekday one week ago', () => {
    const series = buildCumulativeConsumptionSeries({
      now,
      metric: 'quota',
      labels,
      points: [
        { created_at: unix(new Date(2026, 9, 22, 9, 0, 0)), quota: 30 },
        { created_at: unix(new Date(2026, 9, 22, 21, 0, 0)), quota: 70 },
        { created_at: unix(new Date(2026, 9, 21, 9, 0, 0)), quota: 999 },
      ],
    })

    const lastWeek = series.filter((point) => point.kind === 'lastWeek')
    expect(lastWeek).toHaveLength(24)
    expect(lastWeek[0]?.series).toBe('Same day last week')
    expect(lastWeek[9]).toMatchObject({ hour: '09:00', value: 30, hourly: 30 })
    expect(lastWeek[23]).toMatchObject({ hour: '23:00', value: 100, hourly: 0 })
  })

  test('does not duplicate the last-week curve when it is picked as the comparison day', () => {
    const series = buildCumulativeConsumptionSeries({
      now,
      metric: 'quota',
      labels,
      compareDate: new Date(2026, 9, 22),
      points: [],
    })

    expect(series.some((point) => point.kind === 'compare')).toBe(false)
    expect(series.some((point) => point.kind === 'lastWeek')).toBe(true)
  })

  test('ignores a comparison day that is today or yesterday', () => {
    const series = buildCumulativeConsumptionSeries({
      now,
      metric: 'quota',
      labels,
      compareDate: new Date(2026, 9, 28, 12, 0, 0),
      points: [],
    })

    expect(series.some((point) => point.kind === 'compare')).toBe(false)
  })

  test('allows a comparison day from 30 days ago through the day before yesterday', () => {
    expect(isSelectableCompareDay(new Date(2026, 8, 29), now)).toBe(true)
    expect(isSelectableCompareDay(new Date(2026, 8, 28), now)).toBe(false)
    expect(isSelectableCompareDay(new Date(2026, 9, 27), now)).toBe(true)
    expect(isSelectableCompareDay(new Date(2026, 9, 28), now)).toBe(false)
    expect(isSelectableCompareDay(new Date(2026, 9, 29), now)).toBe(false)
  })

  test('keeps the query window inside the one-month server limit', () => {
    const range = getCumulativeQueryRange(now)
    expect(range.end_timestamp).toBeGreaterThan(range.start_timestamp)
    expect(range.end_timestamp - range.start_timestamp).toBeLessThanOrEqual(
      32 * 24 * 60 * 60
    )
  })

  test.each([
    ['tokens', [150, 15]],
    ['inputTokens', [100, 10]],
    ['outputTokens', [50, 5]],
    ['count', [3, 1]],
  ] as const)(
    'sums the %s metric per hour and ignores rows missing that field',
    (metric, [firstHour, secondHour]) => {
      const series = buildCumulativeConsumptionSeries({
        now,
        metric,
        labels,
        points: [
          {
            created_at: unix(new Date(2026, 9, 29, 9, 0, 0)),
            quota: 999,
            token_used: 150,
            prompt_tokens: 100,
            completion_tokens: 50,
            count: 3,
          },
          {
            created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
            quota: 999,
            token_used: 15,
            prompt_tokens: 10,
            completion_tokens: 5,
            count: 1,
          },
          { created_at: unix(new Date(2026, 9, 29, 11, 0, 0)), quota: 999 },
        ],
      })

      const today = series.filter((point) => point.kind === 'today')
      expect(today[9]).toMatchObject({ value: firstHour, hourly: firstHour })
      expect(today[10]).toMatchObject({
        value: firstHour + secondHour,
        hourly: secondHour,
      })
      expect(today[11]).toMatchObject({
        value: firstHour + secondHour,
        hourly: 0,
      })
    }
  )

  test('formats the tooltip with cumulative and hourly quota and keeps a zero axis usable', () => {
    const series = buildCumulativeConsumptionSeries({
      now,
      metric: 'quota',
      labels,
      points: [],
    })
    const spec = buildCumulativeConsumptionSpec({
      points: series,
      resolvedTheme: 'light',
      formatValue: (value) => `q:${value}`,
      formatPoint: (point) => `${point.value}/${point.hourly}`,
    })

    expect(spec.yField).toBe('value')
    expect(spec.xField).toBe('hour')
    const leftAxis = spec.axes.find((axis) => axis.orient === 'left')
    if (!leftAxis || leftAxis.orient !== 'left') {
      throw new Error('missing left axis')
    }
    expect(leftAxis.min).toBe(0)
    expect(leftAxis.max).toBe(1)
    expect(leftAxis.label.formatMethod(12)).toBe('q:12')
    const first = series[0]
    const tooltipValue = spec.tooltip.dimension.content[0]?.value
    if (!first || !tooltipValue) {
      throw new Error('missing tooltip point')
    }
    expect(tooltipValue(first)).toBe('0/0')
  })
})

describe('hourly cost per 100 million tokens', () => {
  const now = new Date(2026, 9, 29, 15, 30, 0)

  test('prices each hour from that hour spend and tokens, and averages by the day total', () => {
    const series = buildHourlyUnitCostSeries({
      now,
      labels,
      points: [
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          quota: 100,
          token_used: 100,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          quota: 100,
          token_used: 900,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 11, 0, 0)),
          quota: 50,
          token_used: 0,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 16, 0, 0)),
          quota: 999,
          token_used: 999,
        },
        {
          created_at: unix(new Date(2026, 9, 28, 8, 0, 0)),
          quota: 30,
          token_used: 300,
        },
      ],
    })

    const today = series.points.filter((point) => point.kind === 'today')
    const yesterday = series.points.filter(
      (point) => point.kind === 'yesterday'
    )
    expect(today).toHaveLength(16)
    expect(today[10]).toMatchObject({
      hour: '10:00',
      value: quotaPerHundredMillionTokens(200, 1000),
    })
    expect(today[11]?.value).toBeNull()
    expect(today.some((point) => point.hour === '16:00')).toBe(false)
    expect(yesterday).toHaveLength(24)
    expect(yesterday[8]?.value).toBe(quotaPerHundredMillionTokens(30, 300))

    const todayAverage = series.averages.find((item) => item.kind === 'today')
    expect(todayAverage?.value).toBe(quotaPerHundredMillionTokens(250, 1000))
    expect(todayAverage?.value).not.toBe(
      quotaPerHundredMillionTokens(200, 1000)
    )
  })

  test('leaves the average empty when a day has no tokens and skips a duplicate last-week curve', () => {
    const series = buildHourlyUnitCostSeries({
      now,
      labels,
      compareDate: new Date(2026, 9, 22),
      points: [
        {
          created_at: unix(new Date(2026, 9, 22, 9, 0, 0)),
          quota: 40,
          token_used: 400,
        },
      ],
    })

    expect(series.averages.map((item) => item.kind)).toEqual([
      'today',
      'yesterday',
      'lastWeek',
    ])
    expect(series.averages.find((item) => item.kind === 'today')?.value).toBe(
      null
    )
    const lastWeek = series.points.filter((point) => point.kind === 'lastWeek')
    expect(lastWeek).toHaveLength(24)
    expect(lastWeek[9]?.value).toBe(quotaPerHundredMillionTokens(40, 400))
  })

  test('adds another day inside the last month', () => {
    const series = buildHourlyUnitCostSeries({
      now,
      labels,
      compareDate: new Date(2026, 9, 27, 18, 0, 0),
      points: [
        {
          created_at: unix(new Date(2026, 9, 27, 1, 0, 0)),
          quota: 5,
          token_used: 50,
        },
      ],
    })

    const compare = series.points.filter((point) => point.kind === 'compare')
    expect(compare).toHaveLength(24)
    expect(compare[0]?.series).toBe('2026-10-27')
    expect(compare[1]?.value).toBe(quotaPerHundredMillionTokens(5, 50))
    expect(series.averages.find((item) => item.kind === 'compare')?.value).toBe(
      quotaPerHundredMillionTokens(5, 50)
    )
  })
})

describe('daily cost per 100 million tokens', () => {
  const now = new Date(2026, 9, 29, 15, 30, 0)

  test('prices each day from that day totals and prices the period from the summed totals', () => {
    const points = [
      {
        created_at: unix(new Date(2026, 9, 27, 10, 0, 0)),
        quota: 100,
        token_used: 100,
      },
      {
        created_at: unix(new Date(2026, 9, 28, 8, 0, 0)),
        quota: 50,
        token_used: 0,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
        quota: 200,
        token_used: 1000,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 11, 0, 0)),
        quota: 50,
        token_used: 0,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 16, 0, 0)),
        quota: 999,
        token_used: 999,
      },
      {
        created_at: unix(new Date(2026, 9, 26, 12, 0, 0)),
        quota: 9,
        token_used: 9,
      },
    ]
    const start = new Date(2026, 9, 27)
    const end = new Date(2026, 9, 29)
    const series = buildDailyUnitCostSeries({
      points,
      start,
      end,
      now,
      series: 'All models',
    })

    expect(series).toHaveLength(3)
    expect(series[0]).toMatchObject({
      hour: '2026-10-27',
      series: 'All models',
      value: quotaPerHundredMillionTokens(100, 100),
    })
    expect(series[1]?.value).toBeNull()
    expect(series[2]?.value).toBe(quotaPerHundredMillionTokens(250, 1000))
    const period = summarizeDailyUnitCost(points, start, end, now)
    const firstDay = quotaPerHundredMillionTokens(100, 100)
    const lastDay = quotaPerHundredMillionTokens(250, 1000)
    expect(period).toBe(quotaPerHundredMillionTokens(400, 1100))
    expect(firstDay).not.toBeNull()
    expect(lastDay).not.toBeNull()
    if (firstDay != null && lastDay != null) {
      expect(period).not.toBe((firstDay + lastDay) / 2)
    }
  })
})

describe('daily token usage', () => {
  test('sums each local day and leaves days with no usage at zero', () => {
    const series = buildDailyTokenSeries({
      start: new Date(2026, 9, 27, 18, 0, 0),
      end: new Date(2026, 9, 29, 2, 0, 0),
      metric: 'tokens',
      series: 'All models',
      points: [
        {
          created_at: unix(new Date(2026, 9, 27, 1, 0, 0)),
          quota: 0,
          token_used: 10,
          prompt_tokens: 4,
          completion_tokens: 6,
        },
        {
          created_at: unix(new Date(2026, 9, 27, 23, 0, 0)),
          quota: 0,
          token_used: 5,
          prompt_tokens: 1,
          completion_tokens: 4,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 8, 0, 0)),
          quota: 0,
          token_used: 7,
          prompt_tokens: 7,
          completion_tokens: 0,
        },
        {
          created_at: unix(new Date(2026, 9, 26, 12, 0, 0)),
          quota: 0,
          token_used: 99,
        },
        { created_at: Number.NaN, quota: 0, token_used: 3 },
      ],
    })

    expect(series).toEqual([
      { hour: '2026-10-27', hourIndex: 0, series: 'All models', value: 15 },
      { hour: '2026-10-28', hourIndex: 1, series: 'All models', value: 0 },
      { hour: '2026-10-29', hourIndex: 2, series: 'All models', value: 7 },
    ])
  })

  test('uses input or output tokens when that metric is selected', () => {
    const day = new Date(2026, 9, 29)
    const points = [
      {
        created_at: unix(new Date(2026, 9, 29, 3, 0, 0)),
        quota: 0,
        token_used: 10,
        prompt_tokens: 3,
        completion_tokens: 7,
      },
    ]

    expect(
      buildDailyTokenSeries({
        points,
        metric: 'inputTokens',
        start: day,
        end: day,
        series: 'gpt',
      })[0]?.value
    ).toBe(3)
    expect(
      buildDailyTokenSeries({
        points,
        metric: 'outputTokens',
        start: day,
        end: day,
        series: 'gpt',
      })[0]?.value
    ).toBe(7)
  })

  test('defaults to the last seven days and rejects days outside the past year', () => {
    const now = new Date(2026, 9, 29, 15, 0, 0)
    const period = defaultDailyTokenPeriod(now)

    expect(formatCumulativeDayLabel(period.start)).toBe('2026-10-23')
    expect(formatCumulativeDayLabel(period.end)).toBe('2026-10-29')
    expect(isSelectableDailyTokenDay(new Date(2026, 9, 29), now)).toBe(true)
    expect(isSelectableDailyTokenDay(new Date(2026, 9, 30), now)).toBe(false)
    expect(isSelectableDailyTokenDay(new Date(2025, 9, 29), now)).toBe(true)
    expect(isSelectableDailyTokenDay(new Date(2025, 9, 28), now)).toBe(false)
  })

  test('spans from the start of the first day through the end of the last day', () => {
    const span = dailyTokenSpan(
      new Date(2026, 9, 29, 15, 0, 0),
      new Date(2026, 9, 27, 1, 0, 0)
    )

    expect(span.start_timestamp).toBe(
      Math.floor(new Date(2026, 9, 27, 0, 0, 0, 0).getTime() / 1000)
    )
    expect(span.end_timestamp).toBe(
      Math.floor(new Date(2026, 9, 29, 23, 59, 59, 999).getTime() / 1000)
    )
  })
})
