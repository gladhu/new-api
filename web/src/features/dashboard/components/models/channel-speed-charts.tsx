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
import { useQuery } from '@tanstack/react-query'
import { VChart } from '@visactor/react-vchart'
import { Timer, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DatePicker, DateRangePicker } from '@/components/date-picker'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { IconBadge } from '@/components/ui/icon-badge'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  getChannelSpeed,
  getChannelSpeedModels,
} from '@/features/dashboard/api'
import {
  CACHE_HIT_DAY_LOOKBACK,
  cacheHitChannelLabels,
  cacheHitDayRange,
  cacheHitSpan,
  defaultCacheHitPeriod,
  isSelectableCacheHitDay,
} from '@/features/dashboard/lib/cache-hit-rate'
import {
  buildSpeedChannelSeries,
  buildSpeedComparisonSeries,
  buildSpeedDailySeries,
  formatFirstTokenLatency,
  formatOutputTokenLatency,
  hasSpeedValue,
  latencyAxisMax,
  summarizeSpeed,
  summarizeSpeedRange,
  type SpeedMetric,
  type SpeedSeriesPoint,
} from '@/features/dashboard/lib/channel-speed'
import {
  buildCumulativeConsumptionSpec,
  formatCumulativeDayLabel,
  getCumulativeCompareBounds,
  isSelectableCompareDay,
} from '@/features/dashboard/lib/cumulative-consumption'
import type { ChannelSpeedPoint } from '@/features/dashboard/types'
import { ROLE } from '@/lib/roles'
import { getStartOfDay } from '@/lib/time'
import { useChartTheme } from '@/lib/use-chart-theme'
import { VCHART_OPTION } from '@/lib/vchart'
import { useAuthStore } from '@/stores/auth-store'

type SpeedMode = 'channels' | 'all' | 'daily'

const SPEED_METRICS: Array<{
  id: SpeedMetric
  titleKey: string
  descriptionKey: string
  format: (value: number) => string
}> = [
  {
    id: 'ttft',
    titleKey: 'First token latency',
    descriptionKey: 'Time from the request start until the first output token',
    format: formatFirstTokenLatency,
  },
  {
    id: 'tpot',
    titleKey: 'Time per output token',
    descriptionKey: 'Average time for each output token after the first one',
    format: formatOutputTokenLatency,
  },
]

function shiftDays(day: Date, days: number): Date {
  const next = getStartOfDay(day)
  next.setDate(next.getDate() + days)
  return next
}

function useSpeedDay(input: {
  model: string
  day: Date
  enabled: boolean
  byChannel?: boolean
}) {
  const range = cacheHitDayRange(input.day)
  return useQuery({
    queryKey: [
      'dashboard',
      'channel-speed',
      input.model,
      range.start_timestamp,
      range.end_timestamp,
      input.byChannel ? 'channel' : 'all',
    ],
    queryFn: () =>
      getChannelSpeed({
        ...range,
        model_name: input.model,
        ...(input.byChannel ? { by_channel: true } : {}),
      }),
    enabled: input.enabled && input.model !== '',
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })
}

export function ChannelSpeedCharts() {
  const { t } = useTranslation()
  const { resolvedTheme, themeReady } = useChartTheme()
  const userRole = useAuthStore((state) => state.auth.user?.role)
  const isAdmin = Boolean(userRole && userRole >= ROLE.ADMIN)
  const [pickedModel, setPickedModel] = useState('')
  const [mode, setMode] = useState<SpeedMode>('channels')
  const [channelDay, setChannelDay] = useState(() => getStartOfDay(new Date()))
  const [compareDate, setCompareDate] = useState<Date | undefined>(undefined)
  const [periodRange, setPeriodRange] = useState(() =>
    defaultCacheHitPeriod(new Date())
  )

  const today = getStartOfDay(new Date())
  const periodSpan = cacheHitSpan(periodRange.start, periodRange.end)
  const modelRange = cacheHitDayRange(today)
  const modelsQuery = useQuery({
    queryKey: [
      'dashboard',
      'channel-speed-models',
      modelRange.start_timestamp,
      modelRange.end_timestamp,
    ],
    queryFn: () => getChannelSpeedModels(modelRange),
    enabled: isAdmin,
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })

  const models = useMemo(() => modelsQuery.data ?? [], [modelsQuery.data])
  const selectedModel = models.some((model) => model.model_name === pickedModel)
    ? pickedModel
    : (models[0]?.model_name ?? '')
  const modelOptions = models.map((model) => ({
    value: model.model_name,
    label: model.model_name,
  }))

  const queryEnabled = isAdmin && selectedModel !== ''
  const channelQuery = useSpeedDay({
    model: selectedModel,
    day: channelDay,
    enabled: queryEnabled && mode === 'channels',
    byChannel: true,
  })
  const todayQuery = useSpeedDay({
    model: selectedModel,
    day: today,
    enabled: queryEnabled && mode === 'all',
  })
  const yesterdayQuery = useSpeedDay({
    model: selectedModel,
    day: shiftDays(today, -1),
    enabled: queryEnabled && mode === 'all',
  })
  const lastWeekQuery = useSpeedDay({
    model: selectedModel,
    day: shiftDays(today, -7),
    enabled: queryEnabled && mode === 'all',
  })
  const compareQuery = useSpeedDay({
    model: selectedModel,
    day: compareDate ?? today,
    enabled: queryEnabled && mode === 'all' && compareDate != null,
  })
  const periodQuery = useQuery({
    queryKey: [
      'dashboard',
      'channel-speed',
      selectedModel,
      periodSpan.start_timestamp,
      periodSpan.end_timestamp,
      'period',
    ],
    queryFn: () =>
      getChannelSpeed({
        ...periodSpan,
        model_name: selectedModel,
        daily: true,
      }),
    enabled: queryEnabled && mode === 'daily',
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })

  let activeQueries = [todayQuery, yesterdayQuery, lastWeekQuery]
  if (mode === 'channels') {
    activeQueries = [channelQuery]
  } else if (mode === 'daily') {
    activeQueries = [periodQuery]
  } else if (compareDate) {
    activeQueries = [todayQuery, yesterdayQuery, lastWeekQuery, compareQuery]
  }
  const isLoading =
    modelsQuery.isLoading || activeQueries.some((query) => query.isLoading)
  const isError =
    modelsQuery.isError || activeQueries.some((query) => query.isError)

  const comparisonUpdatedAt =
    mode === 'channels' ? channelQuery.dataUpdatedAt : todayQuery.dataUpdatedAt
  const periodUpdatedAt = periodQuery.dataUpdatedAt
  const periodNow = useMemo(
    () => (periodUpdatedAt > 0 ? new Date(periodUpdatedAt) : new Date()),
    [periodUpdatedAt]
  )
  const comparisonNow = useMemo(
    () =>
      comparisonUpdatedAt > 0 ? new Date(comparisonUpdatedAt) : new Date(),
    [comparisonUpdatedAt]
  )
  const labels = useMemo(
    () => ({
      today: t('Today'),
      yesterday: t('Yesterday'),
      lastWeek: t('Same day last week'),
    }),
    [t]
  )
  const compareLabel = compareDate ? formatCumulativeDayLabel(compareDate) : ''

  const seriesByMetric = useMemo(() => {
    const build = (metric: SpeedMetric): SpeedSeriesPoint[] => {
      if (mode === 'daily') {
        if (!periodQuery.isSuccess) return []
        return buildSpeedDailySeries({
          metric,
          points: periodQuery.data?.points ?? [],
          start: periodRange.start,
          end: periodRange.end,
          now: periodNow,
          series: selectedModel,
        })
      }
      if (mode === 'channels') {
        if (!channelQuery.isSuccess) return []
        const channels = channelQuery.data?.channels ?? []
        const names = cacheHitChannelLabels(channels, (id) =>
          t('Deleted ({{id}})', { id })
        )
        const other = channelQuery.data?.other
        return buildSpeedChannelSeries({
          metric,
          day: channelDay,
          now: comparisonNow,
          allPoints: channelQuery.data?.points ?? [],
          allLabel: t('All channels'),
          channels: channels.map((channel, index) => ({
            label: names[index] ?? channel.channel_name,
            points: channel.points,
          })),
          other:
            other && other.points.length > 0
              ? { label: t('Other'), points: other.points }
              : null,
        })
      }
      if (
        !todayQuery.isSuccess ||
        !yesterdayQuery.isSuccess ||
        !lastWeekQuery.isSuccess
      ) {
        return []
      }
      return buildSpeedComparisonSeries({
        metric,
        now: comparisonNow,
        today: todayQuery.data?.points ?? [],
        yesterday: yesterdayQuery.data?.points ?? [],
        lastWeek: lastWeekQuery.data?.points ?? [],
        compareDate,
        compare: compareQuery.data?.points,
        labels,
        compareLabel,
      })
    }
    return {
      ttft: build('ttft'),
      tpot: build('tpot'),
    }
  }, [
    channelDay,
    channelQuery.data,
    channelQuery.isSuccess,
    compareDate,
    compareLabel,
    compareQuery.data?.points,
    comparisonNow,
    labels,
    lastWeekQuery.data?.points,
    lastWeekQuery.isSuccess,
    mode,
    periodNow,
    periodQuery.data?.points,
    periodQuery.isSuccess,
    periodRange.end,
    periodRange.start,
    selectedModel,
    t,
    todayQuery.data?.points,
    todayQuery.isSuccess,
    yesterdayQuery.data?.points,
    yesterdayQuery.isSuccess,
  ])

  const summaryDay = mode === 'channels' ? channelDay : comparisonNow
  const summaryPoints: ChannelSpeedPoint[] =
    mode === 'channels'
      ? (channelQuery.data?.points ?? [])
      : (todayQuery.data?.points ?? [])

  if (!isAdmin) return null

  const compareBounds = getCumulativeCompareBounds(new Date())
  const channelMin = shiftDays(today, -CACHE_HIT_DAY_LOOKBACK)
  let notice: string | null = null
  if (isError) notice = t('Failed to load output speed')
  else if (!isLoading && models.length === 0) notice = t('No usage yet today')

  return (
    <section
      className='overflow-hidden rounded-lg border'
      aria-label={t('Output speed')}
    >
      <div className='flex w-full flex-col gap-2 border-b px-3 py-2 sm:gap-3 sm:px-5 sm:py-3 lg:flex-row lg:items-center lg:justify-between'>
        <div className='flex min-w-0 items-center gap-2'>
          <IconBadge tone='chart-2' size='sm'>
            <Timer />
          </IconBadge>
          <div className='text-sm font-semibold'>{t('Output speed')}</div>
        </div>
        <div className='flex w-full flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center lg:w-auto'>
          <Tabs
            value={mode}
            onValueChange={(value) => setMode(value as SpeedMode)}
          >
            <TabsList>
              <TabsTrigger value='channels'>{t('By channel')}</TabsTrigger>
              <TabsTrigger value='all'>{t('All channels')}</TabsTrigger>
              <TabsTrigger value='daily'>{t('By day')}</TabsTrigger>
            </TabsList>
          </Tabs>
          <div className='min-w-0 flex-1 sm:w-[220px] sm:flex-none'>
            <Label htmlFor='channel-speed-model' className='sr-only'>
              {t('Model Name')}
            </Label>
            <Combobox
              id='channel-speed-model'
              options={modelOptions}
              value={selectedModel}
              onValueChange={(value) => setPickedModel(value ?? '')}
              placeholder={t('Search models')}
              searchPlaceholder={t('Search models')}
              emptyText={t('No model found.')}
              className='w-full'
            />
          </div>
          {mode === 'channels' ? (
            <DatePicker
              selected={channelDay}
              onSelect={(date) => {
                if (!date || !isSelectableCacheHitDay(date, new Date())) return
                setChannelDay(getStartOfDay(date))
              }}
              placeholder={t('Select a day')}
              ariaLabel={t('Select a day')}
              disabled={(date) => !isSelectableCacheHitDay(date, new Date())}
              defaultMonth={channelDay}
              startMonth={channelMin}
              endMonth={today}
              className='h-8 w-full min-w-0 sm:w-[180px]'
            />
          ) : null}
          {mode === 'all' ? (
            <div className='flex min-w-0 items-center gap-1 sm:w-[220px]'>
              <DatePicker
                selected={compareDate}
                onSelect={(date) => {
                  if (!date) {
                    setCompareDate(undefined)
                    return
                  }
                  if (!isSelectableCompareDay(date, new Date())) return
                  setCompareDate(getStartOfDay(date))
                }}
                placeholder={t('Compare another day')}
                ariaLabel={
                  compareDate
                    ? `${t('Compare another day')}: ${compareLabel}`
                    : t('Compare another day')
                }
                disabled={(date) => !isSelectableCompareDay(date, new Date())}
                defaultMonth={compareDate ?? compareBounds.max}
                startMonth={compareBounds.min}
                endMonth={compareBounds.max}
                className='h-8 w-full min-w-0'
              />
              {compareDate ? (
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='size-8 shrink-0'
                  aria-label={t('Clear comparison day')}
                  onClick={() => setCompareDate(undefined)}
                >
                  <X />
                </Button>
              ) : null}
            </div>
          ) : null}
          {mode === 'daily' ? (
            <DateRangePicker
              selected={{ from: periodRange.start, to: periodRange.end }}
              onSelect={(range) => {
                const now = new Date()
                if (!isSelectableCacheHitDay(range.from, now)) return
                if (!isSelectableCacheHitDay(range.to, now)) return
                setPeriodRange({ start: range.from, end: range.to })
              }}
              ariaLabel={t('Date Range')}
              disabled={(date) => !isSelectableCacheHitDay(date, new Date())}
              defaultMonth={periodRange.end}
              startMonth={channelMin}
              endMonth={today}
              className='h-8 w-full min-w-0 sm:w-[220px]'
            />
          ) : null}
        </div>
      </div>
      {notice ? (
        <div className='text-muted-foreground flex h-40 items-center justify-center px-4 text-center text-xs'>
          {notice}
        </div>
      ) : (
        SPEED_METRICS.map((metric) => {
          const points = seriesByMetric[metric.id]
          const summary =
            mode === 'daily'
              ? summarizeSpeedRange(
                  metric.id,
                  periodQuery.data?.points ?? [],
                  periodRange.start,
                  periodRange.end,
                  periodNow
                )
              : summarizeSpeed(
                  metric.id,
                  summaryPoints,
                  summaryDay,
                  comparisonNow
                )
          const summaryText =
            summary == null ? t('No data') : metric.format(summary)
          let description = t(metric.descriptionKey)
          if (mode === 'daily' && metric.id === 'ttft') {
            description = t(
              'Time from the request start until the first output token, by day'
            )
          } else if (mode === 'daily') {
            description = t(
              'Average time for each output token after the first one, by day'
            )
          }
          let chartBody
          if (isLoading) {
            chartBody = <Skeleton className='h-full w-full' />
          } else if (!hasSpeedValue(points)) {
            chartBody = (
              <div className='text-muted-foreground flex h-full items-center justify-center px-4 text-center text-xs'>
                {t('No data')}
              </div>
            )
          } else if (themeReady) {
            const built = buildCumulativeConsumptionSpec({
              points,
              resolvedTheme,
              formatValue: metric.format,
              formatPoint: (point) => {
                const row = point as SpeedSeriesPoint
                const rendered =
                  row.value == null ? t('No data') : metric.format(row.value)
                return `${rendered} · ${t('{{count}} calls', { count: row.requests ?? 0 })}`
              },
            })
            const yMax = latencyAxisMax(points.map((point) => point.value))
            chartBody = (
              <VChart
                key={`${metric.id}-${mode}-${selectedModel}-${channelDay.getTime()}-${compareDate?.getTime() ?? 'none'}-${periodRange.start.getTime()}-${periodRange.end.getTime()}-${resolvedTheme}`}
                spec={{
                  ...built,
                  axes:
                    yMax == null
                      ? built.axes
                      : built.axes.map((axis) =>
                          axis.orient === 'left'
                            ? { ...axis, max: yMax, nice: false }
                            : axis
                        ),
                  line: {
                    ...built.line,
                    style: {
                      ...built.line.style,
                      curveType: 'linear' as const,
                    },
                  },
                  theme: resolvedTheme === 'dark' ? 'dark' : 'light',
                  background: 'transparent',
                }}
                option={VCHART_OPTION}
              />
            )
          } else {
            chartBody = <Skeleton className='h-full w-full' />
          }
          return (
            <div key={metric.id} className='border-b last:border-b-0'>
              <div className='px-3 pt-3 sm:px-5'>
                <div className='flex flex-wrap items-baseline gap-x-2'>
                  <div className='text-sm font-semibold'>
                    {t(metric.titleKey)}
                  </div>
                  {mode === 'daily' ? (
                    <span className='text-muted-foreground text-xs'>
                      {t('Period')}{' '}
                      {periodQuery.isLoading ? (
                        <Skeleton className='inline-block h-3 w-12 align-middle' />
                      ) : (
                        summaryText
                      )}
                    </span>
                  ) : null}
                  {mode !== 'daily' && selectedModel !== '' && !isLoading ? (
                    <span className='text-muted-foreground text-xs'>
                      {mode === 'channels'
                        ? formatCumulativeDayLabel(channelDay)
                        : t('Today')}{' '}
                      {summaryText}
                    </span>
                  ) : null}
                </div>
                <div className='text-muted-foreground text-xs'>
                  {description}
                </div>
              </div>
              <div
                className='h-[300px] p-1.5 sm:h-80 sm:p-2'
                aria-busy={isLoading}
              >
                {chartBody}
              </div>
            </div>
          )
        })
      )}
    </section>
  )
}
