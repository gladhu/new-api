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
import { getDashboardChartColors } from '@/features/dashboard/lib/charts'
import type { HourlyQuotaPoint } from '@/features/dashboard/types'
import { getEndOfDay, getStartOfDay } from '@/lib/time'

export const CUMULATIVE_COMPARE_LOOKBACK_DAYS = 30

// A daily token chart can cover a year. 366 inclusive days still fits a leap year.
export const DAILY_TOKEN_LOOKBACK_DAYS = 365

const HOURS_IN_DAY = 24
const TOKENS_PER_HUNDRED_MILLION = 100_000_000

export type CumulativeDayKind = 'today' | 'yesterday' | 'lastWeek' | 'compare'

export type HourlyMetric =
  | 'quota'
  | 'tokens'
  | 'inputTokens'
  | 'outputTokens'
  | 'count'

export interface CumulativeConsumptionPoint {
  hour: string
  hourIndex: number
  series: string
  kind: CumulativeDayKind
  value: number
  hourly: number
}

export function getHourlyMetricValue(
  row: HourlyQuotaPoint,
  metric: HourlyMetric
): number {
  switch (metric) {
    case 'quota':
      return row.quota
    case 'tokens':
      return row.token_used ?? 0
    case 'inputTokens':
      return row.prompt_tokens ?? 0
    case 'outputTokens':
      return row.completion_tokens ?? 0
    case 'count':
      return row.count ?? 0
  }
}

export interface CumulativeConsumptionLabels {
  today: string
  yesterday: string
  lastWeek: string
}

export function formatCumulativeDayLabel(date: Date): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

export function getCumulativeCompareBounds(now: Date): {
  min: Date
  max: Date
} {
  const today = getStartOfDay(now)
  const min = new Date(today)
  min.setDate(min.getDate() - CUMULATIVE_COMPARE_LOOKBACK_DAYS)
  const max = new Date(today)
  max.setDate(max.getDate() - 2)
  return { min, max }
}

export function isSelectableCompareDay(date: Date, now: Date): boolean {
  const day = getStartOfDay(date).getTime()
  const bounds = getCumulativeCompareBounds(now)
  return day >= bounds.min.getTime() && day <= bounds.max.getTime()
}

export function getCumulativeQueryRange(now: Date): {
  start_timestamp: number
  end_timestamp: number
} {
  const start = getCumulativeCompareBounds(now).min
  const end = getEndOfDay(now)
  return {
    start_timestamp: Math.floor(start.getTime() / 1000),
    end_timestamp: Math.floor(end.getTime() / 1000),
  }
}

export function isSelectableDailyTokenDay(date: Date, now: Date): boolean {
  const day = getStartOfDay(date).getTime()
  const today = getStartOfDay(now).getTime()
  const min = new Date(today)
  min.setDate(min.getDate() - DAILY_TOKEN_LOOKBACK_DAYS)
  return day >= min.getTime() && day <= today
}

export function defaultDailyTokenPeriod(now: Date): { start: Date; end: Date } {
  const end = getStartOfDay(now)
  return { start: shiftLocalDays(end, -6), end }
}

export function dailyTokenSpan(
  start: Date,
  end: Date
): { start_timestamp: number; end_timestamp: number } {
  const from = getStartOfDay(start)
  const to = getStartOfDay(end)
  const first = from.getTime() <= to.getTime() ? from : to
  const last = from.getTime() <= to.getTime() ? to : from
  return {
    start_timestamp: Math.floor(first.getTime() / 1000),
    end_timestamp: Math.floor(getEndOfDay(last).getTime() / 1000),
  }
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
  rows: HourlyQuotaPoint[],
  metric: HourlyMetric,
  day: Date,
  capAt?: Date
): number[] {
  const buckets = Array.from({ length: HOURS_IN_DAY }, () => 0)
  const dayKey = localDayKey(day)
  for (const row of rows) {
    if (!Number.isFinite(row.created_at)) continue
    const instant = new Date(row.created_at * 1000)
    if (localDayKey(instant) !== dayKey) continue
    if (capAt && instant.getTime() > capAt.getTime()) continue
    const value = getHourlyMetricValue(row, metric)
    buckets[instant.getHours()] += Number.isFinite(value) ? value : 0
  }
  return buckets
}

function toCumulativeSeries(
  buckets: number[],
  lastHour: number,
  series: string,
  kind: CumulativeDayKind
): CumulativeConsumptionPoint[] {
  const end = Math.min(HOURS_IN_DAY - 1, Math.max(0, lastHour))
  const points: CumulativeConsumptionPoint[] = []
  let cumulative = 0
  for (let hour = 0; hour <= end; hour += 1) {
    const hourly = buckets[hour] ?? 0
    cumulative += hourly
    points.push({
      hour: formatHourLabel(hour),
      hourIndex: hour,
      series,
      kind,
      value: cumulative,
      hourly,
    })
  }
  return points
}

export function buildCumulativeConsumptionSeries(input: {
  points: HourlyQuotaPoint[]
  metric: HourlyMetric
  now: Date
  compareDate?: Date | null
  labels: CumulativeConsumptionLabels
}): CumulativeConsumptionPoint[] {
  const today = accumulateDay(input.points, input.metric, input.now, input.now)
  const yesterday = accumulateDay(
    input.points,
    input.metric,
    shiftLocalDays(input.now, -1)
  )
  const series = [
    ...toCumulativeSeries(
      today,
      input.now.getHours(),
      input.labels.today,
      'today'
    ),
    ...toCumulativeSeries(
      yesterday,
      HOURS_IN_DAY - 1,
      input.labels.yesterday,
      'yesterday'
    ),
    ...toCumulativeSeries(
      accumulateDay(input.points, input.metric, shiftLocalDays(input.now, -7)),
      HOURS_IN_DAY - 1,
      input.labels.lastWeek,
      'lastWeek'
    ),
  ]

  if (
    input.compareDate &&
    isSelectableCompareDay(input.compareDate, input.now) &&
    localDayKey(input.compareDate) !==
      localDayKey(shiftLocalDays(input.now, -7))
  ) {
    const compareDay = getStartOfDay(input.compareDate)
    series.push(
      ...toCumulativeSeries(
        accumulateDay(input.points, input.metric, compareDay),
        HOURS_IN_DAY - 1,
        formatCumulativeDayLabel(compareDay),
        'compare'
      )
    )
  }

  return series
}

export interface DailyTokenPoint {
  hour: string
  hourIndex: number
  series: string
  value: number
}

// buildDailyTokenSeries is one point per local day. Days with no usage stay at zero
// so the line shows the whole selected period. The loop stops at a year so a bad
// range cannot hang the page.
export function buildDailyTokenSeries(input: {
  points: HourlyQuotaPoint[]
  metric: HourlyMetric
  start: Date
  end: Date
  series: string
}): DailyTokenPoint[] {
  const totals = new Map<string, number>()
  for (const row of input.points) {
    if (!Number.isFinite(row.created_at)) continue
    const value = getHourlyMetricValue(row, input.metric)
    const key = localDayKey(new Date(row.created_at * 1000))
    totals.set(key, (totals.get(key) ?? 0) + (Number.isFinite(value) ? value : 0))
  }

  const from = getStartOfDay(input.start)
  const to = getStartOfDay(input.end)
  const cursor = from.getTime() <= to.getTime() ? new Date(from) : new Date(to)
  const lastTime = Math.max(from.getTime(), to.getTime())
  const points: DailyTokenPoint[] = []
  while (cursor.getTime() <= lastTime && points.length < 370) {
    points.push({
      hour: formatCumulativeDayLabel(cursor),
      hourIndex: points.length,
      series: input.series,
      value: totals.get(localDayKey(cursor)) ?? 0,
    })
    cursor.setDate(cursor.getDate() + 1)
  }
  return points
}

export interface DailyUnitCostPoint {
  hour: string
  hourIndex: number
  series: string
  // Null when that day has no tokens, so the line breaks instead of plotting a fake zero.
  value: number | null
}

function eachConsumptionDay(start: Date, end: Date): Date[] {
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

function dayQuotaTotals(
  points: HourlyQuotaPoint[],
  day: Date,
  capAt?: Date
): { quota: number; tokens: number } {
  const sameDay = Boolean(capAt && localDayKey(capAt) === localDayKey(day))
  const buckets = accumulateQuotaAndTokens(
    points,
    day,
    sameDay ? capAt : undefined
  )
  const end = sameDay && capAt ? capAt.getHours() : HOURS_IN_DAY - 1
  let quota = 0
  let tokens = 0
  for (let hour = 0; hour <= end; hour += 1) {
    quota += buckets.quota[hour] ?? 0
    tokens += buckets.tokens[hour] ?? 0
  }
  return { quota, tokens }
}

// buildDailyUnitCostSeries is one point per local day. Each value is that day's
// quota divided by that day's tokens. A day with no tokens is blank.
export function buildDailyUnitCostSeries(input: {
  points: HourlyQuotaPoint[]
  start: Date
  end: Date
  now?: Date
  series: string
}): DailyUnitCostPoint[] {
  return eachConsumptionDay(input.start, input.end).map((day, index) => {
    const totals = dayQuotaTotals(input.points, day, input.now)
    return {
      hour: formatCumulativeDayLabel(day),
      hourIndex: index,
      series: input.series,
      value: quotaPerHundredMillionTokens(totals.quota, totals.tokens),
    }
  })
}

// summarizeDailyUnitCost is the selected period's price: total quota divided by
// total tokens, not the average of the daily prices.
export function summarizeDailyUnitCost(
  points: HourlyQuotaPoint[],
  start: Date,
  end: Date,
  now?: Date
): number | null {
  let quota = 0
  let tokens = 0
  for (const day of eachConsumptionDay(start, end)) {
    const totals = dayQuotaTotals(points, day, now)
    quota += totals.quota
    tokens += totals.tokens
  }
  return quotaPerHundredMillionTokens(quota, tokens)
}

interface ChartTooltipDatum {
  hour: string
  series: string
  value: number | null
  hourly?: number
}

export function buildCumulativeConsumptionSpec(input: {
  points: Array<ChartTooltipDatum & { kind?: CumulativeDayKind }>
  resolvedTheme: string
  formatValue: (value: number) => string
  formatPoint: (point: ChartTooltipDatum) => string
}) {
  const seriesOrder: string[] = []
  let maxValue = 0
  for (const point of input.points) {
    if (!seriesOrder.includes(point.series)) seriesOrder.push(point.series)
    if (typeof point.value === 'number' && point.value > maxValue) {
      maxValue = point.value
    }
  }
  const palette = getDashboardChartColors(Math.max(seriesOrder.length, 1))
  const textColor =
    input.resolvedTheme === 'dark'
      ? 'rgba(255, 255, 255, 0.68)'
      : 'rgba(15, 23, 42, 0.58)'
  const gridColor =
    input.resolvedTheme === 'dark'
      ? 'rgba(255, 255, 255, 0.12)'
      : 'rgba(15, 23, 42, 0.12)'

  return {
    type: 'line' as const,
    invalidType: 'break' as const,
    data: [{ id: 'cumulative-consumption', values: input.points }],
    xField: 'hour',
    yField: 'value',
    seriesField: 'series',
    color: palette.slice(0, Math.max(seriesOrder.length, 1)),
    legends: { visible: true, orient: 'bottom' as const },
    line: {
      style: { lineWidth: 2, curveType: 'monotone' as const },
    },
    point: {
      visible: true,
      style: { size: 3 },
    },
    tooltip: {
      dimension: {
        content: [
          {
            key: (datum: ChartTooltipDatum) => datum.series,
            value: (datum: ChartTooltipDatum) => input.formatPoint(datum),
          },
        ],
      },
      mark: {
        content: [
          {
            key: (datum: ChartTooltipDatum) => datum.series,
            value: (datum: ChartTooltipDatum) => input.formatPoint(datum),
          },
        ],
      },
    },
    axes: [
      {
        orient: 'bottom' as const,
        label: {
          style: { fill: textColor, fontSize: 10 },
          autoLimit: true,
        },
        tick: { visible: false },
      },
      {
        orient: 'left' as const,
        min: 0,
        ...(maxValue === 0 ? { max: 1 } : {}),
        label: {
          formatMethod: (value: number | string) => {
            const numeric = Number(value)
            if (!Number.isFinite(numeric)) return String(value)
            return input.formatValue(numeric)
          },
          style: { fill: textColor, fontSize: 10 },
        },
        grid: {
          visible: true,
          style: { lineDash: [3, 3], stroke: gridColor },
        },
      },
    ],
    background: { fill: 'transparent' },
    animation: false,
  }
}

export interface HourlyUnitCostPoint {
  hour: string
  hourIndex: number
  series: string
  kind: CumulativeDayKind
  // Null when the hour has no tokens, so the line breaks instead of plotting a fake zero.
  value: number | null
}

export interface HourlyUnitCostAverage {
  series: string
  kind: CumulativeDayKind
  value: number | null
}

export function quotaPerHundredMillionTokens(
  quota: number,
  tokens: number
): number | null {
  if (!Number.isFinite(quota) || !Number.isFinite(tokens) || tokens <= 0) {
    return null
  }
  return (quota / tokens) * TOKENS_PER_HUNDRED_MILLION
}

function accumulateQuotaAndTokens(
  rows: HourlyQuotaPoint[],
  day: Date,
  capAt?: Date
): { quota: number[]; tokens: number[] } {
  const quota = Array.from({ length: HOURS_IN_DAY }, () => 0)
  const tokens = Array.from({ length: HOURS_IN_DAY }, () => 0)
  const dayKey = localDayKey(day)
  for (const row of rows) {
    if (!Number.isFinite(row.created_at)) continue
    const instant = new Date(row.created_at * 1000)
    if (localDayKey(instant) !== dayKey) continue
    if (capAt && instant.getTime() > capAt.getTime()) continue
    const hour = instant.getHours()
    quota[hour] += Number.isFinite(row.quota) ? row.quota : 0
    const used = row.token_used ?? 0
    tokens[hour] += Number.isFinite(used) ? used : 0
  }
  return { quota, tokens }
}

function toUnitCostSeries(
  buckets: { quota: number[]; tokens: number[] },
  lastHour: number,
  series: string,
  kind: CumulativeDayKind
): { points: HourlyUnitCostPoint[]; average: HourlyUnitCostAverage } {
  const end = Math.min(HOURS_IN_DAY - 1, Math.max(0, lastHour))
  const points: HourlyUnitCostPoint[] = []
  let quotaTotal = 0
  let tokenTotal = 0
  for (let hour = 0; hour <= end; hour += 1) {
    const quota = buckets.quota[hour] ?? 0
    const tokens = buckets.tokens[hour] ?? 0
    quotaTotal += quota
    tokenTotal += tokens
    points.push({
      hour: formatHourLabel(hour),
      hourIndex: hour,
      series,
      kind,
      value: quotaPerHundredMillionTokens(quota, tokens),
    })
  }
  return {
    points,
    average: {
      series,
      kind,
      value: quotaPerHundredMillionTokens(quotaTotal, tokenTotal),
    },
  }
}

export function buildHourlyUnitCostSeries(input: {
  points: HourlyQuotaPoint[]
  now: Date
  compareDate?: Date | null
  labels: CumulativeConsumptionLabels
}): { points: HourlyUnitCostPoint[]; averages: HourlyUnitCostAverage[] } {
  const days: Array<{
    buckets: { quota: number[]; tokens: number[] }
    lastHour: number
    series: string
    kind: CumulativeDayKind
  }> = [
    {
      buckets: accumulateQuotaAndTokens(input.points, input.now, input.now),
      lastHour: input.now.getHours(),
      series: input.labels.today,
      kind: 'today',
    },
    {
      buckets: accumulateQuotaAndTokens(
        input.points,
        shiftLocalDays(input.now, -1)
      ),
      lastHour: HOURS_IN_DAY - 1,
      series: input.labels.yesterday,
      kind: 'yesterday',
    },
    {
      buckets: accumulateQuotaAndTokens(
        input.points,
        shiftLocalDays(input.now, -7)
      ),
      lastHour: HOURS_IN_DAY - 1,
      series: input.labels.lastWeek,
      kind: 'lastWeek',
    },
  ]

  if (
    input.compareDate &&
    isSelectableCompareDay(input.compareDate, input.now) &&
    localDayKey(input.compareDate) !==
      localDayKey(shiftLocalDays(input.now, -7))
  ) {
    const compareDay = getStartOfDay(input.compareDate)
    days.push({
      buckets: accumulateQuotaAndTokens(input.points, compareDay),
      lastHour: HOURS_IN_DAY - 1,
      series: formatCumulativeDayLabel(compareDay),
      kind: 'compare',
    })
  }

  const points: HourlyUnitCostPoint[] = []
  const averages: HourlyUnitCostAverage[] = []
  for (const day of days) {
    const series = toUnitCostSeries(
      day.buckets,
      day.lastHour,
      day.series,
      day.kind
    )
    points.push(...series.points)
    averages.push(series.average)
  }
  return { points, averages }
}
