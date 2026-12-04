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

import { ChannelSpeedCharts } from '../channel-speed-charts'

const { getChannelSpeedModels, getChannelSpeed } = vi.hoisted(() => ({
  getChannelSpeedModels: vi.fn(),
  getChannelSpeed: vi.fn(),
}))

vi.mock('@/features/dashboard/api', () => ({
  getChannelSpeedModels: (...args: unknown[]) => getChannelSpeedModels(...args),
  getChannelSpeed: (...args: unknown[]) => getChannelSpeed(...args),
}))

vi.mock('@visactor/react-vchart', () => ({
  VChart: () => null,
}))

vi.mock('@/lib/use-chart-theme', () => ({
  useChartTheme: () => ({ resolvedTheme: 'light', themeReady: true }),
}))

function renderCharts() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <ChannelSpeedCharts />
    </QueryClientProvider>
  )
}

describe('channel speed charts', () => {
  afterEach(() => {
    getChannelSpeedModels.mockReset()
    getChannelSpeed.mockReset()
    useAuthStore.getState().auth.setUser(null)
  })

  test('does not request speed data for a regular user', () => {
    useAuthStore.getState().auth.setUser({
      id: 2,
      username: 'alice',
      role: 1,
    })

    renderCharts()

    expect(getChannelSpeedModels).not.toHaveBeenCalled()
    expect(getChannelSpeed).not.toHaveBeenCalled()
  })

  test('loads today top model by channel and shows both latencies', async () => {
    const user = userEvent.setup()
    useAuthStore.getState().auth.setUser({
      id: 1,
      username: 'root',
      role: 10,
    })
    getChannelSpeedModels.mockResolvedValue([
      { model_name: 'gpt-a', token_used: 100 },
      { model_name: 'gpt-b', token_used: 40 },
    ])
    getChannelSpeed.mockResolvedValue({
      points: [
        {
          created_at: Math.floor(Date.now() / 1000),
          request_count: 4,
          ttft_sum_ms: 8000,
          ttft_count: 4,
          output_tokens: 40,
          generation_ms: 2000,
        },
      ],
      channels: [
        {
          channel_id: 1,
          channel_name: 'aws',
          request_count: 4,
          points: [
            {
              created_at: Math.floor(Date.now() / 1000),
              request_count: 4,
              ttft_sum_ms: 8000,
              ttft_count: 4,
              output_tokens: 40,
              generation_ms: 2000,
            },
          ],
        },
      ],
      other: null,
    })

    renderCharts()

    await waitFor(() => {
      expect(getChannelSpeed).toHaveBeenCalled()
    })
    expect(getChannelSpeedModels).toHaveBeenCalled()
    const modelCall = getChannelSpeedModels.mock.calls[0]?.[0] as {
      username?: string
    }
    expect(modelCall.username).toBeUndefined()
    const channelCall = getChannelSpeed.mock.calls.find((call) => {
      const params = call[0] as {
        by_channel?: boolean
        model_name?: string
        username?: string
      }
      return params.by_channel === true && params.model_name === 'gpt-a'
    })
    expect(channelCall).toBeTruthy()
    const channelParams = channelCall?.[0] as { username?: string } | undefined
    expect(channelParams?.username).toBeUndefined()

    expect(screen.getByText('First token latency')).toBeInTheDocument()
    expect(screen.getByText('Time per output token')).toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: 'All channels' }))
    await waitFor(() => {
      const allCall = getChannelSpeed.mock.calls.find((call) => {
        const params = call[0] as { by_channel?: boolean; model_name?: string }
        return params.by_channel !== true && params.model_name === 'gpt-a'
      })
      expect(allCall).toBeTruthy()
    })
  })
})
