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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'

import { useAuthStore } from '@/stores/auth-store'

import { CacheHitRateChart } from '../cache-hit-rate-chart'

const { getCacheHitModels, getCacheHitRate } = vi.hoisted(() => ({
  getCacheHitModels: vi.fn(),
  getCacheHitRate: vi.fn(),
}))

vi.mock('@/features/dashboard/api', () => ({
  getCacheHitModels: (...args: unknown[]) => getCacheHitModels(...args),
  getCacheHitRate: (...args: unknown[]) => getCacheHitRate(...args),
}))

const chartSpecs: Array<{
  data?: Array<{ values?: Array<{ hour?: string; series?: string; value?: number | null }> }>
}> = []

vi.mock('@visactor/react-vchart', () => ({
  VChart: (props: {
    spec?: {
      data?: Array<{ values?: Array<{ hour?: string; series?: string; value?: number | null }> }>
    }
  }) => {
    chartSpecs.push(props.spec ?? {})
    return null
  },
}))

vi.mock('@/lib/use-chart-theme', () => ({
  useChartTheme: () => ({ resolvedTheme: 'light', themeReady: true }),
}))

function renderChart(username?: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <CacheHitRateChart username={username} />
    </QueryClientProvider>
  )
}

describe('cache hit rate chart', () => {
  afterEach(() => {
    chartSpecs.length = 0
    getCacheHitModels.mockReset()
    getCacheHitRate.mockReset()
    useAuthStore.getState().auth.setUser(null)
  })

  test('does not request cache hit data for a regular user', () => {
    useAuthStore.getState().auth.setUser({
      id: 2,
      username: 'alice',
      role: 1,
    })

    renderChart('alice')

    expect(getCacheHitModels).not.toHaveBeenCalled()
    expect(getCacheHitRate).not.toHaveBeenCalled()
  })

  test('loads today top model by channel, including the all-channel series', async () => {
    const user = userEvent.setup()
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: 10,
    })
    getCacheHitModels.mockResolvedValue([
      { model_name: 'gpt-a', prompt_tokens: 100 },
      { model_name: 'gpt-b', prompt_tokens: 40 },
    ])
    getCacheHitRate.mockResolvedValue({
      points: [{ created_at: Math.floor(Date.now() / 1000), cache_read_tokens: 25, prompt_tokens: 100 }],
      channels: [
        {
          channel_id: 1,
          channel_name: 'aws',
          prompt_tokens: 100,
          points: [{ created_at: Math.floor(Date.now() / 1000), cache_read_tokens: 25, prompt_tokens: 100 }],
        },
      ],
    })

    renderChart()

    await waitFor(() => {
      expect(getCacheHitRate).toHaveBeenCalled()
    })
    expect(getCacheHitModels).toHaveBeenCalled()
    const channelCall = getCacheHitRate.mock.calls.find((call) => {
      const params = call[0] as { by_channel?: boolean; model_name?: string }
      return params.by_channel === true && params.model_name === 'gpt-a'
    })
    expect(channelCall).toBeTruthy()

    await user.click(screen.getByRole('tab', { name: 'All channels' }))
    await waitFor(() => {
      const dayCalls = getCacheHitRate.mock.calls.filter((call) => {
        const params = call[0] as {
          by_channel?: boolean
          daily?: boolean
          model_name?: string
          start_timestamp?: number
          end_timestamp?: number
        }
        const span = (params.end_timestamp ?? 0) - (params.start_timestamp ?? 0)
        return (
          params.daily !== true &&
          params.by_channel !== true &&
          params.model_name === 'gpt-a' &&
          span < 2 * 24 * 60 * 60
        )
      })
      expect(dayCalls.length).toBeGreaterThanOrEqual(3)
    })
    expect(screen.getByRole('button', { name: 'Compare another day' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Date Range' })).not.toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText(/Today/)).toBeInTheDocument()
      expect(screen.getByText(/Yesterday/)).toBeInTheDocument()
      expect(screen.getByText(/Same day last week/)).toBeInTheDocument()
    })

    expect(
      getCacheHitRate.mock.calls.some((call) => {
        const params = call[0] as { daily?: boolean }
        return params.daily === true
      })
    ).toBe(false)

    await user.click(screen.getByRole('tab', { name: 'By day' }))
    await waitFor(() => {
      const periodCall = getCacheHitRate.mock.calls.find((call) => {
        const params = call[0] as {
          daily?: boolean
          model_name?: string
          start_timestamp?: number
          end_timestamp?: number
        }
        const span = (params.end_timestamp ?? 0) - (params.start_timestamp ?? 0)
        return (
          params.daily === true &&
          params.model_name === 'gpt-a' &&
          span > 6 * 24 * 60 * 60 &&
          span < 8 * 24 * 60 * 60
        )
      })
      expect(periodCall).toBeTruthy()
    })
    expect(screen.getByRole('button', { name: 'Date Range' })).toHaveTextContent(
      /\d{4}-\d{2}-\d{2} – \d{4}-\d{2}-\d{2}/
    )
    expect(screen.getByText(/Period/)).toBeInTheDocument()
    expect(
      screen.getByText('Cache read tokens divided by prompt tokens, by day')
    ).toBeInTheDocument()
    await waitFor(() => {
      const dailyValues = chartSpecs.at(-1)?.data?.[0]?.values ?? []
      expect(dailyValues).toHaveLength(7)
      expect(dailyValues.every((point) => point.series === 'gpt-a')).toBe(true)
      expect(dailyValues.at(-1)?.hour).toMatch(/^\d{4}-\d{2}-\d{2}$/)
      expect(dailyValues.at(-1)?.value).toBeCloseTo(0.25)
      expect(dailyValues.slice(0, 6).every((point) => point.value == null)).toBe(true)
    })
  })

  test('shows the selected period rate beside the title instead of the date range', async () => {
    const user = userEvent.setup()
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: 10,
    })
    getCacheHitModels.mockResolvedValue([
      { model_name: 'gpt-a', prompt_tokens: 100 },
    ])
    getCacheHitRate.mockResolvedValue({
      points: [
        {
          created_at: Math.floor(Date.now() / 1000),
          cache_read_tokens: 25,
          prompt_tokens: 100,
        },
      ],
    })

    renderChart()
    await user.click(await screen.findByRole('tab', { name: 'By day' }))

    const titleRow = screen.getByText('Cache hit rate').parentElement
    expect(titleRow).toHaveTextContent(/Period\s+25\.00%/)

    const rangeButton = screen.getByRole('button', { name: 'Date Range' })
    let shared: HTMLElement | null = screen.getByText(/Period/)
    while (shared && !shared.contains(rangeButton)) {
      shared = shared.parentElement
    }
    expect(shared).toContainElement(screen.getByText('Cache hit rate'))
  })
})
