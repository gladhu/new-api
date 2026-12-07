/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the License,
or (at your option) any later version.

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
  buildCacheHitChannelSeries,
  buildCacheHitComparisonSeries,
  buildCacheHitDailySeries,
  buildCacheHitSeries,
  cacheHitChannelLabels,
  cacheHitRate,
  cacheHitSpan,
  defaultCacheHitPeriod,
  summarizeCacheHit,
  summarizeCacheHitRange,
} from '@/features/dashboard/lib/cache-hit-rate'

function unix(date: Date): number {
  return Math.floor(date.getTime() / 1000)
}

describe('cache hit rate', () => {
  const now = new Date(2026, 9, 29, 15, 30, 0)

  test('divides summed tokens instead of averaging hourly rates', () => {
    const day = new Date(2026, 9, 29, 0, 0, 0)
    const points = [
      {
        created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
        cache_read_tokens: 90,
        prompt_tokens: 100,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 11, 0, 0)),
        cache_read_tokens: 0,
        prompt_tokens: 900,
      },
    ]

    expect(cacheHitRate(90, 100)).toBeCloseTo(0.9)
    expect(cacheHitRate(0, 900)).toBe(0)
    expect(summarizeCacheHit(points, day, now)).toBeCloseTo(0.09)
  })

  test('leaves a zero-prompt hour blank and keeps a rate above one', () => {
    const today = buildCacheHitSeries({
      points: [
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          cache_read_tokens: 10,
          prompt_tokens: 10,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          cache_read_tokens: 0,
          prompt_tokens: 90,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 16, 0, 0)),
          cache_read_tokens: 5,
          prompt_tokens: 5,
        },
      ],
      day: now,
      lastHour: now.getHours(),
      series: 'Today',
      capAt: now,
    })
    const yesterday = buildCacheHitSeries({
      points: [
        {
          created_at: unix(new Date(2026, 9, 28, 8, 0, 0)),
          cache_read_tokens: 30,
          prompt_tokens: 0,
        },
        {
          created_at: unix(new Date(2026, 9, 28, 9, 0, 0)),
          cache_read_tokens: 30,
          prompt_tokens: 10,
        },
      ],
      day: new Date(2026, 9, 28),
      lastHour: 23,
      series: 'Yesterday',
    })

    expect(today).toHaveLength(16)
    expect(today[10]?.value).toBeCloseTo(0.1)
    expect(today.some((point) => point.hour === '16:00')).toBe(false)
    expect(yesterday[8]?.value).toBeNull()
    expect(yesterday[9]?.value).toBe(3)
    expect(summarizeCacheHit([], new Date(2026, 9, 28))).toBeNull()
  })

  test('uses the all-channel sums for the selected day', () => {
    const day = new Date(2026, 9, 29, 0, 0, 0)
    const hour = unix(new Date(2026, 9, 29, 10, 0, 0))
    const series = buildCacheHitChannelSeries({
      day,
      now,
      allLabel: 'All channels',
      allPoints: [{ created_at: hour, cache_read_tokens: 50, prompt_tokens: 100 }],
      channels: [
        {
          label: 'aws',
          points: [{ created_at: hour, cache_read_tokens: 10, prompt_tokens: 10 }],
        },
        {
          label: 'azure',
          points: [{ created_at: hour, cache_read_tokens: 0, prompt_tokens: 90 }],
        },
      ],
    })
    const all = series.find((point) => point.series === 'All channels' && point.hour === '10:00')
    expect(all?.value).toBeCloseTo(0.5)
  })

  test('gives each comparison day its token total and keeps the period total separate', () => {
    const dayTotal = buildCacheHitComparisonSeries({
      now,
      labels: {
        today: 'Today',
        yesterday: 'Yesterday',
        lastWeek: 'Same day last week',
      },
      today: [
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          cache_read_tokens: 90,
          prompt_tokens: 100,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 11, 0, 0)),
          cache_read_tokens: 0,
          prompt_tokens: 900,
        },
        {
          created_at: unix(new Date(2026, 9, 29, 16, 0, 0)),
          cache_read_tokens: 100,
          prompt_tokens: 100,
        },
      ],
      yesterday: [
        {
          created_at: unix(new Date(2026, 9, 28, 9, 0, 0)),
          cache_read_tokens: 30,
          prompt_tokens: 10,
        },
      ],
      lastWeek: [
        {
          created_at: unix(new Date(2026, 9, 22, 1, 0, 0)),
          cache_read_tokens: 1,
          prompt_tokens: 2,
        },
      ],
      compareDate: new Date(2026, 9, 22),
      compare: [
        {
          created_at: unix(new Date(2026, 9, 22, 1, 0, 0)),
          cache_read_tokens: 1,
          prompt_tokens: 1,
        },
      ],
      compareLabel: '2026-10-22',
    })

    const today = dayTotal.points.filter((point) => point.series === 'Today')
    expect(today).toHaveLength(16)
    expect(today[10]?.value).toBeCloseTo(0.9)
    expect(today[11]?.value).toBeCloseTo(0)
    expect(dayTotal.totals.find((item) => item.series === 'Today')?.value).toBeCloseTo(0.09)
    expect(dayTotal.totals.find((item) => item.series === 'Yesterday')?.value).toBe(3)
    expect(dayTotal.totals.find((item) => item.series === 'Same day last week')?.value).toBeCloseTo(0.5)
    expect(dayTotal.points.some((point) => point.series === '2026-10-22')).toBe(false)

    const periodStart = new Date(2026, 9, 1)
    const periodEnd = new Date(2026, 9, 4)
    const periodNow = new Date(2026, 9, 4, 12, 0, 0)
    expect(
      summarizeCacheHitRange(
        [
          {
            created_at: unix(new Date(2026, 9, 1, 10, 0, 0)),
            cache_read_tokens: 90,
            prompt_tokens: 100,
          },
          {
            created_at: unix(new Date(2026, 9, 2, 10, 0, 0)),
            cache_read_tokens: 0,
            prompt_tokens: 900,
          },
          {
            created_at: unix(new Date(2026, 9, 4, 10, 0, 0)),
            cache_read_tokens: 10,
            prompt_tokens: 10,
          },
          {
            created_at: unix(new Date(2026, 9, 4, 15, 0, 0)),
            cache_read_tokens: 100,
            prompt_tokens: 100,
          },
        ],
        periodEnd,
        periodStart,
        periodNow
      )
    ).toBeCloseTo(100 / 1010)
  })

  test('draws one point per day and leaves a day without prompts blank', () => {
    const periodNow = new Date(2026, 9, 4, 12, 0, 0)
    const series = buildCacheHitDailySeries({
      points: [
        {
          created_at: unix(new Date(2026, 9, 1, 10, 0, 0)),
          cache_read_tokens: 90,
          prompt_tokens: 100,
        },
        {
          created_at: unix(new Date(2026, 9, 2, 10, 0, 0)),
          cache_read_tokens: 0,
          prompt_tokens: 900,
        },
        {
          created_at: unix(new Date(2026, 9, 4, 10, 0, 0)),
          cache_read_tokens: 10,
          prompt_tokens: 10,
        },
        {
          created_at: unix(new Date(2026, 9, 4, 15, 0, 0)),
          cache_read_tokens: 100,
          prompt_tokens: 100,
        },
      ],
      start: new Date(2026, 9, 4),
      end: new Date(2026, 9, 1),
      now: periodNow,
      series: 'gpt-a',
    })

    expect(series.map((point) => point.hour)).toEqual([
      '2026-10-01',
      '2026-10-02',
      '2026-10-03',
      '2026-10-04',
    ])
    expect(series.map((point) => point.series)).toEqual(['gpt-a', 'gpt-a', 'gpt-a', 'gpt-a'])
    expect(series[0]?.value).toBeCloseTo(0.9)
    expect(series[1]?.value).toBe(0)
    expect(series[2]?.value).toBeNull()
    expect(series[3]?.value).toBe(1)
  })

  test('defaults the period to the latest seven days', () => {
    const range = defaultCacheHitPeriod(now)
    const span = cacheHitSpan(range.start, range.end)

    expect(range.start).toEqual(new Date(2026, 9, 23))
    expect(range.end).toEqual(new Date(2026, 9, 29))
    expect(span.end_timestamp - span.start_timestamp).toBeGreaterThan(6 * 24 * 60 * 60)
    expect(span.end_timestamp - span.start_timestamp).toBeLessThan(8 * 24 * 60 * 60)
  })

  test('labels a missing channel and keeps duplicate names distinct', () => {
    expect(
      cacheHitChannelLabels(
        [
          { channel_id: 4, channel_name: 'aws' },
          { channel_id: 8, channel_name: 'aws' },
          { channel_id: 9, channel_name: '  ' },
        ],
        (id) => `deleted ${id}`
      )
    ).toEqual(['aws (#4)', 'aws (#8)', 'deleted 9'])
  })
})
