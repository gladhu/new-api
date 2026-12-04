package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpsertChannelSpeedHourAddsToTheSameHour(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM channel_speed_hours").Error)

	row := &ChannelSpeedHour{
		ModelName: "gpt-a", ChannelId: 2, BucketTs: 3600,
		RequestCount: 2, TtftSumMs: 1000, TtftCount: 1, OutputTokens: 50, GenerationMs: 2500,
	}
	require.NoError(t, UpsertChannelSpeedHour(row))
	row.RequestCount = 3
	row.TtftSumMs = 3000
	row.TtftCount = 1
	row.OutputTokens = 10
	row.GenerationMs = 500
	require.NoError(t, UpsertChannelSpeedHour(row))

	var rows []ChannelSpeedHour
	require.NoError(t, DB.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, int64(5), rows[0].RequestCount)
	require.Equal(t, int64(4000), rows[0].TtftSumMs)
	require.Equal(t, int64(2), rows[0].TtftCount)
	require.Equal(t, int64(60), rows[0].OutputTokens)
	require.Equal(t, int64(3000), rows[0].GenerationMs)
}

func TestGetSpeedModelsRanksGlobalTokenUsage(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM quota_data").Error)
	require.NoError(t, DB.Create(&QuotaData{Username: "alice", ModelName: "gpt-a", CreatedAt: 3600, TokenUsed: 100}).Error)
	require.NoError(t, DB.Create(&QuotaData{Username: "bob", ModelName: "gpt-b", CreatedAt: 3600, TokenUsed: 40}).Error)
	require.NoError(t, DB.Create(&QuotaData{Username: "bob", ModelName: "gpt-a", CreatedAt: 7200, TokenUsed: 5}).Error)
	require.NoError(t, DB.Create(&QuotaData{Username: "alice", ModelName: "quiet", CreatedAt: 3600, TokenUsed: 0}).Error)

	ranks, err := GetSpeedModels(3600, 7200, 5)
	require.NoError(t, err)
	require.Equal(t, []SpeedModel{
		{ModelName: "gpt-a", TokenUsed: 105},
		{ModelName: "gpt-b", TokenUsed: 40},
	}, ranks)
}

func TestAggregateChannelSpeedKeepsEveryCallInTheTotalAndLimitsTheSeries(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM channels").Error)
	require.NoError(t, DB.Create(&Channel{Id: 2, Name: "aws", Key: "k"}).Error)

	rows := []ChannelSpeedHour{
		{ModelName: "gpt-a", ChannelId: 2, BucketTs: 3600, RequestCount: 10, TtftSumMs: 10000, TtftCount: 10, OutputTokens: 100, GenerationMs: 5000},
		{ModelName: "gpt-a", ChannelId: 4, BucketTs: 3600, RequestCount: 10, TtftSumMs: 30000, TtftCount: 10, OutputTokens: 100, GenerationMs: 15000},
	}
	for id := 10; id <= 16; id++ {
		rows = append(rows, ChannelSpeedHour{
			ModelName: "gpt-a", ChannelId: id, BucketTs: 3600, RequestCount: 1,
		})
	}

	series, err := AggregateChannelSpeed(rows, true)
	require.NoError(t, err)
	require.Equal(t, []ChannelSpeedPoint{{
		CreatedAt:    3600,
		RequestCount: 27,
		TtftSumMs:    40000,
		TtftCount:    20,
		OutputTokens: 200,
		GenerationMs: 20000,
	}}, series.Points)
	require.Len(t, series.Channels, 8)
	require.Equal(t, 2, series.Channels[0].ChannelID)
	require.Equal(t, "aws", series.Channels[0].ChannelName)
	require.Equal(t, 4, series.Channels[1].ChannelID)
	require.NotNil(t, series.Other)
	require.Equal(t, int64(1), series.Other.RequestCount)
	shown := make(map[int]bool, len(series.Channels))
	for _, channel := range series.Channels {
		shown[channel.ChannelID] = true
	}
	require.False(t, shown[16])
	require.True(t, shown[15])

	all, err := AggregateChannelSpeed(rows, false)
	require.NoError(t, err)
	require.Equal(t, series.Points, all.Points)
	require.Empty(t, all.Channels)
	require.Nil(t, all.Other)
}
