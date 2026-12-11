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
  buildSpeedChannelSeries,
  buildSpeedComparisonSeries,
  buildSpeedDailySeries,
  firstTokenSeconds,
  latencyAxisMax,
  outputTokenMs,
  summarizeSpeed,
  summarizeSpeedRange,
} from '@/features/dashboard/lib/channel-speed'

function unix(date: Date): number {
  return Math.floor(date.getTime() / 1000)
}

const labels = {
  today: 'Today',
  yesterday: 'Yesterday',
  lastWeek: 'Same day last week',
}

describe('channel speed', () => {
  const now = new Date(2026, 9, 29, 15, 30, 0)

  test('divides summed counters instead of averaging hourly latencies', () => {
    const day = new Date(2026, 9, 29, 0, 0, 0)
    const points = [
      {
        created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
        request_count: 1,
        ttft_sum_ms: 1000,
        ttft_count: 1,
        output_tokens: 10,
        generation_ms: 500,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 11, 0, 0)),
        request_count: 3,
        ttft_sum_ms: 9000,
        ttft_count: 3,
        output_tokens: 30,
        generation_ms: 9000,
      },
    ]

    expect(firstTokenSeconds(1000, 1)).toBeCloseTo(1)
    expect(outputTokenMs(500, 10)).toBeCloseTo(50)
    expect(summarizeSpeed('ttft', points, day, now)).toBeCloseTo(2.5)
    expect(summarizeSpeed('tpot', points, day, now)).toBeCloseTo(237.5)
  })

  test('leaves an hour blank when that metric has no samples', () => {
    const series = buildSpeedComparisonSeries({
      metric: 'ttft',
      now,
      labels,
      today: [
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          request_count: 4,
          ttft_sum_ms: 0,
          ttft_count: 0,
          output_tokens: 8,
          generation_ms: 400,
        },
      ],
      yesterday: [],
      lastWeek: [],
    })

    const hour = series.find(
      (point) => point.series === 'Today' && point.hour === '10:00'
    )
    expect(hour?.value).toBeNull()
    expect(hour?.requests).toBe(4)

    const tokenSeries = buildSpeedComparisonSeries({
      metric: 'tpot',
      now,
      labels,
      today: [
        {
          created_at: unix(new Date(2026, 9, 29, 10, 0, 0)),
          request_count: 4,
          ttft_sum_ms: 2000,
          ttft_count: 2,
          output_tokens: 8,
          generation_ms: 400,
        },
      ],
      yesterday: [],
      lastWeek: [],
    })
    const tokenHour = tokenSeries.find(
      (point) => point.series === 'Today' && point.hour === '10:00'
    )
    expect(tokenHour?.value).toBeCloseTo(50)
  })

  test('draws the busiest channels, the merged remainder, and every channel together', () => {
    const day = new Date(2026, 9, 28, 0, 0, 0)
    const point = {
      created_at: unix(new Date(2026, 9, 28, 9, 0, 0)),
      request_count: 2,
      ttft_sum_ms: 4000,
      ttft_count: 2,
      output_tokens: 20,
      generation_ms: 1000,
    }
    const series = buildSpeedChannelSeries({
      metric: 'ttft',
      day,
      now,
      allPoints: [point],
      allLabel: 'All channels',
      channels: [{ label: 'aws', points: [point] }],
      other: { label: 'Other', points: [point] },
    })

    const names = new Set(series.map((item) => item.series))
    expect(names.has('All channels')).toBe(true)
    expect(names.has('aws')).toBe(true)
    expect(names.has('Other')).toBe(true)
    const all = series.find(
      (item) => item.series === 'All channels' && item.hour === '09:00'
    )
    expect(all?.value).toBeCloseTo(2)
    expect(all?.requests).toBe(2)
  })

  test('divides each day from that day counters and the period from the summed counters', () => {
    const start = new Date(2026, 9, 27)
    const end = new Date(2026, 9, 29)
    const points = [
      {
        created_at: unix(new Date(2026, 9, 27, 10, 0, 0)),
        request_count: 1,
        ttft_sum_ms: 1000,
        ttft_count: 1,
        output_tokens: 10,
        generation_ms: 500,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 11, 0, 0)),
        request_count: 3,
        ttft_sum_ms: 9000,
        ttft_count: 3,
        output_tokens: 30,
        generation_ms: 9000,
      },
      {
        created_at: unix(new Date(2026, 9, 29, 16, 0, 0)),
        request_count: 9,
        ttft_sum_ms: 90000,
        ttft_count: 9,
        output_tokens: 90,
        generation_ms: 90000,
      },
    ]

    const series = buildSpeedDailySeries({
      metric: 'ttft',
      points,
      start,
      end,
      now,
      series: 'gpt-a',
    })

    expect(series).toHaveLength(3)
    expect(series[0]).toMatchObject({
      hour: '2026-10-27',
      series: 'gpt-a',
      value: 1,
      requests: 1,
    })
    expect(series[1]).toMatchObject({ value: null, requests: 0 })
    expect(series[2]?.value).toBeCloseTo(3)
    expect(summarizeSpeedRange('ttft', points, start, end, now)).toBeCloseTo(
      2.5
    )
    expect(summarizeSpeedRange('tpot', points, start, end, now)).toBeCloseTo(
      237.5
    )
  })

  test('caps the axis when a few hours are far above the rest', () => {
    const usual = Array.from({ length: 20 }, () => 3)
    expect(latencyAxisMax([...usual, 60])).toBeCloseTo(3 * 1.35)
    expect(latencyAxisMax([10, 12, 14, 16, 18, 20, 22, 24])).toBeNull()
    expect(latencyAxisMax([1, 60])).toBeNull()
  })
})
