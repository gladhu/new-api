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
import type { ChannelSpeedPoint } from '@/features/dashboard/types'
import { getStartOfDay } from '@/lib/time'

const HOURS_IN_DAY = 24

export type SpeedMetric = 'ttft' | 'tpot'

export interface SpeedSeriesPoint {
  hour: string
  hourIndex: number
  series: string
  value: number | null
  requests: number
}

interface SpeedSums {
  requests: number
  ttftSumMs: number
  ttftCount: number
  outputTokens: number
  generationMs: number
}

export function formatFirstTokenLatency(seconds: number): string {
  if (seconds >= 100) return `${seconds.toFixed(0)}s`
  return `${seconds.toFixed(2)}s`
}

export function formatOutputTokenLatency(ms: number): string {
  if (ms >= 100) return `${Math.round(ms)} ms`
  return `${ms.toFixed(1)} ms`
}

// latencyAxisMax keeps a few slow hours from stretching the axis.
// The plotted values stay unchanged, so a hover still shows the real latency.
export function latencyAxisMax(
  values: Array<number | null | undefined>
): number | null {
  const sorted: number[] = []
  for (const value of values) {
    if (typeof value === 'number' && Number.isFinite(value) && value >= 0) {
      sorted.push(value)
    }
  }
  if (sorted.length < 8) return null
  sorted.sort((left, right) => left - right)
  const max = sorted.at(-1) ?? 0
  const typicalIndex = Math.min(
    sorted.length - 1,
    Math.ceil(sorted.length * 0.95) - 1
  )
  const typical = sorted.at(typicalIndex) ?? max
  if (typical <= 0 || max <= typical * 2) return null
  return typical * 1.35
}

// firstTokenSeconds is ttft_sum_ms / ttft_count, in seconds.
// A non-positive sample count has no latency.
export function firstTokenSeconds(sumMs: number, count: number): number | null {
  if (
    !Number.isFinite(sumMs) ||
    !Number.isFinite(count) ||
    count <= 0 ||
    sumMs < 0
  ) {
    return null
  }
  return sumMs / count / 1000
}

// outputTokenMs is generation_ms / output_tokens, in milliseconds per token.
export function outputTokenMs(
  generationMs: number,
  outputTokens: number
): number | null {
  if (
    !Number.isFinite(generationMs) ||
    !Number.isFinite(outputTokens) ||
    outputTokens <= 0 ||
    generationMs <= 0
  ) {
    return null
  }
  return generationMs / outputTokens
}

export function speedValue(
  metric: SpeedMetric,
  sums: SpeedSums
): number | null {
  if (metric === 'ttft') {
    return firstTokenSeconds(sums.ttftSumMs, sums.ttftCount)
  }
  return outputTokenMs(sums.generationMs, sums.outputTokens)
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

function emptySums(): SpeedSums[] {
  return Array.from({ length: HOURS_IN_DAY }, () => ({
    requests: 0,
    ttftSumMs: 0,
    ttftCount: 0,
    outputTokens: 0,
    generationMs: 0,
  }))
}

function accumulateDay(
  points: ChannelSpeedPoint[],
  day: Date,
  capAt?: Date
): SpeedSums[] {
  const buckets = emptySums()
  const dayKey = localDayKey(day)
  for (const point of points) {
    if (!Number.isFinite(point.created_at)) continue
    const instant = new Date(point.created_at * 1000)
    if (localDayKey(instant) !== dayKey) continue
    if (capAt && instant.getTime() > capAt.getTime()) continue
    const hour = instant.getHours()
    const bucket = buckets[hour]
    if (!bucket) continue
    if (Number.isFinite(point.request_count) && point.request_count > 0) {
      bucket.requests += point.request_count
    }
    if (Number.isFinite(point.ttft_sum_ms) && point.ttft_sum_ms > 0) {
      bucket.ttftSumMs += point.ttft_sum_ms
    }
    if (Number.isFinite(point.ttft_count) && point.ttft_count > 0) {
      bucket.ttftCount += point.ttft_count
    }
    if (Number.isFinite(point.output_tokens) && point.output_tokens > 0) {
      bucket.outputTokens += point.output_tokens
    }
    if (Number.isFinite(point.generation_ms) && point.generation_ms > 0) {
      bucket.generationMs += point.generation_ms
    }
  }
  return buckets
}

export function buildSpeedSeries(input: {
  metric: SpeedMetric
  points: ChannelSpeedPoint[]
  day: Date
  lastHour: number
  series: string
  capAt?: Date
}): SpeedSeriesPoint[] {
  const buckets = accumulateDay(input.points, input.day, input.capAt)
  const end = Math.min(HOURS_IN_DAY - 1, Math.max(0, input.lastHour))
  const series: SpeedSeriesPoint[] = []
  for (let hour = 0; hour <= end; hour += 1) {
    const sums = buckets[hour] ?? {
      requests: 0,
      ttftSumMs: 0,
      ttftCount: 0,
      outputTokens: 0,
      generationMs: 0,
    }
    series.push({
      hour: formatHourLabel(hour),
      hourIndex: hour,
      series: input.series,
      value: speedValue(input.metric, sums),
      requests: sums.requests,
    })
  }
  return series
}

function eachSpeedDay(start: Date, end: Date): Date[] {
  const from = getStartOfDay(start)
  const to = getStartOfDay(end)
  const cursor = from.getTime() <= to.getTime() ? new Date(from) : new Date(to)
  const lastTime = Math.max(from.getTime(), to.getTime())
  const days: Date[] = []
  while (cursor.getTime() <= lastTime && days.length < 370) {
    days.push(new Date(cursor))
    cursor.setDate(cursor.getDate() + 1)
  }
  return days
}

function daySpeedSums(
  points: ChannelSpeedPoint[],
  day: Date,
  capAt?: Date
): SpeedSums {
  const sameDay = Boolean(capAt && localDayKey(capAt) === localDayKey(day))
  const buckets = accumulateDay(points, day, sameDay ? capAt : undefined)
  const end = sameDay && capAt ? capAt.getHours() : HOURS_IN_DAY - 1
  const total: SpeedSums = {
    requests: 0,
    ttftSumMs: 0,
    ttftCount: 0,
    outputTokens: 0,
    generationMs: 0,
  }
  for (let hour = 0; hour <= end; hour += 1) {
    const bucket = buckets[hour]
    if (!bucket) continue
    total.requests += bucket.requests
    total.ttftSumMs += bucket.ttftSumMs
    total.ttftCount += bucket.ttftCount
    total.outputTokens += bucket.outputTokens
    total.generationMs += bucket.generationMs
  }
  return total
}

export function summarizeSpeed(
  metric: SpeedMetric,
  points: ChannelSpeedPoint[],
  day: Date,
  capAt?: Date
): number | null {
  return speedValue(metric, daySpeedSums(points, day, capAt))
}

// buildSpeedDailySeries is one point per day. Each value divides that day's
// summed counters. A day with no samples for the metric is blank.
export function buildSpeedDailySeries(input: {
  metric: SpeedMetric
  points: ChannelSpeedPoint[]
  start: Date
  end: Date
  now?: Date
  series: string
}): SpeedSeriesPoint[] {
  return eachSpeedDay(input.start, input.end).map((day, index) => {
    const sums = daySpeedSums(input.points, day, input.now)
    return {
      hour: formatCumulativeDayLabel(day),
      hourIndex: index,
      series: input.series,
      value: speedValue(input.metric, sums),
      requests: sums.requests,
    }
  })
}

// summarizeSpeedRange divides the period's summed counters, not the average of
// the daily latencies.
export function summarizeSpeedRange(
  metric: SpeedMetric,
  points: ChannelSpeedPoint[],
  start: Date,
  end: Date,
  now?: Date
): number | null {
  const total: SpeedSums = {
    requests: 0,
    ttftSumMs: 0,
    ttftCount: 0,
    outputTokens: 0,
    generationMs: 0,
  }
  for (const day of eachSpeedDay(start, end)) {
    const sums = daySpeedSums(points, day, now)
    total.requests += sums.requests
    total.ttftSumMs += sums.ttftSumMs
    total.ttftCount += sums.ttftCount
    total.outputTokens += sums.outputTokens
    total.generationMs += sums.generationMs
  }
  return speedValue(metric, total)
}

export function buildSpeedComparisonSeries(input: {
  metric: SpeedMetric
  now: Date
  today: ChannelSpeedPoint[]
  yesterday: ChannelSpeedPoint[]
  lastWeek: ChannelSpeedPoint[]
  compareDate?: Date | null
  compare?: ChannelSpeedPoint[]
  labels: { today: string; yesterday: string; lastWeek: string }
  compareLabel?: string
}): SpeedSeriesPoint[] {
  const yesterday = shiftLocalDays(input.now, -1)
  const lastWeek = shiftLocalDays(input.now, -7)
  const series = [
    ...buildSpeedSeries({
      metric: input.metric,
      points: input.today,
      day: input.now,
      lastHour: input.now.getHours(),
      series: input.labels.today,
      capAt: input.now,
    }),
    ...buildSpeedSeries({
      metric: input.metric,
      points: input.yesterday,
      day: yesterday,
      lastHour: HOURS_IN_DAY - 1,
      series: input.labels.yesterday,
    }),
    ...buildSpeedSeries({
      metric: input.metric,
      points: input.lastWeek,
      day: lastWeek,
      lastHour: HOURS_IN_DAY - 1,
      series: input.labels.lastWeek,
    }),
  ]
  if (
    input.compareDate &&
    input.compare &&
    input.compareLabel &&
    isSelectableCompareDay(input.compareDate, input.now) &&
    localDayKey(input.compareDate) !== localDayKey(lastWeek)
  ) {
    series.push(
      ...buildSpeedSeries({
        metric: input.metric,
        points: input.compare,
        day: getStartOfDay(input.compareDate),
        lastHour: HOURS_IN_DAY - 1,
        series: input.compareLabel,
      })
    )
  }
  return series
}

export function buildSpeedChannelSeries(input: {
  metric: SpeedMetric
  day: Date
  now: Date
  allPoints: ChannelSpeedPoint[]
  allLabel: string
  channels: Array<{ label: string; points: ChannelSpeedPoint[] }>
  other?: { label: string; points: ChannelSpeedPoint[] } | null
}): SpeedSeriesPoint[] {
  const sameDay = localDayKey(input.day) === localDayKey(input.now)
  const lastHour = sameDay ? input.now.getHours() : HOURS_IN_DAY - 1
  const capAt = sameDay ? input.now : undefined
  const series = buildSpeedSeries({
    metric: input.metric,
    points: input.allPoints,
    day: input.day,
    lastHour,
    series: input.allLabel,
    capAt,
  })
  for (const channel of input.channels) {
    series.push(
      ...buildSpeedSeries({
        metric: input.metric,
        points: channel.points,
        day: input.day,
        lastHour,
        series: channel.label,
        capAt,
      })
    )
  }
  if (input.other && input.other.points.length > 0) {
    series.push(
      ...buildSpeedSeries({
        metric: input.metric,
        points: input.other.points,
        day: input.day,
        lastHour,
        series: input.other.label,
        capAt,
      })
    )
  }
  return series
}

export function hasSpeedValue(points: SpeedSeriesPoint[]): boolean {
  return points.some((point) => point.value != null)
}
