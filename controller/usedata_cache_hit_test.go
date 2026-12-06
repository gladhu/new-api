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

func TestGetCacheHitRateRejectsASpanBeyondTwoDays(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/cache-hit?start_timestamp=1&end_timestamp=172802&model_name=gpt-a", nil)

	GetCacheHitRate(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "时间跨度不能超过 2 天", payload.Message)
}

func TestGetCacheHitRateReturnsStoredDailyTotalsForALongRange(t *testing.T) {
	setupCumulativeControllerTestDB(t)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		ModelName: "gpt-a", CreatedAt: 100000, CacheReadTokens: 25, CachePromptTokens: 100,
	}).Error)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		ModelName: "gpt-a", CreatedAt: 200000, CacheReadTokens: 5, CachePromptTokens: 50,
	}).Error)

	end := int64(100000 + 366*24*60*60 + 2*60*60)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/cache-hit?daily=1&start_timestamp=100000&end_timestamp="+strconv.FormatInt(end, 10)+"&model_name=gpt-a",
		nil,
	)

	GetCacheHitRate(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool               `json:"success"`
		Message string             `json:"message"`
		Data    model.CacheHitRate `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success, payload.Message)
	require.Equal(t, []model.CacheHitPoint{
		{CreatedAt: 100000, CacheReadTokens: 25, PromptTokens: 100},
		{CreatedAt: 200000, CacheReadTokens: 5, PromptTokens: 50},
	}, payload.Data.Points)
}

func TestGetCacheHitRateRejectsADailySpanBeyondAYear(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	end := int64(1 + 366*24*60*60 + 2*60*60 + 1)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/cache-hit?daily=1&start_timestamp=1&end_timestamp="+strconv.FormatInt(end, 10)+"&model_name=gpt-a",
		nil,
	)

	GetCacheHitRate(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "时间跨度不能超过 366 天", payload.Message)
}

func TestGetCacheHitRateRejectsChannelBreakdownBeyondTwoDays(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/cache-hit?daily=1&by_channel=1&start_timestamp=1&end_timestamp=259201&model_name=gpt-a",
		nil,
	)

	GetCacheHitRate(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "时间跨度不能超过 2 天", payload.Message)
}

func TestGetCacheHitModelsAllowsTheDailyRange(t *testing.T) {
	setupCumulativeControllerTestDB(t)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		ModelName: "gpt-a", CreatedAt: 100000, CachePromptTokens: 40,
	}).Error)

	end := int64(100000 + 40*24*60*60)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/data/cache-hit/models?daily=1&start_timestamp=100000&end_timestamp="+strconv.FormatInt(end, 10),
		nil,
	)

	GetCacheHitModels(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool `json:"success"`
		Message string
		Data    struct {
			Models []model.CacheHitModel `json:"models"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success, payload.Message)
	require.Equal(t, []model.CacheHitModel{{ModelName: "gpt-a", PromptTokens: 40}}, payload.Data.Models)
}

func TestGetCacheHitRateRequiresAModel(t *testing.T) {
	setupCumulativeControllerTestDB(t)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/cache-hit?start_timestamp=3600&end_timestamp=7200", nil)

	GetCacheHitRate(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.False(t, payload.Success)
	require.Equal(t, "invalid model_name", payload.Message)
}

func TestGetCacheHitModelsReturnsTheTrackedRanking(t *testing.T) {
	setupCumulativeControllerTestDB(t)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		ModelName: "gpt-a", CreatedAt: 3600, PromptTokens: 1000, CachePromptTokens: 40,
	}).Error)
	require.NoError(t, model.DB.Create(&model.QuotaData{
		ModelName: "gpt-b", CreatedAt: 3600, CachePromptTokens: 10,
	}).Error)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/data/cache-hit/models?start_timestamp=3600&end_timestamp=7200", nil)

	GetCacheHitModels(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var payload struct {
		Success bool `json:"success"`
		Data    struct {
			Models []model.CacheHitModel `json:"models"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	require.True(t, payload.Success)
	require.Equal(t, []model.CacheHitModel{
		{ModelName: "gpt-a", PromptTokens: 40},
		{ModelName: "gpt-b", PromptTokens: 10},
	}, payload.Data.Models)
}
