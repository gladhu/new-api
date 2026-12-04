package controller

import (
	"net/http"
	"net/http/httptest"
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
