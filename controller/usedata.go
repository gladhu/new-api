package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

func parseFlowQuotaTimeRange(c *gin.Context) (int64, int64, bool) {
	startTimestamp, err := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	if err != nil || startTimestamp <= 0 {
		common.ApiErrorMsg(c, "invalid start_timestamp")
		return 0, 0, false
	}
	endTimestamp, err := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if err != nil || endTimestamp <= 0 {
		common.ApiErrorMsg(c, "invalid end_timestamp")
		return 0, 0, false
	}
	if endTimestamp < startTimestamp {
		common.ApiErrorMsg(c, "invalid time range")
		return 0, 0, false
	}
	return startTimestamp, endTimestamp, true
}

func GetAllQuotaDates(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	username := c.Query("username")
	dates, err := model.GetAllQuotaDates(startTimestamp, endTimestamp, username)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetQuotaDatesByUser(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	dates, err := model.GetQuotaDataGroupByUser(startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
}

func GetUserQuotaDates(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	// 判断时间跨度是否超过 1 个月
	if endTimestamp-startTimestamp > 2592000 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "时间跨度不能超过 1 个月",
		})
		return
	}
	dates, err := model.GetQuotaDataByUserId(userId, startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetAllFlowQuotaDates(c *gin.Context) {
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	username := c.Query("username")
	modelName := strings.TrimSpace(c.Query("model_name"))
	dates, err := model.GetFlowQuotaData(startTimestamp, endTimestamp, username, modelName, 0, c.GetInt("role"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetUserFlowQuotaDates(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	if endTimestamp-startTimestamp > 2592000 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "时间跨度不能超过 1 个月",
		})
		return
	}
	dates, err := model.GetFlowQuotaData(startTimestamp, endTimestamp, "", "", userId, common.RoleCommonUser)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

const maxCumulativeQuotaSpanSeconds int64 = 32 * 24 * 60 * 60

// Daily token charts can cover a year. Two extra hours keep a range that crosses daylight saving inside the limit.
const maxCumulativeDailySpanSeconds int64 = 366*24*60*60 + 2*60*60

func respondCumulativeQuota(c *gin.Context, userID int, username string) {
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	limit := maxCumulativeQuotaSpanSeconds
	message := "时间跨度不能超过 1 个月"
	if c.Query("daily") == "1" {
		limit = maxCumulativeDailySpanSeconds
		message = "时间跨度不能超过 366 天"
	}
	if endTimestamp-startTimestamp > limit {
		common.ApiErrorMsg(c, message)
		return
	}
	data, err := model.GetCumulativeQuotaData(
		startTimestamp,
		endTimestamp,
		userID,
		username,
		strings.TrimSpace(c.Query("model_name")),
	)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

func GetCumulativeQuota(c *gin.Context) {
	respondCumulativeQuota(c, 0, strings.TrimSpace(c.Query("username")))
}

const maxCacheHitSpanSeconds int64 = 48 * 60 * 60

// 366 local calendar days, plus two hours so a range that crosses daylight saving still fits.
const maxCacheHitDailySpanSeconds int64 = 366*24*60*60 + 2*60*60

// Daily ranges up to 32 days still fill missing cache columns from logs.
// Longer ranges read the stored hourly sums so a full-year chart does not scan the log table.
const maxCacheHitDailyBackfillSeconds int64 = 32 * 24 * 60 * 60

func parseCacheHitRange(c *gin.Context) (int64, int64, bool) {
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return 0, 0, false
	}
	limit := maxCacheHitSpanSeconds
	message := "时间跨度不能超过 2 天"
	if c.Query("daily") == "1" {
		limit = maxCacheHitDailySpanSeconds
		message = "时间跨度不能超过 366 天"
	}
	if endTimestamp-startTimestamp > limit {
		common.ApiErrorMsg(c, message)
		return 0, 0, false
	}
	return startTimestamp, endTimestamp, true
}

func GetCacheHitModels(c *gin.Context) {
	startTimestamp, endTimestamp, ok := parseCacheHitRange(c)
	if !ok {
		return
	}
	models, err := model.GetCacheHitModels(startTimestamp, endTimestamp, strings.TrimSpace(c.Query("username")), 5)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"models": models})
}

func GetCacheHitRate(c *gin.Context) {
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
	username := strings.TrimSpace(c.Query("username"))
	daily := c.Query("daily") == "1"
	var data *model.CacheHitRate
	var err error
	if daily && endTimestamp-startTimestamp > maxCacheHitDailyBackfillSeconds {
		data, err = model.GetStoredCacheHitRate(startTimestamp, endTimestamp, username, modelName)
	} else {
		data, err = model.GetCacheHitRate(startTimestamp, endTimestamp, username, modelName, byChannel)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}
