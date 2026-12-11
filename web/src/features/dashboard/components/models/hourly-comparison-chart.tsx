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
import { useQuery } from '@tanstack/react-query'
import { VChart } from '@visactor/react-vchart'
import {
  Coins,
  LineChart,
  Activity,
  BadgeDollarSign,
  X,
  type LucideIcon,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DatePicker, DateRangePicker } from '@/components/date-picker'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { IconBadge } from '@/components/ui/icon-badge'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getCumulativeQuota } from '@/features/dashboard/api'
import {
  buildCumulativeConsumptionSeries,
  buildCumulativeConsumptionSpec,
  buildDailyTokenSeries,
  buildDailyUnitCostSeries,
  buildHourlyUnitCostSeries,
  summarizeDailyUnitCost,
  DAILY_TOKEN_LOOKBACK_DAYS,
  dailyTokenSpan,
  defaultDailyTokenPeriod,
  formatCumulativeDayLabel,
  getCumulativeCompareBounds,
  getCumulativeQueryRange,
  isSelectableCompareDay,
  isSelectableDailyTokenDay,
  type HourlyMetric,
} from '@/features/dashboard/lib/cumulative-consumption'
import type { CumulativeModelRanks } from '@/features/dashboard/types'
import { formatCompactNumber, formatNumber, formatQuota } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { getStartOfDay } from '@/lib/time'
import { useChartTheme } from '@/lib/use-chart-theme'
import { VCHART_OPTION } from '@/lib/vchart'
import { useAuthStore } from '@/stores/auth-store'

export type HourlyComparisonKind = 'quota' | 'tokens' | 'calls' | 'unitCost'

interface HourlyComparisonConfig {
  titleKey: string
  descriptionKey: string
  errorKey: string
  icon: LucideIcon
  metrics: { value: HourlyMetric; labelKey: string }[]
  formatAxis: (value: number) => string
  formatValue: (value: number) => string
}

const HOURLY_COMPARISON_CONFIGS: Record<
  HourlyComparisonKind,
  HourlyComparisonConfig
> = {
  quota: {
    titleKey: 'Cumulative consumption',
    descriptionKey: 'Compare cumulative quota by time of day',
    errorKey: 'Failed to load cumulative consumption',
    icon: LineChart,
    metrics: [{ value: 'quota', labelKey: 'Cumulative consumption' }],
    formatAxis: (value) => formatQuota(value),
    formatValue: (value) => formatQuota(value),
  },
  tokens: {
    titleKey: 'Token usage',
    descriptionKey: 'Compare cumulative token usage by time of day',
    errorKey: 'Failed to load token usage',
    icon: Coins,
    metrics: [
      { value: 'tokens', labelKey: 'All tokens' },
      { value: 'inputTokens', labelKey: 'Input tokens' },
      { value: 'outputTokens', labelKey: 'Output tokens' },
    ],
    formatAxis: (value) => formatCompactNumber(value),
    formatValue: (value) => formatNumber(value),
  },
  calls: {
    titleKey: 'Call Trend',
    descriptionKey: 'Compare cumulative calls by time of day',
    errorKey: 'Failed to load call trend',
    icon: Activity,
    metrics: [{ value: 'count', labelKey: 'Call Trend' }],
    formatAxis: (value) => formatCompactNumber(value),
    formatValue: (value) => formatNumber(value),
  },
  unitCost: {
    titleKey: 'Cost per 100M tokens',
    descriptionKey:
      'Compare hourly cost per 100 million tokens, including each day average',
    errorKey: 'Failed to load token unit cost',
    icon: BadgeDollarSign,
    metrics: [],
    formatAxis: (value) => formatQuota(value),
    formatValue: (value) => formatQuota(value),
  },
}

// Same cutoff as the cache-hit model list: five models with a positive total.
// Unit cost follows token volume, because a model with no tokens has no per-token price.
function cumulativeModelRank(
  kind: HourlyComparisonKind
): keyof CumulativeModelRanks {
  if (kind === 'tokens' || kind === 'unitCost') return 'tokens'
  if (kind === 'calls') return 'count'
  return 'quota'
}

interface HourlyComparisonChartProps {
  kind: HourlyComparisonKind
  username?: string
  // Render only the controls and the chart so a parent card can supply the title.
  embedded?: boolean
}

export function HourlyComparisonChart(props: HourlyComparisonChartProps) {
  const { t } = useTranslation()
  const config = HOURLY_COMPARISON_CONFIGS[props.kind]
  const { resolvedTheme, themeReady } = useChartTheme()
  const userRole = useAuthStore((state) => state.auth.user?.role)
  const isAdmin = Boolean(userRole && userRole >= ROLE.ADMIN)
  const [selectedModel, setSelectedModel] = useState('')
  const [compareDate, setCompareDate] = useState<Date | undefined>(undefined)
  const [tokenView, setTokenView] = useState<'hourly' | 'daily'>('hourly')
  const [periodRange, setPeriodRange] = useState(() =>
    defaultDailyTokenPeriod(new Date())
  )
  const [metric, setMetric] = useState<HourlyMetric>(
    config.metrics[0]?.value ?? 'quota'
  )
  const showTokenDaily = props.kind === 'tokens' && tokenView === 'daily'
  const showUnitDaily = props.kind === 'unitCost' && tokenView === 'daily'
  const showDaily = showTokenDaily || showUnitDaily

  const username = isAdmin ? props.username?.trim() : undefined
  const range = getCumulativeQueryRange(new Date())
  const compareBounds = getCumulativeCompareBounds(new Date())
  const periodSpan = dailyTokenSpan(periodRange.start, periodRange.end)
  const dailyMax = getStartOfDay(new Date())
  const dailyMin = new Date(dailyMax)
  dailyMin.setDate(dailyMin.getDate() - DAILY_TOKEN_LOOKBACK_DAYS)

  const hourlyQuery = useQuery({
    queryKey: [
      'dashboard',
      'hourly-usage',
      isAdmin,
      username ?? '',
      selectedModel,
      range.start_timestamp,
      range.end_timestamp,
    ],
    queryFn: () =>
      getCumulativeQuota({
        start_timestamp: range.start_timestamp,
        end_timestamp: range.end_timestamp,
        ...(username ? { username } : {}),
        ...(selectedModel ? { model_name: selectedModel } : {}),
      }),
    enabled: isAdmin && !showDaily,
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })
  const dailyQuery = useQuery({
    queryKey: [
      'dashboard',
      'daily-token-usage',
      isAdmin,
      username ?? '',
      selectedModel,
      periodSpan.start_timestamp,
      periodSpan.end_timestamp,
    ],
    queryFn: () =>
      getCumulativeQuota({
        ...periodSpan,
        daily: true,
        ...(username ? { username } : {}),
        ...(selectedModel ? { model_name: selectedModel } : {}),
      }),
    enabled: isAdmin && showDaily,
    staleTime: 60 * 1000,
    refetchInterval: 60 * 1000,
    retry: false,
  })
  const query = showDaily ? dailyQuery : hourlyQuery

  const [rankedModels, setRankedModels] = useState<string[]>([])
  useEffect(() => {
    if (!query.isSuccess || !query.data) return
    const next = query.data.models[cumulativeModelRank(props.kind)]
    setRankedModels(next)
    if (selectedModel !== '' && !next.includes(selectedModel)) {
      setSelectedModel('')
    }
  }, [props.kind, query.data, query.isSuccess, selectedModel])
  const modelOptions = useMemo(
    () => [
      { value: '', label: t('All models') },
      ...rankedModels.map((name) => ({ value: name, label: name })),
    ],
    [rankedModels, t]
  )

  const fetchedAt = query.dataUpdatedAt
  const comparisonNow = useMemo(
    () => (fetchedAt > 0 ? new Date(fetchedAt) : new Date()),
    [fetchedAt]
  )
  const comparisonLabels = useMemo(
    () => ({
      today: t('Today'),
      yesterday: t('Yesterday'),
      lastWeek: t('Same day last week'),
    }),
    [t]
  )
  const isUnitCost = props.kind === 'unitCost'
  const unitCost = useMemo(() => {
    if (!isUnitCost || showUnitDaily || !query.isSuccess) return null
    return buildHourlyUnitCostSeries({
      points: query.data?.points ?? [],
      now: comparisonNow,
      compareDate,
      labels: comparisonLabels,
    })
  }, [
    compareDate,
    comparisonLabels,
    comparisonNow,
    isUnitCost,
    query.data?.points,
    query.isSuccess,
    showUnitDaily,
  ])
  const series = useMemo(() => {
    if (!query.isSuccess || isUnitCost || showDaily) return []
    return buildCumulativeConsumptionSeries({
      points: query.data?.points ?? [],
      metric,
      now: comparisonNow,
      compareDate,
      labels: comparisonLabels,
    })
  }, [
    compareDate,
    comparisonLabels,
    comparisonNow,
    isUnitCost,
    metric,
    query.data?.points,
    query.isSuccess,
    showDaily,
  ])

  const dailySeries = useMemo(() => {
    if (!showTokenDaily || !query.isSuccess) return []
    return buildDailyTokenSeries({
      points: query.data?.points ?? [],
      metric,
      start: periodRange.start,
      end: periodRange.end,
      series: selectedModel || t('All models'),
    })
  }, [
    metric,
    periodRange.end,
    periodRange.start,
    query.data?.points,
    query.isSuccess,
    selectedModel,
    showTokenDaily,
    t,
  ])
  const periodTotal = dailySeries.reduce((sum, point) => sum + point.value, 0)
  const unitCostDaily = useMemo(() => {
    if (!showUnitDaily || !query.isSuccess) return null
    const points = query.data?.points ?? []
    return {
      points: buildDailyUnitCostSeries({
        points,
        start: periodRange.start,
        end: periodRange.end,
        now: comparisonNow,
        series: selectedModel || t('All models'),
      }),
      period: summarizeDailyUnitCost(
        points,
        periodRange.start,
        periodRange.end,
        comparisonNow
      ),
    }
  }, [
    comparisonNow,
    periodRange.end,
    periodRange.start,
    query.data?.points,
    query.isSuccess,
    selectedModel,
    showUnitDaily,
    t,
  ])

  const todayTotal =
    [...series].reverse().find((point) => point.kind === 'today')?.value ?? 0
  const chartPoints = useMemo(() => {
    if (showUnitDaily) return unitCostDaily?.points ?? []
    if (showTokenDaily) return dailySeries
    if (isUnitCost) return unitCost?.points ?? []
    return series
  }, [
    dailySeries,
    isUnitCost,
    series,
    showTokenDaily,
    showUnitDaily,
    unitCost,
    unitCostDaily?.points,
  ])
  const unitDailyHasValue = (unitCostDaily?.points ?? []).some(
    (point) => point.value != null
  )

  const spec = useMemo(() => {
    if (!query.isSuccess) return null
    const built = buildCumulativeConsumptionSpec({
      points: chartPoints,
      resolvedTheme,
      formatValue: config.formatAxis,
      formatPoint: (point) => {
        if (point.value == null) return t('No data')
        if (isUnitCost || showDaily) return config.formatValue(point.value)
        return `${config.formatValue(point.value)} (${t('This hour')} ${config.formatValue(point.hourly ?? 0)})`
      },
    })
    if (!showUnitDaily) return built
    return {
      ...built,
      line: {
        ...built.line,
        style: { ...built.line.style, curveType: 'linear' as const },
      },
    }
  }, [
    chartPoints,
    config,
    isUnitCost,
    query.isSuccess,
    resolvedTheme,
    showDaily,
    showUnitDaily,
    t,
  ])

  const compareLabel = compareDate
    ? `${t('Compare another day')}: ${formatCumulativeDayLabel(compareDate)}`
    : t('Compare another day')

  let chartBody
  if (query.isLoading) {
    chartBody = <Skeleton className='h-full w-full' />
  } else if (query.isError) {
    chartBody = (
      <div className='text-muted-foreground flex h-full items-center justify-center px-4 text-center text-xs'>
        {t(config.errorKey)}
      </div>
    )
  } else if (showUnitDaily && query.isSuccess && !unitDailyHasValue) {
    chartBody = (
      <div className='text-muted-foreground flex h-full items-center justify-center px-4 text-center text-xs'>
        {t('No data')}
      </div>
    )
  } else if (themeReady && spec) {
    chartBody = (
      <VChart
        key={`${tokenView}-${metric}-${selectedModel}-${compareDate?.getTime() ?? 'none'}-${periodRange.start.getTime()}-${periodRange.end.getTime()}-${resolvedTheme}-${chartPoints.length}`}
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

  const todaySummary =
    !showDaily && !isUnitCost && query.isSuccess ? (
      <span className='text-muted-foreground text-xs'>
        {t('Today')} {config.formatValue(todayTotal)}
      </span>
    ) : null
  const periodSummary =
    showTokenDaily && query.isSuccess ? (
      <span className='text-muted-foreground text-xs'>
        {t('Period')} {config.formatValue(periodTotal)}
      </span>
    ) : null
  let unitPeriodText = t('No data')
  if (unitCostDaily?.period != null) {
    unitPeriodText = config.formatValue(unitCostDaily.period)
  }
  const unitPeriodSummary = showUnitDaily ? (
    <span className='text-muted-foreground text-xs'>
      {t('Period')}{' '}
      {query.isLoading ? (
        <Skeleton className='inline-block h-3 w-12 align-middle' />
      ) : (
        unitPeriodText
      )}
    </span>
  ) : null
  const averageSummary =
    isUnitCost && unitCost ? (
      <span className='text-muted-foreground text-xs'>
        {t('Average')}{' '}
        {unitCost.averages.map((item, index) => (
          <span key={item.kind}>
            {index > 0 ? ' · ' : ''}
            {item.series}{' '}
            {item.value == null ? t('No data') : config.formatValue(item.value)}
          </span>
        ))}
      </span>
    ) : null

  let chartDescription = t(config.descriptionKey)
  if (showTokenDaily) {
    chartDescription = t('Daily token usage over the selected period')
  } else if (showUnitDaily) {
    chartDescription = t('Cost per 100 million tokens, by day')
  }

  const titleId = `hourly-comparison-${props.kind}-title`
  const modelId = `hourly-comparison-${props.kind}-model`
  const Icon = config.icon

  if (!isAdmin) return null

  return (
    <section
      className={
        props.embedded ? undefined : 'overflow-hidden rounded-lg border'
      }
      aria-label={t(config.titleKey)}
    >
      <div className='flex w-full flex-col gap-2 border-b px-3 py-2 sm:gap-3 sm:px-5 sm:py-3 lg:flex-row lg:items-center lg:justify-between'>
        {props.embedded ? (
          <div className='flex flex-wrap items-baseline gap-x-2'>
            {periodSummary ??
              unitPeriodSummary ??
              averageSummary ??
              todaySummary}
          </div>
        ) : (
          <div className='flex min-w-0 items-center gap-2'>
            <IconBadge tone='chart-2' size='sm'>
              <Icon />
            </IconBadge>
            <div className='min-w-0'>
              <div className='flex flex-wrap items-baseline gap-x-2'>
                <div id={titleId} className='text-sm font-semibold'>
                  {t(config.titleKey)}
                </div>
                {periodSummary ??
                  unitPeriodSummary ??
                  averageSummary ??
                  todaySummary}
              </div>
              <div className='text-muted-foreground text-xs'>
                {chartDescription}
              </div>
            </div>
          </div>
        )}

        <div className='flex w-full flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center lg:w-auto'>
          {props.kind === 'tokens' || props.kind === 'unitCost' ? (
            <Tabs
              value={tokenView}
              onValueChange={(value) =>
                setTokenView(value as 'hourly' | 'daily')
              }
            >
              <TabsList>
                <TabsTrigger value='hourly'>{t('By hour')}</TabsTrigger>
                <TabsTrigger value='daily'>{t('By day')}</TabsTrigger>
              </TabsList>
            </Tabs>
          ) : null}
          {config.metrics.length > 1 ? (
            <Tabs
              value={metric}
              onValueChange={(value) => setMetric(value as HourlyMetric)}
            >
              <TabsList>
                {config.metrics.map((item) => (
                  <TabsTrigger key={item.value} value={item.value}>
                    {t(item.labelKey)}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          ) : null}
          <div className='min-w-0 flex-1 sm:w-[220px] sm:flex-none'>
            <Label htmlFor={modelId} className='sr-only'>
              {t('Model Name')}
            </Label>
            <Combobox
              id={modelId}
              options={modelOptions}
              value={selectedModel}
              onValueChange={(value) => setSelectedModel(value ?? '')}
              placeholder={t('Search models')}
              searchPlaceholder={t('Search models')}
              emptyText='No model found.'
              className='w-full'
            />
          </div>
          {showDaily ? (
            <DateRangePicker
              selected={{ from: periodRange.start, to: periodRange.end }}
              onSelect={(range) => {
                const now = new Date()
                if (!isSelectableDailyTokenDay(range.from, now)) return
                if (!isSelectableDailyTokenDay(range.to, now)) return
                setPeriodRange({ start: range.from, end: range.to })
              }}
              ariaLabel={t('Date Range')}
              disabled={(date) => !isSelectableDailyTokenDay(date, new Date())}
              defaultMonth={periodRange.end}
              startMonth={dailyMin}
              endMonth={dailyMax}
              className='h-8 w-full min-w-0 sm:w-[220px]'
            />
          ) : (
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
                ariaLabel={compareLabel}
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
          )}
        </div>
      </div>

      <div
        className='h-[300px] p-1.5 sm:h-96 sm:p-2'
        aria-busy={query.isLoading}
      >
        {chartBody}
      </div>
    </section>
  )
}
