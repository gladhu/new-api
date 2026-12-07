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
import {
  formatCumulativeDayLabel,
  isSelectableCompareDay,
} from '@/features/dashboard/lib/cumulative-consumption'
import type { CacheHitPoint } from '@/features/dashboard/types'
import { getEndOfDay, getStartOfDay } from '@/lib/time'

const HOURS_IN_DAY = 24
export const CACHE_HIT_DAY_LOOKBACK = 365

export interface CacheHitSeriesPoint {
  hour: string
  hourIndex: number
  series: string
  value: number | null
}

export function formatCacheHitRate(rate: number, digits = 2): string {
  return `${(rate * 100).toFixed(digits)}%`
}

// cacheHitRate is cached_read_tokens / prompt_tokens. A non-positive prompt total has no rate.
// The ratio is not clamped: Claude logs can put cache reads outside prompt_tokens.
export function cacheHitRate(read: number, prompt: number): number | null {
  if (!Number.isFinite(read) || !Number.isFinite(prompt) || prompt <= 0 || read < 0) {
    return null
  }
  return read / prompt
}

export function cacheHitDayRange(day: Date): {
  start_timestamp: number
  end_timestamp: number
} {
  return {
    start_timestamp: Math.floor(getStartOfDay(day).getTime() / 1000),
    end_timestamp: Math.floor(getEndOfDay(day).getTime() / 1000),
  }
}

export function isSelectableCacheHitDay(date: Date, now: Date): boolean {
  const day = getStartOfDay(date).getTime()
  const today = getStartOfDay(now).getTime()
  const min = new Date(today)
  min.setDate(min.getDate() - CACHE_HIT_DAY_LOOKBACK)
  return day >= min.getTime() && day <= today
}

export function cacheHitChannelLabels(
  channels: Array<{ channel_id: number; channel_name: string }>,
  deletedLabel: (id: number) => string
): string[] {
  const base = channels.map((channel) => {
    const name = channel.channel_name.trim()
    return name || deletedLabel(channel.channel_id)
  })
  const counts = new Map<string, number>()
  for (const label of base) {
    counts.set(label, (counts.get(label) ?? 0) + 1)
  }
  return base.map((label, index) => {
    if ((counts.get(label) ?? 0) < 2) return label
    return `${label} (#${channels[index]?.channel_id ?? index})`
  })
}

function localDayKey(date: Date): string {
  return `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`
}

function formatHourLabel(hour: number): string {
  return `${String(hour).padStart(2, '0')}:00`
}

function shiftLocalDays(date: Date, days: number): Date {
  const next = getStartOfDay(date)
  next.setDate(next.getDate() + days)
  return next
}

function accumulateDay(
  points: CacheHitPoint[],
  day: Date,
  capAt?: Date
): { read: number[]; prompt: number[] } {
  const read = Array.from({ length: HOURS_IN_DAY }, () => 0)
  const prompt = Array.from({ length: HOURS_IN_DAY }, () => 0)
  const dayKey = localDayKey(day)
  for (const point of points) {
    if (!Number.isFinite(point.created_at)) continue
    const instant = new Date(point.created_at * 1000)
    if (localDayKey(instant) !== dayKey) continue
    if (capAt && instant.getTime() > capAt.getTime()) continue
    const hour = instant.getHours()
    if (Number.isFinite(point.prompt_tokens) && point.prompt_tokens > 0) {
      prompt[hour] += point.prompt_tokens
    }
    if (Number.isFinite(point.cache_read_tokens) && point.cache_read_tokens > 0) {
      read[hour] += point.cache_read_tokens
    }
  }
  return { read, prompt }
}

export function buildCacheHitSeries(input: {
  points: CacheHitPoint[]
  day: Date
  lastHour: number
  series: string
  capAt?: Date
}): CacheHitSeriesPoint[] {
  const buckets = accumulateDay(input.points, input.day, input.capAt)
  const end = Math.min(HOURS_IN_DAY - 1, Math.max(0, input.lastHour))
  const series: CacheHitSeriesPoint[] = []
  for (let hour = 0; hour <= end; hour += 1) {
    series.push({
      hour: formatHourLabel(hour),
      hourIndex: hour,
      series: input.series,
      value: cacheHitRate(buckets.read[hour] ?? 0, buckets.prompt[hour] ?? 0),
    })
  }
  return series
}

function dayTokenTotals(
  points: CacheHitPoint[],
  day: Date,
  capAt?: Date
): { read: number; prompt: number } {
  const sameDay = Boolean(capAt && localDayKey(capAt) === localDayKey(day))
  const buckets = accumulateDay(points, day, sameDay ? capAt : undefined)
  const end = sameDay && capAt ? capAt.getHours() : HOURS_IN_DAY - 1
  let read = 0
  let prompt = 0
  for (let hour = 0; hour <= end; hour += 1) {
    read += buckets.read[hour] ?? 0
    prompt += buckets.prompt[hour] ?? 0
  }
  return { read, prompt }
}

export function summarizeCacheHit(
  points: CacheHitPoint[],
  day: Date,
  capAt?: Date
): number | null {
  const totals = dayTokenTotals(points, day, capAt)
  return cacheHitRate(totals.read, totals.prompt)
}

function orderedCacheHitDays(start: Date, end: Date): { first: Date; last: Date } {
  const from = getStartOfDay(start)
  const to = getStartOfDay(end)
  if (from.getTime() <= to.getTime()) return { first: from, last: to }
  return { first: to, last: from }
}

function eachCacheHitDay(start: Date, end: Date): Date[] {
  const bounds = orderedCacheHitDays(start, end)
  const days: Date[] = []
  const cursor = new Date(bounds.first)
  while (cursor.getTime() <= bounds.last.getTime()) {
    days.push(new Date(cursor))
    cursor.setDate(cursor.getDate() + 1)
  }
  return days
}

export function defaultCacheHitPeriod(now: Date): { start: Date; end: Date } {
  const end = getStartOfDay(now)
  return { start: shiftLocalDays(end, -6), end }
}

export function cacheHitSpan(start: Date, end: Date): {
  start_timestamp: number
  end_timestamp: number
} {
  const bounds = orderedCacheHitDays(start, end)
  return {
    start_timestamp: Math.floor(bounds.first.getTime() / 1000),
    end_timestamp: Math.floor(getEndOfDay(bounds.last).getTime() / 1000),
  }
}

export interface CacheHitDayTotal {
  series: string
  value: number | null
}

// buildCacheHitComparisonSeries draws one hourly line per day. totals is each
// day's cache reads divided by that day's prompt tokens.
export function buildCacheHitComparisonSeries(input: {
  now: Date
  today: CacheHitPoint[]
  yesterday: CacheHitPoint[]
  lastWeek: CacheHitPoint[]
  compareDate?: Date | null
  compare?: CacheHitPoint[]
  labels: { today: string; yesterday: string; lastWeek: string }
  compareLabel?: string
}): { points: CacheHitSeriesPoint[]; totals: CacheHitDayTotal[] } {
  const yesterday = shiftLocalDays(input.now, -1)
  const lastWeek = shiftLocalDays(input.now, -7)
  const days: Array<{
    points: CacheHitPoint[]
    day: Date
    lastHour: number
    series: string
    capAt?: Date
  }> = [
    {
      points: input.today,
      day: input.now,
      lastHour: input.now.getHours(),
      series: input.labels.today,
      capAt: input.now,
    },
    {
      points: input.yesterday,
      day: yesterday,
      lastHour: HOURS_IN_DAY - 1,
      series: input.labels.yesterday,
    },
    {
      points: input.lastWeek,
      day: lastWeek,
      lastHour: HOURS_IN_DAY - 1,
      series: input.labels.lastWeek,
    },
  ]
  if (
    input.compareDate &&
    input.compare &&
    input.compareLabel &&
    isSelectableCompareDay(input.compareDate, input.now) &&
    localDayKey(input.compareDate) !== localDayKey(lastWeek)
  ) {
    days.push({
      points: input.compare,
      day: getStartOfDay(input.compareDate),
      lastHour: HOURS_IN_DAY - 1,
      series: input.compareLabel,
    })
  }
  const points: CacheHitSeriesPoint[] = []
  const totals: CacheHitDayTotal[] = []
  for (const day of days) {
    points.push(
      ...buildCacheHitSeries({
        points: day.points,
        day: day.day,
        lastHour: day.lastHour,
        series: day.series,
        capAt: day.capAt,
      })
    )
    totals.push({
      series: day.series,
      value: summarizeCacheHit(day.points, day.day, day.capAt),
    })
  }
  return { points, totals }
}

// buildCacheHitDailySeries is one point per day. Each value is that day's cache
// reads divided by that day's prompt tokens. A day with no prompt tokens is blank.
export function buildCacheHitDailySeries(input: {
  points: CacheHitPoint[]
  start: Date
  end: Date
  now?: Date
  series: string
}): CacheHitSeriesPoint[] {
  return eachCacheHitDay(input.start, input.end).map((day, index) => ({
    hour: formatCumulativeDayLabel(day),
    hourIndex: index,
    series: input.series,
    value: summarizeCacheHit(input.points, day, input.now),
  }))
}

// summarizeCacheHitRange is the selected period's rate: total cache reads
// divided by total prompt tokens, not the average of the daily rates.
export function summarizeCacheHitRange(
  points: CacheHitPoint[],
  start: Date,
  end: Date,
  now?: Date
): number | null {
  let read = 0
  let prompt = 0
  for (const day of eachCacheHitDay(start, end)) {
    const totals = dayTokenTotals(points, day, now)
    read += totals.read
    prompt += totals.prompt
  }
  return cacheHitRate(read, prompt)
}

export function buildCacheHitChannelSeries(input: {
  day: Date
  now: Date
  allPoints: CacheHitPoint[]
  allLabel: string
  channels: Array<{ label: string; points: CacheHitPoint[] }>
}): CacheHitSeriesPoint[] {
  const sameDay = localDayKey(input.day) === localDayKey(input.now)
  const lastHour = sameDay ? input.now.getHours() : HOURS_IN_DAY - 1
  const capAt = sameDay ? input.now : undefined
  const series = buildCacheHitSeries({
    points: input.allPoints,
    day: input.day,
    lastHour,
    series: input.allLabel,
    capAt,
  })
  for (const channel of input.channels) {
    series.push(
      ...buildCacheHitSeries({
        points: channel.points,
        day: input.day,
        lastHour,
        series: channel.label,
        capAt,
      })
    )
  }
  return series
}

export function hasCacheHitValue(points: CacheHitSeriesPoint[]): boolean {
  return points.some((point) => point.value != null)
}
