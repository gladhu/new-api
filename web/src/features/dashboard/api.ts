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
import { api } from '@/lib/api'

import type {
  CacheHitModelRank,
  CacheHitRateData,
  ChannelSpeedData,
  ChannelSpeedModelRank,
  CumulativeQuotaData,
  FlowQuotaDataItem,
  QuotaDataItem,
  UptimeGroupResult,
} from './types'

// ============================================================================
// Dashboard APIs
// ============================================================================

// ----------------------------------------------------------------------------
// Quota & Usage Data
// ----------------------------------------------------------------------------

// Get user quota data within a time range
// Admin users get all users' data by default.
export async function getUserQuotaDates(
  params: {
    start_timestamp: number
    end_timestamp: number
    default_time?: string
    username?: string
  },
  isAdmin = false
) {
  const endpoint = isAdmin ? '/api/data' : '/api/data/self'
  const res = await api.get<{ success: boolean; data: QuotaDataItem[] }>(
    endpoint,
    { params }
  )
  return res.data
}

// ----------------------------------------------------------------------------
// System Monitoring
// ----------------------------------------------------------------------------

export async function getUserQuotaDataByUsers(params: {
  start_timestamp: number
  end_timestamp: number
}) {
  const res = await api.get<{ success: boolean; data: QuotaDataItem[] }>(
    '/api/data/users',
    { params }
  )
  return res.data
}

export async function getCumulativeQuota(params: {
  start_timestamp: number
  end_timestamp: number
  username?: string
  model_name?: string
  daily?: boolean
}) {
  const res = await api.get<{
    success: boolean
    message?: string
    data?: CumulativeQuotaData
  }>('/api/data/cumulative', {
    params: {
      start_timestamp: params.start_timestamp,
      end_timestamp: params.end_timestamp,
      ...(params.username ? { username: params.username } : {}),
      ...(params.model_name ? { model_name: params.model_name } : {}),
      ...(params.daily ? { daily: 1 } : {}),
    },
  })
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Failed to load cumulative consumption')
  }
  const models = res.data.data.models
  return {
    models: {
      quota: models?.quota ?? [],
      tokens: models?.tokens ?? [],
      count: models?.count ?? [],
    },
    points: res.data.data.points ?? [],
  }
}

export async function getCacheHitModels(params: {
  start_timestamp: number
  end_timestamp: number
  username?: string
  daily?: boolean
}) {
  const res = await api.get<{
    success: boolean
    message?: string
    data?: { models?: CacheHitModelRank[] }
  }>('/api/data/cache-hit/models', {
    params: {
      start_timestamp: params.start_timestamp,
      end_timestamp: params.end_timestamp,
      ...(params.username ? { username: params.username } : {}),
      ...(params.daily ? { daily: 1 } : {}),
    },
  })
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Failed to load cache hit rate')
  }
  return res.data.data.models ?? []
}

export async function getCacheHitRate(params: {
  start_timestamp: number
  end_timestamp: number
  model_name: string
  username?: string
  by_channel?: boolean
  daily?: boolean
}) {
  const res = await api.get<{
    success: boolean
    message?: string
    data?: CacheHitRateData
  }>('/api/data/cache-hit', {
    params: {
      start_timestamp: params.start_timestamp,
      end_timestamp: params.end_timestamp,
      model_name: params.model_name,
      ...(params.username ? { username: params.username } : {}),
      ...(params.by_channel ? { by_channel: 1 } : {}),
      ...(params.daily ? { daily: 1 } : {}),
    },
  })
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Failed to load cache hit rate')
  }
  return {
    points: res.data.data.points ?? [],
    channels: res.data.data.channels ?? [],
  }
}

export async function getChannelSpeedModels(params: {
  start_timestamp: number
  end_timestamp: number
}) {
  const res = await api.get<{
    success: boolean
    message?: string
    data?: { models?: ChannelSpeedModelRank[] }
  }>('/api/data/channel-speed/models', { params })
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Failed to load output speed')
  }
  return res.data.data.models ?? []
}

export async function getChannelSpeed(params: {
  start_timestamp: number
  end_timestamp: number
  model_name: string
  by_channel?: boolean
  daily?: boolean
}) {
  const res = await api.get<{
    success: boolean
    message?: string
    data?: ChannelSpeedData
  }>('/api/data/channel-speed', {
    params: {
      start_timestamp: params.start_timestamp,
      end_timestamp: params.end_timestamp,
      model_name: params.model_name,
      ...(params.by_channel ? { by_channel: 1 } : {}),
      ...(params.daily ? { daily: 1 } : {}),
    },
  })
  if (!res.data.success || !res.data.data) {
    throw new Error(res.data.message || 'Failed to load output speed')
  }
  return {
    points: res.data.data.points ?? [],
    channels: res.data.data.channels ?? [],
    other: res.data.data.other ?? null,
  }
}

export async function getFlowQuotaDates(
  params: {
    start_timestamp: number
    end_timestamp: number
    default_time?: string
    username?: string
    model_name?: string
  },
  isAdmin = false
) {
  const endpoint = isAdmin ? '/api/data/flow' : '/api/data/flow/self'
  const res = await api.get<{
    success: boolean
    data?: FlowQuotaDataItem[]
    message?: string
  }>(endpoint, { params })
  return res.data
}

// Get uptime monitoring status for all services
export async function getUptimeStatus() {
  const res = await api.get<{ success: boolean; data: UptimeGroupResult[] }>(
    '/api/uptime/status'
  )
  return res.data
}
