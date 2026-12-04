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
