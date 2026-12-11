package controller

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	channelspeed "github.com/QuantumNous/new-api/pkg/channel_speed"

	"github.com/gin-gonic/gin"
)

func GetChannelSpeedModels(c *gin.Context) {
	startTimestamp, endTimestamp, ok := parseCacheHitRange(c)
	if !ok {
		return
	}
	models, err := model.GetSpeedModels(startTimestamp, endTimestamp, 5)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"models": models})
}

func GetChannelSpeed(c *gin.Context) {
	startTimestamp, endTimestamp, ok := parseCacheHitRange(c)
	if !ok {
		return
	}
	modelName := strings.TrimSpace(c.Query("model_name"))
	if modelName == "" {
		common.ApiErrorMsg(c, "invalid model_name")
		return
	}
	byChannel := c.Query("by_channel") == "1"
	if byChannel && endTimestamp-startTimestamp > maxCacheHitSpanSeconds {
		common.ApiErrorMsg(c, "时间跨度不能超过 2 天")
		return
	}
	// Longer ranges read the stored hourly sums so a full-year chart does not scan the log table.
	daily := c.Query("daily") == "1"
	var data *model.ChannelSpeedSeries
	var err error
	if daily && endTimestamp-startTimestamp > maxCacheHitDailyBackfillSeconds {
		data, err = channelspeed.QueryStored(modelName, startTimestamp, endTimestamp)
	} else {
		data, err = channelspeed.Query(modelName, startTimestamp, endTimestamp, byChannel)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}
