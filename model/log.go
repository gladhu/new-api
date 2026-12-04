package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
)

func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		condition, pattern, err := buildLogLikeCondition(column, value)
		if err != nil {
			return nil, err
		}
		return tx.Where(condition, pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

func buildLogLikeCondition(column string, value string) (string, string, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern, err := sanitizeClickHouseLikePattern(value)
		if err != nil {
			return "", "", err
		}
		return column + " LIKE ?", pattern, nil
	}

	pattern, err := sanitizeLikePattern(value)
	if err != nil {
		return "", "", err
	}
	return column + " LIKE ? ESCAPE '!'", pattern, nil
}

func sanitizeClickHouseLikePattern(input string) (string, error) {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)

	if err := validateLikePattern(input); err != nil {
		return "", err
	}
	return input, nil
}

type Log struct {
	Id                int    `json:"id" gorm:"index:idx_created_at_id,priority:2;index:idx_user_id_id,priority:2"`
	UserId            int    `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:1;index:idx_created_at_type"`
	Type              int    `json:"type" gorm:"index:idx_created_at_type"`
	Content           string `json:"content"`
	Username          string `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:''"`
	TokenName         string `json:"token_name" gorm:"index;default:''"`
	ModelName         string `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota             int    `json:"quota" gorm:"default:0"`
	PromptTokens      int    `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens  int    `json:"completion_tokens" gorm:"default:0"`
	UseTime           int    `json:"use_time" gorm:"default:0"`
	IsStream          bool   `json:"is_stream"`
	ChannelId         int    `json:"channel" gorm:"index"`
	ChannelName       string `json:"channel_name" gorm:"->"`
	TokenId           int    `json:"token_id" gorm:"default:0;index"`
	Group             string `json:"group" gorm:"index"`
	Ip                string `json:"ip" gorm:"index;default:''"`
	RequestId         string `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	UpstreamRequestId string `json:"upstream_request_id,omitempty" gorm:"type:varchar(128);index:idx_logs_upstream_request_id;default:''"`
	Other             string `json:"other"`
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown = 0
	LogTypeTopup   = 1
	LogTypeConsume = 2
	LogTypeManage  = 3
	LogTypeSystem  = 4
	LogTypeError   = 5
	LogTypeRefund  = 6
	LogTypeLogin   = 7
)

func ensureLogRequestId(log *Log) {
	if log != nil && log.RequestId == "" {
		log.RequestId = common.NewRequestId()
	}
}

func createLog(log *Log) error {
	ensureLogRequestId(log)
	return LOG_DB.Create(log).Error
}

func clickHouseLogOrder(prefix string) string {
	return prefix + "created_at desc, " + prefix + "request_id desc"
}

func assignDisplayLogIds(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].Id = startIdx + i + 1
	}
}

func formatUserLogs(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].ChannelName = ""
		var otherMap map[string]interface{}
		otherMap, _ = common.StrToMap(logs[i].Other)
		if otherMap != nil {
			// Remove admin-only debug fields.
			delete(otherMap, "admin_info")
			// Remove operation-audit details (operator/route info), admin-only.
			delete(otherMap, "audit_info")
			// delete(otherMap, "reject_reason")
			// delete(otherMap, "stream_status")
		}
		logs[i].Other = common.MapToJsonStr(otherMap)
	}
	assignDisplayLogIds(logs, startIdx)
}

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	order := "id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order(order).Limit(common.MaxRecentItems).Find(&logs).Error
	formatUserLogs(logs, 0)
	return logs, err
}

func RecordLog(userId int, logType int, content string) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// RecordLogWithAdminInfo 记录操作日志，并将管理员相关信息存入 Other.admin_info，
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo map[string]interface{}) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if len(adminInfo) > 0 {
		other := map[string]interface{}{
			"admin_info": adminInfo,
		}
		log.Other = common.MapToJsonStr(other)
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// buildOpField 构建语言无关的操作描述（写入 Other.op）。
// 前端依据 action(稳定操作标识) + params(结构化参数) 在渲染期用 i18n 本地化展示，
// 因此不在数据库中存储自然语言句子。
func buildOpField(action string, params map[string]interface{}) map[string]interface{} {
	op := map[string]interface{}{
		"action": action,
	}
	if len(params) > 0 {
		op["params"] = params
	}
	return op
}

// RecordLoginLog 记录用户登录成功的审计日志（type=LogTypeLogin）。
// username 由调用方传入（登录流程已持有用户对象），避免额外的数据库查询。
// content 为英文兜底文本（用于导出）；action+params 供前端本地化渲染。
// extra 可携带 login_method、user_agent 等附加信息（普通用户可见）。
func RecordLoginLog(userId int, username string, content string, ip string, action string, params map[string]interface{}, extra map[string]interface{}) {
	other := map[string]interface{}{}
	for k, v := range extra {
		other[k] = v
	}
	other["op"] = buildOpField(action, params)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeLogin,
		Content:   content,
		Ip:        ip,
		Other:     common.MapToJsonStr(other),
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record login log: " + err.Error())
	}
}

// RecordOperationAuditLog 记录管理/高危操作审计日志（type=LogTypeManage）。
// logUserId 为日志归属者，管理审计日志应归属实际操作者；目标资源/用户放入
// action params。username 内部按 logUserId 查询。content 为英文兜底文本（供导出使用）。
// action+params 写入 Other.op，供前端本地化渲染（普通用户可见，不含敏感信息）。
// adminInfo 存放操作者身份（写入 Other.admin_info，普通用户查询时剥离）；
// auditInfo 存放路由/方法/结果等中间件兜底信息（写入 Other.audit_info，普通用户查询时剥离）。
func RecordOperationAuditLog(logUserId int, content string, ip string, action string, params map[string]interface{}, adminInfo map[string]interface{}, auditInfo map[string]interface{}) {
	username, _ := GetUsernameById(logUserId, false)
	other := map[string]interface{}{
		"op": buildOpField(action, params),
	}
	if len(adminInfo) > 0 {
		other["admin_info"] = adminInfo
	}
	if len(auditInfo) > 0 {
		other["audit_info"] = auditInfo
	}
	log := &Log{
		UserId:    logUserId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeManage,
		Content:   content,
		Ip:        ip,
		Other:     common.MapToJsonStr(other),
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record operation audit log: " + err.Error())
	}
}

func RecordTopupLog(userId int, content string, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, _ := GetUsernameById(userId, false)
	adminInfo := map[string]interface{}{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	}
	other := map[string]interface{}{
		"admin_info": adminInfo,
	}
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   content,
		Ip:        callerIp,
		Other:     common.MapToJsonStr(other),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record topup log: " + err.Error())
	}
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other map[string]interface{}) {
	logger.LogInfo(c, fmt.Sprintf("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, common.LocalLogPreview(content)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	otherStr := common.MapToJsonStr(other)
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
}

type RecordConsumeLogParams struct {
	ChannelId        int                    `json:"channel_id"`
	PromptTokens     int                    `json:"prompt_tokens"`
	CompletionTokens int                    `json:"completion_tokens"`
	ModelName        string                 `json:"model_name"`
	TokenName        string                 `json:"token_name"`
	Quota            int                    `json:"quota"`
	Content          string                 `json:"content"`
	TokenId          int                    `json:"token_id"`
	UseTimeSeconds   int                    `json:"use_time_seconds"`
	IsStream         bool                   `json:"is_stream"`
	Group            string                 `json:"group"`
	Other            map[string]interface{} `json:"other"`
}

func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	if !common.LogConsumeEnabled {
		return
	}
	logger.LogInfo(c, fmt.Sprintf("record consume log: userId=%d, params=%s", userId, common.GetJsonString(params)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	createdAt := common.GetTimestamp()
	otherStr := common.MapToJsonStr(params.Other)
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        params.ModelName,
		Quota:            params.Quota,
		ChannelId:        params.ChannelId,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
	if common.DataExportEnabled {
		// 命中率分母用本条请求的 prompt_tokens，分子用 other.cache_tokens。
		// 与用量报表 cached_read_tokens / prompt_tokens 相同，不使用 infact_prompt_tokens。
		cachePrompt := params.PromptTokens
		if cachePrompt < 0 {
			cachePrompt = 0
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:    userId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			TokenUsed: params.PromptTokens + params.CompletionTokens,
			UseGroup:  params.Group,

			PromptTokens:     params.PromptTokens,
			CompletionTokens: params.CompletionTokens,
			TokenID:          params.TokenId,
			ChannelID:        params.ChannelId,
			NodeName:         common.NodeName,

			CacheReadTokens:   cacheReadTokensFromOther(params.Other),
			CachePromptTokens: cachePrompt,
		})
	}
}

// cacheReadTokensFromOther reads the cache-read count stored as other.cache_tokens.
// Missing or negative values contribute nothing. Non-integer JSON numbers truncate toward zero.
func cacheReadTokensFromOther(other map[string]interface{}) int {
	if other == nil {
		return 0
	}
	var value int
	switch n := other["cache_tokens"].(type) {
	case int:
		value = n
	case int32:
		value = int(n)
	case int64:
		if n > int64(math.MaxInt) {
			return math.MaxInt
		}
		value = int(n)
	case float64:
		if n != n || n <= 0 {
			return 0
		}
		if n > float64(math.MaxInt) {
			return math.MaxInt
		}
		value = int(n)
	default:
		return 0
	}
	if value < 0 {
		return 0
	}
	return value
}

type RecordTaskBillingLogParams struct {
	UserId    int
	LogType   int
	Content   string
	ChannelId int
	ModelName string
	Quota     int
	TokenId   int
	Group     string
	Other     map[string]interface{}
	NodeName  string // 任务发起节点；为空时回退当前节点
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	createdAt := common.GetTimestamp()
	log := &Log{
		UserId:    params.UserId,
		Username:  username,
		CreatedAt: createdAt,
		Type:      params.LogType,
		Content:   params.Content,
		TokenName: tokenName,
		ModelName: params.ModelName,
		Quota:     params.Quota,
		ChannelId: params.ChannelId,
		TokenId:   params.TokenId,
		Group:     params.Group,
		Other:     common.MapToJsonStr(params.Other),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record task billing log: " + err.Error())
	}
	if params.LogType == LogTypeConsume && common.DataExportEnabled {
		nodeName := params.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:    params.UserId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  nodeName,
		})
	}
}

func GetAllLogs(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, startIdx int, num int, channel int, group string, requestId string, upstreamRequestId string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB
	} else {
		tx = LOG_DB.Where("logs.type = ?", logType)
	}

	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", modelName); err != nil {
		return nil, 0, err
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.username", username); err != nil {
		return nil, 0, err
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if channel != 0 {
		tx = tx.Where("logs.channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	err = tx.Model(&Log{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, startIdx)
	}

	if err = fillLogChannelNames(logs); err != nil {
		return logs, total, err
	}

	return logs, total, err
}

func fillLogChannelNames(logs []*Log) error {
	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}

	if channelIds.Len() == 0 {
		return nil
	}
	var channels []struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if common.MemoryCacheEnabled {
		for _, channelId := range channelIds.Items() {
			if cacheChannel, err := CacheGetChannel(channelId); err == nil {
				channels = append(channels, struct {
					Id   int    `gorm:"column:id"`
					Name string `gorm:"column:name"`
				}{
					Id:   channelId,
					Name: cacheChannel.Name,
				})
			}
		}
	} else {
		if err := DB.Table("channels").Select("id, name").Where("id IN ?", channelIds.Items()).Find(&channels).Error; err != nil {
			return err
		}
	}
	channelMap := make(map[int]string, len(channels))
	for _, channel := range channels {
		channelMap[channel.Id] = channel.Name
	}
	for i := range logs {
		logs[i].ChannelName = channelMap[logs[i].ChannelId]
	}
	return nil
}

const (
	// adminUserLogExportMaxRows is the simple (slim) usage-log export cap.
	adminUserLogExportMaxRows = 5000000
	// adminUserLogDetailedExportMaxRows is the complex (detailed) usage-log export cap.
	adminUserLogDetailedExportMaxRows = 1000000
)

// usageLogExportMaxRows resolves the export cap. An explicit maxRows wins.
// Otherwise a complex admin export stays at 1,000,000 rows, and a simple export uses 5,000,000.
func usageLogExportMaxRows(f LogListFilter, maxRows int) int {
	if maxRows > 0 {
		return maxRows
	}
	if f.ForAdmin && f.Detailed {
		return adminUserLogDetailedExportMaxRows
	}
	return adminUserLogExportMaxRows
}

// usageLogExportColumns are the only log fields needed to build the slim Excel export.
const usageLogExportColumns = "logs.created_at, logs.model_name, logs.token_name, logs.prompt_tokens, logs.completion_tokens, logs.quota, logs.other"

// usageLogDetailedExportColumns returns every field needed for an admin detailed export.
// Group quoting is resolved at call time because InitColumnNames runs after package init.
func usageLogDetailedExportColumns() string {
	return "logs.id, logs.user_id, logs.created_at, logs.type, logs.content, logs.username, logs.token_name, logs.model_name, logs.quota, logs.prompt_tokens, logs.completion_tokens, logs.use_time, logs.is_stream, logs.channel_id, logs." + logGroupCol + ", logs.ip, logs.request_id, logs.upstream_request_id, logs.other"
}

// LogListFilter describes list/export query filters for usage logs.
type LogListFilter struct {
	UserId         int
	LogType        int
	StartTimestamp int64
	EndTimestamp   int64
	ModelName      string
	Username       string
	TokenName      string
	ChannelId      int
	Group          string
	RequestId      string
	ForAdmin       bool
	// Detailed selects the full admin export columns. It is ignored unless ForAdmin is set.
	Detailed bool
}

func applyLogListFilters(tx *gorm.DB, f LogListFilter) (*gorm.DB, error) {
	if f.UserId > 0 {
		if f.LogType == LogTypeUnknown {
			tx = tx.Where("logs.user_id = ?", f.UserId)
		} else {
			tx = tx.Where("logs.user_id = ? AND logs.type = ?", f.UserId, f.LogType)
		}
	} else if f.LogType != LogTypeUnknown {
		tx = tx.Where("logs.type = ?", f.LogType)
	}

	if f.ModelName != "" {
		if f.ForAdmin {
			tx = tx.Where("logs.model_name LIKE ?", f.ModelName)
		} else {
			modelNamePattern, err := sanitizeLikePattern(f.ModelName)
			if err != nil {
				return nil, err
			}
			tx = tx.Where("logs.model_name LIKE ? ESCAPE '!'", modelNamePattern)
		}
	}
	if f.Username != "" {
		tx = tx.Where("logs.username = ?", f.Username)
	}
	if f.TokenName != "" {
		tx = tx.Where("logs.token_name = ?", f.TokenName)
	}
	if f.RequestId != "" {
		tx = tx.Where("logs.request_id = ?", f.RequestId)
	}
	if f.StartTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", f.StartTimestamp)
	}
	if f.EndTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", f.EndTimestamp)
	}
	if f.ChannelId != 0 {
		tx = tx.Where("logs.channel_id = ?", f.ChannelId)
	}
	if f.Group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", f.Group)
	}
	return tx, nil
}

// GetLogsForExport returns logs matching filters up to maxRows (ordered by id desc).
// maxRows <= 0 selects the simple-log cap, or the complex-log cap for an admin detailed export.
func GetLogsForExport(ctx context.Context, f LogListFilter, maxRows int) (logs []*Log, total int64, err error) {
	maxRows = usageLogExportMaxRows(f, maxRows)
	tx := LOG_DB.Model(&Log{})
	tx, err = applyLogListFilters(tx, f)
	if err != nil {
		return nil, 0, err
	}
	logger.LogInfo(ctx, "usage log export stage=count begin")
	countStarted := time.Now()
	if err = tx.Count(&total).Error; err != nil {
		logUsageExportStage(ctx, "count", 0, time.Since(countStarted))
		common.SysError("failed to count logs for export: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}
	logUsageExportStage(ctx, "count", total, time.Since(countStarted))
	if total > int64(maxRows) {
		return nil, total, fmt.Errorf("记录数超过导出上限 %d 条，请缩小筛选范围", maxRows)
	}
	logger.LogInfo(ctx, "usage log export stage=query begin")
	queryStarted := time.Now()
	columns := usageLogExportColumns
	detailed := f.ForAdmin && f.Detailed
	if detailed {
		columns = usageLogDetailedExportColumns()
	}
	err = tx.Select(columns).Order("logs.id desc").Limit(maxRows).Find(&logs).Error
	logUsageExportStage(ctx, "query", int64(len(logs)), time.Since(queryStarted))
	if err != nil {
		common.SysError("failed to query logs for export: " + err.Error())
		return nil, total, errors.New("查询日志失败")
	}
	if detailed {
		if err = fillLogChannelNames(logs); err != nil {
			return nil, total, err
		}
	}
	return logs, total, nil
}

// AdminUserMonthRangeSeconds returns inclusive unix seconds for the calendar month in loc.
func AdminUserMonthRangeSeconds(year, month int, loc *time.Location) (startSec, endSec int64, err error) {
	if loc == nil {
		loc = time.UTC
	}
	if year < 1970 || year > 9999 || month < 1 || month > 12 {
		return 0, 0, errors.New("invalid year or month")
	}
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 1, 0).Add(-time.Nanosecond)
	return start.Unix(), end.Unix(), nil
}

// GetUserConsumeLogsForAdminExport returns consume logs in [startTimestamp, endTimestamp] ordered by id ascending.
func GetUserConsumeLogsForAdminExport(ctx context.Context, userId int, startTimestamp, endTimestamp int64) (logs []*Log, err error) {
	tx := LOG_DB.Where("logs.user_id = ? AND logs.type = ?", userId, LogTypeConsume).
		Where("logs.created_at >= ? AND logs.created_at <= ?", startTimestamp, endTimestamp)
	var total int64
	logger.LogInfo(ctx, "usage log export stage=count begin")
	countStarted := time.Now()
	if err = tx.Model(&Log{}).Count(&total).Error; err != nil {
		logUsageExportStage(ctx, "count", 0, time.Since(countStarted))
		return nil, err
	}
	logUsageExportStage(ctx, "count", total, time.Since(countStarted))
	if total > adminUserLogExportMaxRows {
		return nil, fmt.Errorf("记录数超过导出上限 %d 条，请缩小时间范围", adminUserLogExportMaxRows)
	}
	logger.LogInfo(ctx, "usage log export stage=query begin")
	queryStarted := time.Now()
	err = tx.Select(usageLogExportColumns).Order("logs.id asc").Find(&logs).Error
	logUsageExportStage(ctx, "query", int64(len(logs)), time.Since(queryStarted))
	if err != nil {
		return nil, err
	}
	return logs, nil
}

func logUsageExportStage(ctx context.Context, stage string, rows int64, elapsed time.Duration) {
	logger.LogInfo(ctx, fmt.Sprintf("usage log export stage=%s rows=%d elapsed=%s", stage, rows, elapsed.Round(time.Millisecond)))
	RecordUsageExportStage(ctx, stage, elapsed)
}

type usageExportTimingKey struct{}

type usageExportStageSample struct {
	stage   string
	elapsed time.Duration
}

type usageExportTiming struct {
	mu      sync.Mutex
	samples []usageExportStageSample
}

// NewUsageExportTimingContext collects per-stage export durations for a summary line.
func NewUsageExportTimingContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, usageExportTimingKey{}, &usageExportTiming{})
}

// RecordUsageExportStage keeps one finished stage so the export summary can list it.
func RecordUsageExportStage(ctx context.Context, stage string, elapsed time.Duration) {
	if ctx == nil || stage == "" || stage == "done" {
		return
	}
	timing, _ := ctx.Value(usageExportTimingKey{}).(*usageExportTiming)
	if timing == nil {
		return
	}
	timing.mu.Lock()
	timing.samples = append(timing.samples, usageExportStageSample{stage: stage, elapsed: elapsed})
	timing.mu.Unlock()
}

// FormatUsageExportTiming renders total time and each finished stage on one line.
func FormatUsageExportTiming(ctx context.Context, total time.Duration) string {
	summary := fmt.Sprintf("usage log export summary total=%s", total.Round(time.Millisecond))
	if ctx == nil {
		return summary
	}
	timing, _ := ctx.Value(usageExportTimingKey{}).(*usageExportTiming)
	if timing == nil {
		return summary
	}
	timing.mu.Lock()
	defer timing.mu.Unlock()
	for _, sample := range timing.samples {
		summary += fmt.Sprintf(" %s=%s", sample.stage, sample.elapsed.Round(time.Millisecond))
	}
	return summary
}

type AdminUserMonthLogTypeAgg struct {
	Type     int   `json:"type" gorm:"column:type"`
	Cnt      int64 `json:"cnt" gorm:"column:cnt"`
	QuotaSum int64 `json:"quota_sum" gorm:"column:quota_sum"`
}

func GetUserLogTypeAggregatesForRange(userId int, startTimestamp, endTimestamp int64) (rows []AdminUserMonthLogTypeAgg, err error) {
	err = LOG_DB.Model(&Log{}).
		Select("type, COUNT(*) AS cnt, COALESCE(SUM(quota), 0) AS quota_sum").
		Where("user_id = ? AND created_at >= ? AND created_at <= ?", userId, startTimestamp, endTimestamp).
		Group("type").
		Scan(&rows).Error
	return rows, err
}

type AdminUserMonthModelAgg struct {
	ModelName     string `json:"model_name" gorm:"column:model_name"`
	Cnt           int64  `json:"cnt" gorm:"column:cnt"`
	QuotaSum      int64  `json:"quota_sum" gorm:"column:quota_sum"`
	PromptSum     int64  `json:"prompt_sum" gorm:"column:prompt_sum"`
	CompletionSum int64  `json:"completion_sum" gorm:"column:completion_sum"`
}

func GetUserConsumeSummaryByModelForRange(userId int, startTimestamp, endTimestamp int64) (rows []AdminUserMonthModelAgg, err error) {
	err = LOG_DB.Model(&Log{}).
		Select("model_name, COUNT(*) AS cnt, COALESCE(SUM(quota), 0) AS quota_sum, COALESCE(SUM(prompt_tokens), 0) AS prompt_sum, COALESCE(SUM(completion_tokens), 0) AS completion_sum").
		Where("user_id = ? AND type = ? AND created_at >= ? AND created_at <= ?", userId, LogTypeConsume, startTimestamp, endTimestamp).
		Group("model_name").
		Scan(&rows).Error
	return rows, err
}

const logSearchCountLimit = 10000

func GetUserLogs(userId int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, group string, requestId string, upstreamRequestId string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB.Where("logs.user_id = ?", userId)
	} else {
		tx = LOG_DB.Where("logs.user_id = ? and logs.type = ?", userId, logType)
	}

	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", modelName); err != nil {
		return nil, 0, err
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError("failed to count user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		common.SysError("failed to search user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}

	formatUserLogs(logs, startIdx)
	return logs, total, err
}

type Stat struct {
	Quota int `json:"quota"`
	Rpm   int `json:"rpm"`
	Tpm   int `json:"tpm"`
}

// ConsumptionAggregate summarizes consume logs for a channel (optionally scoped to one user).
type ConsumptionAggregate struct {
	Quota            int64 `json:"quota"`
	RequestCount     int64 `json:"request_count"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
}

const maxConsumptionRangeSeconds = 366 * 24 * 3600

func SumChannelConsumption(channelId int, userId int, username string, startTimestamp, endTimestamp int64) (ConsumptionAggregate, error) {
	var agg ConsumptionAggregate
	if channelId <= 0 {
		return agg, errors.New("invalid channel id")
	}
	if startTimestamp <= 0 || endTimestamp <= 0 {
		return agg, errors.New("invalid time range")
	}
	if endTimestamp < startTimestamp {
		return agg, errors.New("end_timestamp must be greater than or equal to start_timestamp")
	}
	if endTimestamp-startTimestamp > maxConsumptionRangeSeconds {
		return agg, fmt.Errorf("time range cannot exceed %d days", maxConsumptionRangeSeconds/(24*3600))
	}

	tx := LOG_DB.Model(&Log{}).
		Where("type = ?", LogTypeConsume).
		Where("channel_id = ?", channelId)
	if userId > 0 {
		tx = tx.Where("user_id = ?", userId)
	} else if username != "" {
		tx = tx.Where("username = ?", username)
	}
	tx = tx.Where("created_at >= ?", startTimestamp).Where("created_at <= ?", endTimestamp)

	err := tx.Select(
		"COALESCE(SUM(quota), 0) AS quota",
		"COUNT(*) AS request_count",
		"COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens",
		"COALESCE(SUM(completion_tokens), 0) AS completion_tokens",
	).Scan(&agg).Error
	if err != nil {
		common.SysError("failed to sum channel consumption: " + err.Error())
		return agg, errors.New("查询渠道消费统计失败")
	}
	return agg, nil
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int, group string) (stat Stat, err error) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(quota), 0) quota")

	// 为rpm和tpm创建单独的查询
	rpmTpmQuery := LOG_DB.Table("logs").Select("count(*) rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) tpm")

	if tx, err = applyExplicitLogTextFilter(tx, "username", username); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "username", username); err != nil {
		return stat, err
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
		rpmTpmQuery = rpmTpmQuery.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "model_name", modelName); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "model_name", modelName); err != nil {
		return stat, err
	}
	if channel != 0 {
		tx = tx.Where("channel_id = ?", channel)
		rpmTpmQuery = rpmTpmQuery.Where("channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where(logGroupCol+" = ?", group)
		rpmTpmQuery = rpmTpmQuery.Where(logGroupCol+" = ?", group)
	}

	tx = tx.Where("type = ?", LogTypeConsume)
	rpmTpmQuery = rpmTpmQuery.Where("type = ?", LogTypeConsume)

	// 只统计最近60秒的rpm和tpm
	rpmTpmQuery = rpmTpmQuery.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix())

	// 执行查询
	if err := tx.Scan(&stat).Error; err != nil {
		common.SysError("failed to query log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	if err := rpmTpmQuery.Scan(&stat).Error; err != nil {
		common.SysError("failed to query rpm/tpm stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}

	return stat, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func CountOldLog(ctx context.Context, targetTimestamp int64) (int64, error) {
	var total int64
	if err := LOG_DB.WithContext(ctx).Model(&Log{}).Where("created_at < ?", targetTimestamp).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func DeleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if nil != ctx.Err() {
		return 0, ctx.Err()
	}

	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse DELETE is a heavy mutation that rewrites data parts, so
		// per-batch mutations would be pathologically slow. Remove all matching
		// rows in a single synchronous mutation regardless of limit; the reported
		// count lets the caller's progress loop complete in one pass.
		total, err := CountOldLog(ctx, targetTimestamp)
		if err != nil {
			return 0, err
		}
		if total == 0 {
			return 0, nil
		}
		if err := LOG_DB.WithContext(ctx).Exec(
			"ALTER TABLE logs DELETE WHERE created_at < ? SETTINGS mutations_sync = 1",
			targetTimestamp,
		).Error; err != nil {
			return 0, err
		}
		return total, nil
	}

	result := LOG_DB.WithContext(ctx).Where("created_at < ?", targetTimestamp).Limit(limit).Delete(&Log{})
	if nil != result.Error {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}
