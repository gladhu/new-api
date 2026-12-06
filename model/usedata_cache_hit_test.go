package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCacheReadTokensFromOtherUsesCacheTokensOnly(t *testing.T) {
	require.Equal(t, 30, cacheReadTokensFromOther(map[string]interface{}{"cache_tokens": 30, "cache_write_tokens": 70}))
	require.Equal(t, 10, cacheReadTokensFromOther(map[string]interface{}{"cache_tokens": float64(10.9)}))
	require.Equal(t, 0, cacheReadTokensFromOther(map[string]interface{}{"cache_tokens": -4}))
	require.Equal(t, 0, cacheReadTokensFromOther(map[string]interface{}{}))
	require.Equal(t, 0, cacheReadTokensFromOther(nil))
}

func TestLogQuotaDataAccumulatesCacheReadAcrossFlushes(t *testing.T) {
	truncateTables(t)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		CacheQuotaDataLock.Lock()
		CacheQuotaData = make(map[string]*QuotaData)
		CacheQuotaDataLock.Unlock()
	})

	params := QuotaDataLogParams{
		UserID: 1, Username: "alice", ModelName: "gpt-a", CreatedAt: 3700, ChannelID: 4,
		Quota: 10, TokenUsed: 30, PromptTokens: 20, CompletionTokens: 10,
		CacheReadTokens: 5, CachePromptTokens: 20,
	}
	LogQuotaData(params)
	LogQuotaData(params)
	SaveQuotaDataCache()
	LogQuotaData(params)
	SaveQuotaDataCache()

	var rows []QuotaData
	require.NoError(t, DB.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, 15, rows[0].CacheReadTokens)
	require.Equal(t, 60, rows[0].CachePromptTokens)
	require.Equal(t, 60, rows[0].PromptTokens)
}

func TestGetCacheHitModelsRanksTrackedPromptTokens(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Create(&QuotaData{
		ModelName: "old-model", CreatedAt: 3600, PromptTokens: 999, CachePromptTokens: 0,
	}).Error)
	for _, row := range []QuotaData{
		{ModelName: "m-f", CachePromptTokens: 10},
		{ModelName: "m-a", CachePromptTokens: 60},
		{ModelName: "m-e", CachePromptTokens: 20},
		{ModelName: "m-b", CachePromptTokens: 50},
		{ModelName: "m-d", CachePromptTokens: 30},
		{ModelName: "m-c", CachePromptTokens: 40},
	} {
		row.CreatedAt = 3600
		require.NoError(t, DB.Create(&row).Error)
	}
	require.NoError(t, DB.Create(&QuotaData{
		Username: "bob", ModelName: "m-a", CreatedAt: 3600, CachePromptTokens: 5,
	}).Error)

	ranks, err := GetCacheHitModels(3600, 7200, "", 5)
	require.NoError(t, err)
	require.Equal(t, []CacheHitModel{
		{ModelName: "m-a", PromptTokens: 65},
		{ModelName: "m-b", PromptTokens: 50},
		{ModelName: "m-c", PromptTokens: 40},
		{ModelName: "m-d", PromptTokens: 30},
		{ModelName: "m-e", PromptTokens: 20},
	}, ranks)

	bob, err := GetCacheHitModels(3600, 7200, "bob", 5)
	require.NoError(t, err)
	require.Equal(t, []CacheHitModel{{ModelName: "m-a", PromptTokens: 5}}, bob)
}

func TestGetCacheHitRateKeepsEveryChannelInTheTotalAndLimitsTheSeries(t *testing.T) {
	truncateTables(t)
	for id := 1; id <= 6; id++ {
		require.NoError(t, DB.Create(&Channel{Id: id, Name: "ch-" + string(rune('a'+id-1)), Key: "k"}).Error)
	}
	prompts := []int{100, 50, 40, 30, 20, 10}
	reads := []int{30, 10, 0, 5, 1, 50}
	for i := 0; i < 6; i++ {
		require.NoError(t, DB.Create(&QuotaData{
			ModelName: "gpt-a", ChannelID: i + 1, CreatedAt: 3600,
			PromptTokens: prompts[i] + 999, CachePromptTokens: prompts[i], CacheReadTokens: reads[i],
		}).Error)
	}
	require.NoError(t, DB.Create(&QuotaData{
		ModelName: "gpt-a", ChannelID: 1, CreatedAt: 7200, CachePromptTokens: 8, CacheReadTokens: 2,
	}).Error)
	require.NoError(t, DB.Create(&QuotaData{
		ModelName: "gpt-a", ChannelID: 9, CreatedAt: 3600, CacheReadTokens: 7,
	}).Error)

	all, err := GetCacheHitRate(3600, 7200, "", "gpt-a", false)
	require.NoError(t, err)
	require.Empty(t, all.Channels)
	require.Equal(t, []CacheHitPoint{
		{CreatedAt: 3600, CacheReadTokens: 103, PromptTokens: 250},
		{CreatedAt: 7200, CacheReadTokens: 2, PromptTokens: 8},
	}, all.Points)

	byChannel, err := GetCacheHitRate(3600, 7200, "", "gpt-a", true)
	require.NoError(t, err)
	require.Equal(t, all.Points, byChannel.Points)
	require.Len(t, byChannel.Channels, 5)
	require.Equal(t, 1, byChannel.Channels[0].ChannelID)
	require.Equal(t, "ch-a", byChannel.Channels[0].ChannelName)
	require.Equal(t, int64(108), byChannel.Channels[0].PromptTokens)
	require.Equal(t, []int{1, 2, 3, 4, 5}, channelIDs(byChannel.Channels))
}

func TestGetStoredCacheHitRateDoesNotBackfillFromLogs(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM logs").Error)
	require.NoError(t, DB.Exec("DELETE FROM quota_data").Error)
	require.NoError(t, DB.Exec("DELETE FROM history_backfills").Error)

	past := time.Now().Unix() - 7200
	past = past - past%3600
	require.NoError(t, DB.Create(&QuotaData{
		UserID: 1, Username: "alice", ModelName: "gpt-a", CreatedAt: past,
		UseGroup: "default", TokenID: 7, ChannelID: 3,
		CachePromptTokens: 10, CacheReadTokens: 4,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		UserId: 1, Username: "alice", CreatedAt: past + 15, Type: LogTypeConsume,
		ModelName: "gpt-a", ChannelId: 3, TokenId: 7, Group: "default",
		PromptTokens: 60, Other: `{"cache_tokens":12}`,
	}).Error)

	got, err := GetStoredCacheHitRate(past, past+3599, "", "gpt-a")
	require.NoError(t, err)
	require.Equal(t, []CacheHitPoint{
		{CreatedAt: past, CacheReadTokens: 4, PromptTokens: 10},
	}, got.Points)

	var row QuotaData
	require.NoError(t, DB.Where("username = ?", "alice").First(&row).Error)
	require.Equal(t, 4, row.CacheReadTokens)
	require.Equal(t, 10, row.CachePromptTokens)

	var marked int64
	require.NoError(t, DB.Model(&HistoryBackfill{}).Count(&marked).Error)
	require.Zero(t, marked)
}

func channelIDs(channels []CacheHitChannel) []int {
	ids := make([]int, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.ChannelID)
	}
	return ids
}
