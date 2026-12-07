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
import { Percent, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DatePicker, DateRangePicker } from '@/components/date-picker'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { IconBadge } from '@/components/ui/icon-badge'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getCacheHitModels, getCacheHitRate } from '@/features/dashboard/api'
import {
  CACHE_HIT_DAY_LOOKBACK,
  buildCacheHitChannelSeries,
  buildCacheHitComparisonSeries,
  buildCacheHitDailySeries,
  cacheHitChannelLabels,
  cacheHitDayRange,
  cacheHitSpan,
  defaultCacheHitPeriod,
  formatCacheHitRate,
  hasCacheHitValue,
  isSelectableCacheHitDay,
  summarizeCacheHit,
  summarizeCacheHitRange,
} from '@/features/dashboard/lib/cache-hit-rate'
import {
  buildCumulativeConsumptionSpec,
  formatCumulativeDayLabel,
  getCumulativeCompareBounds,
  isSelectableCompareDay,
} from '@/features/dashboard/lib/cumulative-consumption'
import { ROLE } from '@/lib/roles'
import { getStartOfDay } from '@/lib/time'
import { useChartTheme } from '@/lib/use-chart-theme'
import { VCHART_OPTION } from '@/lib/vchart'
import { useAuthStore } from '@/stores/auth-store'

type CacheHitMode = 'channels' | 'all' | 'daily'

function shiftDays(day: Date, days: number): Date {
  const next = getStartOfDay(day)
  next.setDate(next.getDate() + days)
  return next
}

function useCacheHitDay(input: {
  model: string
  username?: string
  day: Date
  enabled: boolean
  byChannel?: boolean
}) {
  const range = cacheHitDayRange(input.day)
  return useQuery({
    queryKey: [
      'dashboard',
      'cache-hit',
      input.username ?? '',
      input.model,
      range.start_timestamp,
      range.end_timestamp,
      input.byChannel ? 'channel' : 'all',
    ],
    queryFn: () =>
      getCacheHitRate({
        ...range,
        model_name: input.model,
        ...(input.username ? { username: input.username } : {}),
        ...(input.byChannel ? { by_channel: true } : {}),
      }),
    enabled: input.enabled && input.model !== '',
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })
}

export function CacheHitRateChart(props: { username?: string }) {
  const { t } = useTranslation()
  const { resolvedTheme, themeReady } = useChartTheme()
  const userRole = useAuthStore((state) => state.auth.user?.role)
  const isAdmin = Boolean(userRole && userRole >= ROLE.ADMIN)
  const [pickedModel, setPickedModel] = useState('')
  const [mode, setMode] = useState<CacheHitMode>('channels')
  const [channelDay, setChannelDay] = useState(() => getStartOfDay(new Date()))
  const [compareDate, setCompareDate] = useState<Date | undefined>(undefined)
  const [periodRange, setPeriodRange] = useState(() => defaultCacheHitPeriod(new Date()))

  const today = getStartOfDay(new Date())
  const username = isAdmin ? props.username?.trim() : undefined
  const periodSpan = cacheHitSpan(periodRange.start, periodRange.end)
  const modelRange = cacheHitDayRange(today)
  const modelsQuery = useQuery({
    queryKey: [
      'dashboard',
      'cache-hit-models',
      username ?? '',
      modelRange.start_timestamp,
      modelRange.end_timestamp,
    ],
    queryFn: () =>
      getCacheHitModels({
        ...modelRange,
        ...(username ? { username } : {}),
      }),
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
  const channelQuery = useCacheHitDay({
    model: selectedModel,
    username,
    day: channelDay,
    enabled: queryEnabled && mode === 'channels',
    byChannel: true,
  })
  const todayQuery = useCacheHitDay({
    model: selectedModel,
    username,
    day: today,
    enabled: queryEnabled && mode === 'all',
  })
  const yesterdayQuery = useCacheHitDay({
    model: selectedModel,
    username,
    day: shiftDays(today, -1),
    enabled: queryEnabled && mode === 'all',
  })
  const lastWeekQuery = useCacheHitDay({
    model: selectedModel,
    username,
    day: shiftDays(today, -7),
    enabled: queryEnabled && mode === 'all',
  })
  const compareQuery = useCacheHitDay({
    model: selectedModel,
    username,
    day: compareDate ?? today,
    enabled: queryEnabled && mode === 'all' && compareDate != null,
  })
  const periodQuery = useQuery({
    queryKey: [
      'dashboard',
      'cache-hit',
      username ?? '',
      selectedModel,
      periodSpan.start_timestamp,
      periodSpan.end_timestamp,
      'period',
    ],
    queryFn: () =>
      getCacheHitRate({
        ...periodSpan,
        model_name: selectedModel,
        ...(username ? { username } : {}),
        daily: true,
      }),
    enabled: queryEnabled && mode === 'daily',
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })

  let chartQueries = [todayQuery, yesterdayQuery, lastWeekQuery]
  if (mode === 'channels') {
    chartQueries = [channelQuery]
  } else if (mode === 'daily') {
    chartQueries = [periodQuery]
  } else if (compareDate) {
    chartQueries = [todayQuery, yesterdayQuery, lastWeekQuery, compareQuery]
  }
  const isLoading =
    modelsQuery.isLoading ||
    chartQueries.some((query) => query.isLoading)
  const isError = modelsQuery.isError || chartQueries.some((query) => query.isError)

  const comparisonUpdatedAt =
    mode === 'channels' ? channelQuery.dataUpdatedAt : todayQuery.dataUpdatedAt
  const comparisonNow = useMemo(
    () => (comparisonUpdatedAt > 0 ? new Date(comparisonUpdatedAt) : new Date()),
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
  const comparisonReady =
    todayQuery.isSuccess && yesterdayQuery.isSuccess && lastWeekQuery.isSuccess

  const comparison = useMemo(() => {
    if (mode !== 'all' || !comparisonReady) return null
    if (compareDate && !compareQuery.isSuccess) return null
    return buildCacheHitComparisonSeries({
      now: comparisonNow,
      today: todayQuery.data?.points ?? [],
      yesterday: yesterdayQuery.data?.points ?? [],
      lastWeek: lastWeekQuery.data?.points ?? [],
      compareDate,
      compare: compareQuery.data?.points,
      labels,
      compareLabel,
    })
  }, [
    compareDate,
    compareLabel,
    compareQuery.data?.points,
    compareQuery.isSuccess,
    comparisonNow,
    comparisonReady,
    labels,
    lastWeekQuery.data?.points,
    mode,
    todayQuery.data?.points,
    yesterdayQuery.data?.points,
  ])

  const periodUpdatedAt = periodQuery.dataUpdatedAt
  const periodNow = useMemo(
    () => (periodUpdatedAt > 0 ? new Date(periodUpdatedAt) : new Date()),
    [periodUpdatedAt]
  )

  const chartPoints = useMemo(() => {
    if (mode === 'daily') {
      if (!periodQuery.isSuccess) return []
      return buildCacheHitDailySeries({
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
      const names = cacheHitChannelLabels(channels, (id) => t('Deleted ({{id}})', { id }))
      return buildCacheHitChannelSeries({
        day: channelDay,
        now: comparisonNow,
        allPoints: channelQuery.data?.points ?? [],
        allLabel: t('All channels'),
        channels: channels.map((channel, index) => ({
          label: names[index] ?? channel.channel_name,
          points: channel.points,
        })),
      })
    }
    return comparison?.points ?? []
  }, [
    channelDay,
    channelQuery.data,
    channelQuery.isSuccess,
    comparison,
    comparisonNow,
    mode,
    periodNow,
    periodQuery.data?.points,
    periodQuery.isSuccess,
    periodRange.end,
    periodRange.start,
    selectedModel,
    t,
  ])

  const channelSummary = summarizeCacheHit(
    channelQuery.data?.points ?? [],
    channelDay,
    comparisonNow
  )
  const channelSummaryText =
    channelSummary == null ? t('No data') : formatCacheHitRate(channelSummary)
  const periodRate = summarizeCacheHitRange(
    periodQuery.data?.points ?? [],
    periodRange.start,
    periodRange.end,
    periodNow
  )
  const periodText = periodRate == null ? t('No data') : formatCacheHitRate(periodRate)

  const spec = useMemo(() => {
    if (!hasCacheHitValue(chartPoints)) return null
    const built = buildCumulativeConsumptionSpec({
      points: chartPoints,
      resolvedTheme,
      formatValue: (value) => formatCacheHitRate(value, 1),
      formatPoint: (point) =>
        point.value == null ? t('No data') : formatCacheHitRate(point.value),
    })
    return {
      ...built,
      line: {
        ...built.line,
        style: { ...built.line.style, curveType: 'linear' as const },
      },
    }
  }, [chartPoints, resolvedTheme, t])

  if (!isAdmin) return null

  const channelMin = shiftDays(today, -CACHE_HIT_DAY_LOOKBACK)
  const compareBounds = getCumulativeCompareBounds(new Date())
  let chartBody
  if (isLoading) {
    chartBody = <Skeleton className='h-full w-full' />
  } else if (isError) {
    chartBody = (
      <div className='text-muted-foreground flex h-full items-center justify-center px-4 text-center text-xs'>
        {t('Failed to load cache hit rate')}
      </div>
    )
  } else if (models.length === 0) {
    chartBody = (
      <div className='text-muted-foreground flex h-full items-center justify-center px-4 text-center text-xs'>
        {t('No usage yet today')}
      </div>
    )
  } else if (!hasCacheHitValue(chartPoints)) {
    chartBody = (
      <div className='text-muted-foreground flex h-full items-center justify-center px-4 text-center text-xs'>
        {t('No data')}
      </div>
    )
  } else if (themeReady && spec) {
    chartBody = (
      <VChart
        key={`${mode}-${selectedModel}-${channelDay.getTime()}-${compareDate?.getTime() ?? 'none'}-${periodRange.start.getTime()}-${periodRange.end.getTime()}-${resolvedTheme}`}
        spec={{
          ...spec,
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
    <section className='overflow-hidden rounded-lg border' aria-label={t('Cache hit rate')}>
      <div className='flex w-full flex-col gap-2 border-b px-3 py-2 sm:gap-3 sm:px-5 sm:py-3 lg:flex-row lg:items-center lg:justify-between'>
        <div className='flex min-w-0 items-center gap-2'>
          <IconBadge tone='chart-2' size='sm'>
            <Percent />
          </IconBadge>
          <div className='min-w-0'>
            <div className='flex flex-wrap items-baseline gap-x-2'>
              <div className='text-sm font-semibold'>{t('Cache hit rate')}</div>
              {mode === 'channels' && selectedModel !== '' && !isLoading ? (
                <span className='text-muted-foreground text-xs'>
                  {formatCumulativeDayLabel(channelDay)} {channelSummaryText}
                </span>
              ) : null}
              {mode === 'all' && comparison ? (
                <span className='text-muted-foreground text-xs'>
                  {comparison.totals.map((item, index) => (
                    <span key={item.series}>
                      {index > 0 ? ' · ' : ''}
                      {item.series}{' '}
                      {item.value == null ? t('No data') : formatCacheHitRate(item.value)}
                    </span>
                  ))}
                </span>
              ) : null}
            </div>
            <div className='text-muted-foreground text-xs'>
              {mode === 'daily'
                ? t('Cache read tokens divided by prompt tokens, by day')
                : t('Cache read tokens divided by prompt tokens, by hour')}
            </div>
          </div>
        </div>
        <div className='flex w-full flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center lg:w-auto'>
          <Tabs value={mode} onValueChange={(value) => setMode(value as CacheHitMode)}>
            <TabsList>
              <TabsTrigger value='channels'>{t('By channel')}</TabsTrigger>
              <TabsTrigger value='all'>{t('All channels')}</TabsTrigger>
              <TabsTrigger value='daily'>{t('By day')}</TabsTrigger>
            </TabsList>
          </Tabs>
          <div className='min-w-0 flex-1 sm:w-[220px] sm:flex-none'>
            <Label htmlFor='cache-hit-model' className='sr-only'>
              {t('Model Name')}
            </Label>
            <Combobox
              id='cache-hit-model'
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
            <div className='flex min-w-0 items-center gap-2'>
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
              <span className='text-muted-foreground shrink-0 text-xs'>
                {t('Period')}{' '}
                {periodQuery.isLoading ? (
                  <Skeleton className='inline-block h-3 w-12 align-middle' />
                ) : (
                  periodText
                )}
              </span>
            </div>
          ) : null}
        </div>
      </div>
      <div className='h-[300px] p-1.5 sm:h-96 sm:p-2' aria-busy={isLoading}>
        {chartBody}
      </div>
    </section>
  )
}
