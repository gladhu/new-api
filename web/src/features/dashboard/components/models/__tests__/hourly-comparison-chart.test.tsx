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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { formatCumulativeDayLabel } from '@/features/dashboard/lib/cumulative-consumption'
import { useAuthStore } from '@/stores/auth-store'

import {
  HourlyComparisonChart,
  type HourlyComparisonKind,
} from '../hourly-comparison-chart'

const { getCumulativeQuota } = vi.hoisted(() => ({
  getCumulativeQuota: vi.fn(),
}))

vi.mock('@/features/dashboard/api', () => ({
  getCumulativeQuota: (...args: unknown[]) => getCumulativeQuota(...args),
}))

const chartSpecs: Array<{
  data?: Array<{
    values?: Array<{ hour?: string; series?: string; value?: number | null }>
  }>
  line?: { style?: { curveType?: string } }
}> = []

vi.mock('@visactor/react-vchart', () => ({
  VChart: (props: {
    spec?: {
      data?: Array<{
        values?: Array<{ hour?: string; series?: string; value?: number | null }>
      }>
      line?: { style?: { curveType?: string } }
    }
  }) => {
    chartSpecs.push(props.spec ?? {})
    return null
  },
}))

vi.mock('@/lib/use-chart-theme', () => ({
  useChartTheme: () => ({ resolvedTheme: 'light', themeReady: true }),
}))

function signInAsAdmin() {
  useAuthStore.getState().auth.setUser({
    id: 1,
    username: 'root',
    role: 10,
  })
}

function rankedModels(partial: {
  quota?: string[]
  tokens?: string[]
  count?: string[]
}) {
  return {
    quota: partial.quota ?? [],
    tokens: partial.tokens ?? [],
    count: partial.count ?? [],
  }
}

function renderChart(username?: string, kind: HourlyComparisonKind = 'quota') {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <HourlyComparisonChart kind={kind} username={username} />
    </QueryClientProvider>
  )
}

describe('hourly comparison chart controls', () => {
  afterEach(() => {
    chartSpecs.length = 0
    getCumulativeQuota.mockReset()
    useAuthStore.getState().auth.setUser(null)
  })

  test('does not request comparison data for a regular user', () => {
    useAuthStore.getState().auth.setUser({
      id: 2,
      username: 'alice',
      role: 1,
    })

    renderChart('alice')

    expect(
      screen.queryByRole('region', { name: 'Cumulative consumption' })
    ).not.toBeInTheDocument()
    expect(getCumulativeQuota).not.toHaveBeenCalled()
  })

  test('defaults to all models and can switch to one model', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({ quota: ['gpt-4o', 'claude'] }),
      points: [],
    })

    renderChart()

    expect(
      screen.getByRole('region', { name: 'Cumulative consumption' })
    ).toBeVisible()
    await waitFor(() => expect(getCumulativeQuota).toHaveBeenCalled())
    expect(getCumulativeQuota.mock.calls[0]?.[0]).not.toHaveProperty(
      'model_name'
    )
    expect(getCumulativeQuota.mock.calls[0]).toHaveLength(1)
    expect(screen.getByRole('combobox')).toHaveValue('All models')

    await user.click(screen.getByRole('combobox'))
    await user.click(await screen.findByRole('option', { name: 'gpt-4o' }))

    await waitFor(() => {
      expect(getCumulativeQuota).toHaveBeenCalledWith(
        expect.objectContaining({ model_name: 'gpt-4o' })
      )
    })
    expect(screen.getByRole('combobox')).toHaveValue('gpt-4o')
  })

  test('sends the dashboard username only for an admin', async () => {
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({}),
      points: [],
    })
    signInAsAdmin()

    renderChart('  alice  ')

    await waitFor(() => expect(getCumulativeQuota).toHaveBeenCalled())
    expect(getCumulativeQuota).toHaveBeenCalledWith(
      expect.objectContaining({ username: 'alice' })
    )
    expect(
      screen.getByRole('button', { name: 'Compare another day' })
    ).toBeVisible()
  })

  test('shows the load error instead of an empty curve', async () => {
    signInAsAdmin()
    getCumulativeQuota.mockRejectedValue(new Error('down'))

    renderChart()

    expect(
      await screen.findByText('Failed to load cumulative consumption')
    ).toBeVisible()
    expect(getCumulativeQuota.mock.calls[0]?.[0]).not.toHaveProperty('username')
  })

  test('lets you compare a day in the past month and clear it', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({}),
      points: [],
    })
    renderChart()

    await user.click(
      screen.getByRole('button', { name: 'Compare another day' })
    )

    const now = new Date()
    const yesterday = new Date(now)
    yesterday.setDate(now.getDate() - 1)
    const earlier = new Date(now)
    earlier.setDate(now.getDate() - 2)

    const dayCell = (date: Date) =>
      document.querySelector<HTMLElement>(
        `[data-day="${formatCumulativeDayLabel(date)}"]`
      )

    const yesterdayCell = dayCell(yesterday)
    if (yesterdayCell) {
      expect(yesterdayCell).toHaveAttribute('data-disabled', 'true')
    }
    const earlierCell = dayCell(earlier)
    expect(earlierCell).not.toHaveAttribute('data-disabled', 'true')
    const earlierButton = earlierCell?.querySelector('button')
    if (!earlierButton) throw new Error('missing comparison day')

    await user.click(earlierButton)

    expect(
      screen.getByRole('button', {
        name: `Compare another day: ${formatCumulativeDayLabel(earlier)}`,
      })
    ).toBeVisible()

    await user.click(
      screen.getByRole('button', { name: 'Clear comparison day' })
    )
    expect(
      screen.getByRole('button', { name: 'Compare another day' })
    ).toBeVisible()
  })

  test('lets the token chart switch between all, input and output tokens without refetching', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({ tokens: ['gpt-4o'] }),
      points: [],
    })

    renderChart(undefined, 'tokens')

    expect(screen.getByRole('region', { name: 'Token usage' })).toBeVisible()
    await waitFor(() => expect(getCumulativeQuota).toHaveBeenCalledTimes(1))
    expect(screen.getByRole('tab', { name: 'All tokens' })).toHaveAttribute(
      'aria-selected',
      'true'
    )

    await user.click(screen.getByRole('tab', { name: 'Output tokens' }))

    expect(screen.getByRole('tab', { name: 'Output tokens' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(getCumulativeQuota).toHaveBeenCalledTimes(1)
  })

  test('shows each day average for the token unit cost and no token tabs', async () => {
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({ tokens: ['gpt-4o'] }),
      points: [
        {
          created_at: Math.floor(Date.now() / 1000),
          quota: 500_000,
          token_used: 1_000_000,
        },
      ],
    })

    renderChart(undefined, 'unitCost')

    expect(
      screen.getByRole('region', { name: 'Cost per 100M tokens' })
    ).toBeVisible()
    expect(screen.getByRole('tab', { name: 'By hour' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(screen.queryByRole('tab', { name: 'All tokens' })).not.toBeInTheDocument()
    expect(await screen.findByText(/Average/)).toBeVisible()
    expect(screen.getByText(/Today/)).toBeVisible()
    expect(screen.getByText(/Yesterday/)).toBeVisible()
    expect(screen.getByText(/Same day last week/)).toBeVisible()
  })

  test('the consumption chart lists models by quota and hides models with no quota', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({
        quota: ['gpt-4o', 'claude'],
        tokens: ['mini'],
        count: ['calls-only'],
      }),
      points: [],
    })

    renderChart(undefined, 'quota')

    await user.click(screen.getByRole('combobox'))
    expect(
      (await screen.findAllByRole('option')).map((option) => option.textContent)
    ).toEqual(['All models', 'gpt-4o', 'claude'])
  })

  test('the unit-cost chart lists models by token volume and hides models with no tokens', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({
        quota: ['gpt-4o'],
        tokens: ['mini'],
        count: [],
      }),
      points: [],
    })

    renderChart(undefined, 'unitCost')

    await user.click(screen.getByRole('combobox'))
    expect(
      (await screen.findAllByRole('option')).map((option) => option.textContent)
    ).toEqual(['All models', 'mini'])
  })

  test('the call chart lists models by call count and hides models with no calls', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({
        quota: ['gpt-4o'],
        tokens: [],
        count: ['calls-only'],
      }),
      points: [],
    })

    renderChart(undefined, 'calls')

    await user.click(screen.getByRole('combobox'))
    expect(
      (await screen.findAllByRole('option')).map((option) => option.textContent)
    ).toEqual(['All models', 'calls-only'])
  })

  test('shows the call trend error and no token tabs when the request fails', async () => {
    signInAsAdmin()
    getCumulativeQuota.mockRejectedValue(new Error('down'))

    renderChart(undefined, 'calls')

    expect(await screen.findByText('Failed to load call trend')).toBeVisible()
    expect(screen.queryByRole('tab')).not.toBeInTheDocument()
  })

  test('does not add a daily tab to the quota chart', () => {
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({}),
      points: [],
    })

    renderChart(undefined, 'quota')

    expect(screen.queryByRole('tab', { name: 'By day' })).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Compare another day' })
    ).toBeVisible()
  })

  test('shows daily token totals for a selected period and keeps the model list', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({ tokens: ['gpt-4o'] }),
      points: [],
    })

    renderChart(undefined, 'tokens')

    expect(screen.getByRole('tab', { name: 'By hour' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(
      screen.getByRole('button', { name: 'Compare another day' })
    ).toBeVisible()

    await user.click(screen.getByRole('tab', { name: 'By day' }))

    expect(screen.getByRole('tab', { name: 'By day' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(
      screen.queryByRole('button', { name: 'Compare another day' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Date Range' })).toBeVisible()
    expect(
      screen.getByText('Daily token usage over the selected period')
    ).toBeVisible()
    await waitFor(() => {
      expect(getCumulativeQuota).toHaveBeenCalledWith(
        expect.objectContaining({ daily: true })
      )
    })
    const dailyCall = getCumulativeQuota.mock.calls.find((call) => {
      const params = call[0] as { daily?: boolean }
      return params.daily === true
    })
    const params = dailyCall?.[0] as {
      daily?: boolean
      model_name?: string
      start_timestamp: number
      end_timestamp: number
    }
    expect(params).not.toHaveProperty('model_name')
    const span = params.end_timestamp - params.start_timestamp
    expect(span).toBeGreaterThan(6 * 24 * 60 * 60)
    expect(span).toBeLessThan(8 * 24 * 60 * 60)
    expect(screen.getByRole('combobox')).toHaveValue('All models')

    await user.click(screen.getByRole('combobox'))
    await user.click(await screen.findByRole('option', { name: 'gpt-4o' }))
    await waitFor(() => {
      expect(getCumulativeQuota).toHaveBeenCalledWith(
        expect.objectContaining({ daily: true, model_name: 'gpt-4o' })
      )
    })

    const dailyCalls = () =>
      getCumulativeQuota.mock.calls.filter((call) => {
        const next = call[0] as { daily?: boolean }
        return next.daily === true
      })
    const beforeMetricChange = dailyCalls().length
    await user.click(screen.getByRole('tab', { name: 'Output tokens' }))
    expect(screen.getByRole('tab', { name: 'Output tokens' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(dailyCalls()).toHaveLength(beforeMetricChange)
  })

  test('shows one unit cost per day and the period price from summed quota and tokens', async () => {
    const user = userEvent.setup()
    signInAsAdmin()
    getCumulativeQuota.mockResolvedValue({
      models: rankedModels({ tokens: ['gpt-4o'] }),
      points: [
        {
          created_at: Math.floor(Date.now() / 1000),
          quota: 500_000,
          token_used: 1_000_000,
        },
      ],
    })

    renderChart(undefined, 'unitCost')
    await user.click(screen.getByRole('tab', { name: 'By day' }))

    expect(screen.getByRole('tab', { name: 'By day' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(
      screen.queryByRole('button', { name: 'Compare another day' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Date Range' })).toBeVisible()
    expect(
      screen.getByText('Cost per 100 million tokens, by day')
    ).toBeVisible()
    await waitFor(() => {
      expect(getCumulativeQuota).toHaveBeenCalledWith(
        expect.objectContaining({ daily: true })
      )
    })
    const dailyCall = getCumulativeQuota.mock.calls.find((call) => {
      const params = call[0] as { daily?: boolean }
      return params.daily === true
    })
    const params = dailyCall?.[0] as {
      start_timestamp: number
      end_timestamp: number
    }
    const span = params.end_timestamp - params.start_timestamp
    expect(span).toBeGreaterThan(6 * 24 * 60 * 60)
    expect(span).toBeLessThan(8 * 24 * 60 * 60)
    await waitFor(() => {
      const dailyValues = chartSpecs.at(-1)?.data?.[0]?.values ?? []
      expect(dailyValues).toHaveLength(7)
      expect(dailyValues.every((point) => point.series === 'All models')).toBe(
        true
      )
      expect(dailyValues.at(-1)?.value).toBe(50_000_000)
      expect(dailyValues.slice(0, 6).every((point) => point.value == null)).toBe(
        true
      )
      expect(chartSpecs.at(-1)?.line?.style?.curveType).toBe('linear')
    })
    expect(screen.getByText(/Period/)).toBeVisible()
  })
})
