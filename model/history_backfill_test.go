package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEnsureChannelSpeedHistoryFillsCompletedHoursOnce(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM logs").Error)
	require.NoError(t, DB.Exec("DELETE FROM channel_speed_hours").Error)
	require.NoError(t, DB.Exec("DELETE FROM history_backfills").Error)

	past := time.Now().Unix() - 7200
	past = past - past%3600
	require.NoError(t, DB.Create(&Log{
		CreatedAt: past + 10, Type: LogTypeConsume, ModelName: "gpt-a", ChannelId: 2,
		IsStream: true, UseTime: 11, CompletionTokens: 100,
		Other: `{"frt":7250,"cache_tokens":4}`,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt: past + 20, Type: LogTypeConsume, ModelName: "gpt-a", ChannelId: 2,
		IsStream: false, UseTime: 3, CompletionTokens: 50,
	}).Error)
	current := time.Now().Unix()
	current = current - current%3600
	require.NoError(t, DB.Create(&Log{
		CreatedAt: current + 5, Type: LogTypeConsume, ModelName: "gpt-a", ChannelId: 2,
		IsStream: true, UseTime: 8, CompletionTokens: 10, Other: `{"frt":1000}`,
	}).Error)

	require.NoError(t, EnsureChannelSpeedHistory("gpt-a", past, past+3599))
	require.NoError(t, EnsureChannelSpeedHistory("gpt-a", past, past+3599))

	var rows []ChannelSpeedHour
	require.NoError(t, DB.Where("model_name = ?", "gpt-a").Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, past, rows[0].BucketTs)
	require.Equal(t, int64(2), rows[0].RequestCount)
	require.Equal(t, int64(7250), rows[0].TtftSumMs)
	require.Equal(t, int64(1), rows[0].TtftCount)
	require.Equal(t, int64(100), rows[0].OutputTokens)
	require.Equal(t, int64(3750), rows[0].GenerationMs)
}

func TestEnsureChannelSpeedHistoryLeavesLiveHoursUntouched(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM logs").Error)
	require.NoError(t, DB.Exec("DELETE FROM channel_speed_hours").Error)
	require.NoError(t, DB.Exec("DELETE FROM history_backfills").Error)

	past := time.Now().Unix() - 7200
	past = past - past%3600
	require.NoError(t, DB.Create(&ChannelSpeedHour{
		ModelName: "gpt-a", ChannelId: 4, BucketTs: past, RequestCount: 5, TtftSumMs: 1000, TtftCount: 1,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt: past + 10, Type: LogTypeConsume, ModelName: "gpt-a", ChannelId: 4,
		IsStream: true, UseTime: 9, CompletionTokens: 80, Other: `{"frt":4000}`,
	}).Error)

	require.NoError(t, EnsureChannelSpeedHistory("gpt-a", past, past+3599))

	var row ChannelSpeedHour
	require.NoError(t, DB.Where("channel_id = ?", 4).First(&row).Error)
	require.Equal(t, int64(5), row.RequestCount)
	require.Equal(t, int64(1000), row.TtftSumMs)
}

func TestEnsureCacheHitHistoryFillsUnrecordedRowsOnce(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM logs").Error)
	require.NoError(t, DB.Exec("DELETE FROM quota_data").Error)
	require.NoError(t, DB.Exec("DELETE FROM history_backfills").Error)

	past := time.Now().Unix() - 7200
	past = past - past%3600
	require.NoError(t, DB.Create(&QuotaData{
		UserID: 1, Username: "alice", ModelName: "gpt-a", CreatedAt: past,
		UseGroup: "default", TokenID: 7, ChannelID: 3, TokenUsed: 100,
	}).Error)
	require.NoError(t, DB.Create(&QuotaData{
		UserID: 2, Username: "bob", ModelName: "gpt-a", CreatedAt: past,
		ChannelID: 3, TokenUsed: 40, CachePromptTokens: 40, CacheReadTokens: 8,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		UserId: 1, Username: "alice", CreatedAt: past + 15, Type: LogTypeConsume,
		ModelName: "gpt-a", ChannelId: 3, TokenId: 7, Group: "default",
		PromptTokens: 60, Other: `{"cache_tokens":12}`,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		UserId: 2, Username: "bob", CreatedAt: past + 16, Type: LogTypeConsume,
		ModelName: "gpt-a", ChannelId: 3, PromptTokens: 99, Other: `{"cache_tokens":99}`,
	}).Error)

	require.NoError(t, EnsureCacheHitHistory("gpt-a", past, past+3599))
	require.NoError(t, EnsureCacheHitHistory("gpt-a", past, past+3599))

	var alice QuotaData
	require.NoError(t, DB.Where("username = ?", "alice").First(&alice).Error)
	require.Equal(t, 12, alice.CacheReadTokens)
	require.Equal(t, 60, alice.CachePromptTokens)
	require.Equal(t, 100, alice.TokenUsed)

	var bob QuotaData
	require.NoError(t, DB.Where("username = ?", "bob").First(&bob).Error)
	require.Equal(t, 8, bob.CacheReadTokens)
	require.Equal(t, 40, bob.CachePromptTokens)
}
