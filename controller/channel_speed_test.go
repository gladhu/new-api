package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGetChannelSpeedRejectsASpanBeyondTwoDays(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/channel-speed?start_timestamp=1&end_timestamp=172802&model_name=gpt-a", nil)

	GetChannelSpeed(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "时间跨度不能超过 2 天", payload.Message)
}

func TestGetChannelSpeedRequiresAModel(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/channel-speed?start_timestamp=3600&end_timestamp=7200", nil)

	GetChannelSpeed(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "invalid model_name", payload.Message)
}

func TestGetChannelSpeedModelsIgnoresTheUsernameFilter(t *testing.T) {
	setupCumulativeControllerTestDB(t)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		Username: "alice", ModelName: "gpt-a", CreatedAt: 3600, TokenUsed: 80,
	}).Error)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		Username: "bob", ModelName: "gpt-b", CreatedAt: 3600, TokenUsed: 20,
	}).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/channel-speed/models?start_timestamp=3600&end_timestamp=7200&username=bob", nil)

	GetChannelSpeedModels(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			Models []model.SpeedModel `json:"models"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success)
	require.Equal(t, []model.SpeedModel{
		{ModelName: "gpt-a", TokenUsed: 80},
		{ModelName: "gpt-b", TokenUsed: 20},
	}, payload.Data.Models)
}

func TestGetChannelSpeedReturnsStoredDailyTotalsForALongRange(t *testing.T) {
	setupCumulativeControllerTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ChannelSpeedHour{}))
	require.NoError(t, model.DB.Create(&model.ChannelSpeedHour{
		ModelName: "gpt-a", ChannelId: 2, BucketTs: 100000,
		RequestCount: 4, TtftSumMs: 8000, TtftCount: 4, OutputTokens: 40, GenerationMs: 2000,
	}).Error)
	require.NoError(t, model.DB.Create(&model.ChannelSpeedHour{
		ModelName: "gpt-a", ChannelId: 3, BucketTs: 200000,
		RequestCount: 1, TtftSumMs: 1000, TtftCount: 1, OutputTokens: 10, GenerationMs: 500,
	}).Error)

	end := int64(100000 + 366*24*60*60 + 2*60*60)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/channel-speed?daily=1&start_timestamp=100000&end_timestamp="+strconv.FormatInt(end, 10)+"&model_name=gpt-a",
		nil,
	)

	GetChannelSpeed(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool                     `json:"success"`
		Message string                   `json:"message"`
		Data    model.ChannelSpeedSeries `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success, payload.Message)
	require.Equal(t, []model.ChannelSpeedPoint{
		{CreatedAt: 100000, RequestCount: 4, TtftSumMs: 8000, TtftCount: 4, OutputTokens: 40, GenerationMs: 2000},
		{CreatedAt: 200000, RequestCount: 1, TtftSumMs: 1000, TtftCount: 1, OutputTokens: 10, GenerationMs: 500},
	}, payload.Data.Points)
}

func TestGetChannelSpeedRejectsADailySpanBeyondAYear(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	end := int64(1 + 366*24*60*60 + 2*60*60 + 1)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/channel-speed?daily=1&start_timestamp=1&end_timestamp="+strconv.FormatInt(end, 10)+"&model_name=gpt-a",
		nil,
	)

	GetChannelSpeed(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "时间跨度不能超过 366 天", payload.Message)
}

func TestGetChannelSpeedRejectsChannelBreakdownBeyondTwoDays(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/channel-speed?daily=1&by_channel=1&start_timestamp=1&end_timestamp=259201&model_name=gpt-a",
		nil,
	)

	GetChannelSpeed(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "时间跨度不能超过 2 天", payload.Message)
}
