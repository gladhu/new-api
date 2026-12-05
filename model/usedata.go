package model

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// QuotaData 柱状图数据
type QuotaData struct {
	Id        int    `json:"id"`
	UserID    int    `json:"user_id" gorm:"index"`
	Username  string `json:"username" gorm:"index:idx_qdt_model_user_name,priority:2;size:64;default:''"`
	ModelName string `json:"model_name" gorm:"index:idx_qdt_model_user_name,priority:1;size:64;default:''"`
	CreatedAt int64  `json:"created_at" gorm:"bigint;index:idx_qdt_created_at,priority:2"`
	UseGroup  string `json:"use_group" gorm:"index;size:64;default:''"`
	TokenID   int    `json:"token_id" gorm:"index;default:0"`
	ChannelID int    `json:"channel_id" gorm:"index;default:0"`
	NodeName  string `json:"node_name" gorm:"index;size:64;default:''"`
	TokenUsed int    `json:"token_used" gorm:"default:0"`
	Count     int    `json:"count" gorm:"default:0"`
	Quota     int    `json:"quota" gorm:"default:0"`
	// PromptTokens/CompletionTokens 只记录新增列之后的数据；TokenUsed 仍是两者之和，历史行只有 TokenUsed。
	PromptTokens     int `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens int `json:"completion_tokens" gorm:"default:0"`
	// CacheReadTokens 是 other.cache_tokens（缓存读取）。
	// CachePromptTokens 是同一批请求记入日志的 prompt_tokens。
	// 命中率 = 两者分别求和后再相除。上线前的行这两列都是 0，不能拿 PromptTokens 当分母，否则会显示成 0%。
	CacheReadTokens   int `json:"cache_read_tokens" gorm:"default:0"`
	CachePromptTokens int `json:"cache_prompt_tokens" gorm:"default:0"`
}

type QuotaDataLogParams struct {
	UserID    int
	Username  string
	ModelName string
	Quota     int
	CreatedAt int64
	TokenUsed int
	UseGroup  string
	TokenID   int
	ChannelID int
	NodeName  string

	PromptTokens     int
	CompletionTokens int

	CacheReadTokens   int
	CachePromptTokens int
}

func UpdateQuotaData() {
	for {
		if common.DataExportEnabled {
			common.SysLog("正在更新数据看板数据...")
			SaveQuotaDataCache()
		}
		time.Sleep(time.Duration(common.DataExportInterval) * time.Minute)
	}
}

var CacheQuotaData = make(map[string]*QuotaData)
var CacheQuotaDataLock = sync.Mutex{}

func logQuotaDataCache(quotaData *QuotaData) {
	key := fmt.Sprintf("%d\x00%s\x00%s\x00%d\x00%s\x00%d\x00%d\x00%s",
		quotaData.UserID,
		quotaData.Username,
		quotaData.ModelName,
		quotaData.CreatedAt,
		quotaData.UseGroup,
		quotaData.TokenID,
		quotaData.ChannelID,
		quotaData.NodeName,
	)
	count := quotaData.Count
	quota := quotaData.Quota
	tokenUsed := quotaData.TokenUsed
	promptTokens := quotaData.PromptTokens
	completionTokens := quotaData.CompletionTokens
	cacheReadTokens := quotaData.CacheReadTokens
	cachePromptTokens := quotaData.CachePromptTokens
	cachedQuotaData, ok := CacheQuotaData[key]
	if ok {
		cachedQuotaData.Count += count
		cachedQuotaData.Quota += quota
		cachedQuotaData.TokenUsed += tokenUsed
		cachedQuotaData.PromptTokens += promptTokens
		cachedQuotaData.CompletionTokens += completionTokens
		cachedQuotaData.CacheReadTokens += cacheReadTokens
		cachedQuotaData.CachePromptTokens += cachePromptTokens
		quotaData = cachedQuotaData
	}
	CacheQuotaData[key] = quotaData
}

func LogQuotaData(params QuotaDataLogParams) {
	// 只精确到小时
	createdAt := params.CreatedAt - (params.CreatedAt % 3600)
	quotaData := &QuotaData{
		UserID:    params.UserID,
		Username:  params.Username,
		ModelName: params.ModelName,
		CreatedAt: createdAt,
		UseGroup:  params.UseGroup,
		TokenID:   params.TokenID,
		ChannelID: params.ChannelID,
		NodeName:  params.NodeName,
		Count:     1,
		Quota:     params.Quota,
		TokenUsed: params.TokenUsed,

		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,

		CacheReadTokens:   params.CacheReadTokens,
		CachePromptTokens: params.CachePromptTokens,
	}

	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	logQuotaDataCache(quotaData)
}

func SaveQuotaDataCache() {
	CacheQuotaDataLock.Lock()
	defer CacheQuotaDataLock.Unlock()
	size := len(CacheQuotaData)
	// 如果缓存中有数据，就保存到数据库中
	// 1. 先查询数据库中是否有数据
	// 2. 如果有数据，就更新数据
	// 3. 如果没有数据，就插入数据
	for _, quotaData := range CacheQuotaData {
		quotaDataDB := &QuotaData{}
		DB.Table("quota_data").
			Where("user_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ?",
				quotaData.UserID, quotaData.Username, quotaData.ModelName, quotaData.CreatedAt, quotaData.UseGroup, quotaData.TokenID, quotaData.ChannelID, quotaData.NodeName).
			First(quotaDataDB)
		if quotaDataDB.Id > 0 {
			//quotaDataDB.Count += quotaData.Count
			//quotaDataDB.Quota += quotaData.Quota
			//DB.Table("quota_data").Save(quotaDataDB)
			increaseQuotaData(quotaData)
		} else {
			DB.Table("quota_data").Create(quotaData)
		}
	}
	CacheQuotaData = make(map[string]*QuotaData)
	common.SysLog(fmt.Sprintf("保存数据看板数据成功，共保存%d条数据", size))
}

func increaseQuotaData(quotaData *QuotaData) {
	err := DB.Table("quota_data").
		Where("user_id = ? and username = ? and model_name = ? and created_at = ? and use_group = ? and token_id = ? and channel_id = ? and node_name = ?",
			quotaData.UserID, quotaData.Username, quotaData.ModelName, quotaData.CreatedAt, quotaData.UseGroup, quotaData.TokenID, quotaData.ChannelID, quotaData.NodeName).
		Updates(map[string]interface{}{
			"count":               gorm.Expr("count + ?", quotaData.Count),
			"quota":               gorm.Expr("quota + ?", quotaData.Quota),
			"token_used":          gorm.Expr("token_used + ?", quotaData.TokenUsed),
			"prompt_tokens":       gorm.Expr("prompt_tokens + ?", quotaData.PromptTokens),
			"completion_tokens":   gorm.Expr("completion_tokens + ?", quotaData.CompletionTokens),
			"cache_read_tokens":   gorm.Expr("cache_read_tokens + ?", quotaData.CacheReadTokens),
			"cache_prompt_tokens": gorm.Expr("cache_prompt_tokens + ?", quotaData.CachePromptTokens),
		}).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("increaseQuotaData error: %s", err))
	}
}

func GetQuotaDataByUsername(username string, startTime int64, endTime int64) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	err = DB.Table("quota_data").
		Select("user_id, username, model_name, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("username = ? and created_at >= ? and created_at <= ?", username, startTime, endTime).
		Group("user_id, username, model_name, created_at").
		Find(&quotaDatas).Error
	return quotaDatas, err
}

func GetQuotaDataByUserId(userId int, startTime int64, endTime int64) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	err = DB.Table("quota_data").
		Select("user_id, username, model_name, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("user_id = ? and created_at >= ? and created_at <= ?", userId, startTime, endTime).
		Group("user_id, username, model_name, created_at").
		Find(&quotaDatas).Error
	return quotaDatas, err
}

func GetQuotaDataGroupByUser(startTime int64, endTime int64) (quotaData []*QuotaData, err error) {
	var quotaDatas []*QuotaData
	err = DB.Table("quota_data").
		Select("username, created_at, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used").
		Where("created_at >= ? and created_at <= ?", startTime, endTime).
		Group("username, created_at").
		Find(&quotaDatas).Error
	return quotaDatas, err
}

func GetAllQuotaDates(startTime int64, endTime int64, username string) (quotaData []*QuotaData, err error) {
	if username != "" {
		return GetQuotaDataByUsername(username, startTime, endTime)
	}
	var quotaDatas []*QuotaData
	// 从quota_data表中查询数据
	// only select model_name, sum(count) as count, sum(quota) as quota, model_name, created_at from quota_data group by model_name, created_at;
	//err = DB.Table("quota_data").Where("created_at >= ? and created_at <= ?", startTime, endTime).Find(&quotaDatas).Error
	err = DB.Table("quota_data").Select("model_name, sum(count) as count, sum(quota) as quota, sum(token_used) as token_used, created_at").Where("created_at >= ? and created_at <= ?", startTime, endTime).Group("model_name, created_at").Find(&quotaDatas).Error
	return quotaDatas, err
}

// HourlyQuotaPoint is one hour's summed usage. CreatedAt is the hour bucket
// already stored on quota_data (unix seconds truncated to the hour).
type HourlyQuotaPoint struct {
	CreatedAt        int64 `json:"created_at"`
	Quota            int   `json:"quota"`
	Count            int   `json:"count"`
	TokenUsed        int   `json:"token_used"`
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
}

// cumulativeModelLimit matches the cache-hit and channel-speed model dropdowns.
const cumulativeModelLimit = 5

// CumulativeModelRanks is the model dropdown for each comparison chart.
// Each list is the five models with the largest positive total of that metric.
// Unit cost uses Tokens: a model with no tokens has no per-token price.
type CumulativeModelRanks struct {
	Quota  []string `json:"quota"`
	Tokens []string `json:"tokens"`
	Count  []string `json:"count"`
}

// CumulativeQuota is the hourly series for the consumption/token/call comparison charts,
// plus the busiest models in the same window.
type CumulativeQuota struct {
	Models CumulativeModelRanks `json:"models"`
	Points []HourlyQuotaPoint   `json:"points"`
}

type cumulativeModelUsage struct {
	ModelName string `gorm:"column:model_name"`
	Quota     int64  `gorm:"column:quota"`
	TokenUsed int64  `gorm:"column:token_used"`
	Count     int64  `gorm:"column:count"`
}

func cumulativeQuotaScope(startTime int64, endTime int64, userID int, username string) *gorm.DB {
	tx := DB.Model(&QuotaData{}).
		Where("created_at >= ? AND created_at <= ?", startTime, endTime)
	if userID > 0 {
		tx = tx.Where("user_id = ?", userID)
	}
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	return tx
}

// GetCumulativeQuotaData returns hourly quota sums for the comparison chart.
// modelName filters the points only. Models is ranked from every model in the window.
func GetCumulativeQuotaData(startTime int64, endTime int64, userID int, username string, modelName string) (*CumulativeQuota, error) {
	usage := make([]cumulativeModelUsage, 0)
	err := cumulativeQuotaScope(startTime, endTime, userID, username).
		Where("model_name <> ?", "").
		Select("model_name, COALESCE(SUM(quota), 0) AS quota, COALESCE(SUM(token_used), 0) AS token_used, COALESCE(SUM(count), 0) AS count").
		Group("model_name").
		Having("SUM(quota) > 0 OR SUM(token_used) > 0 OR SUM(count) > 0").
		Scan(&usage).Error
	if err != nil {
		return nil, err
	}
	models := rankCumulativeModels(usage)

	pointsQuery := cumulativeQuotaScope(startTime, endTime, userID, username)
	if modelName != "" {
		pointsQuery = pointsQuery.Where("model_name = ?", modelName)
	}
	points := make([]HourlyQuotaPoint, 0)
	err = pointsQuery.
		Select("created_at, sum(quota) as quota, COALESCE(sum(count), 0) as count, COALESCE(sum(token_used), 0) as token_used, COALESCE(sum(prompt_tokens), 0) as prompt_tokens, COALESCE(sum(completion_tokens), 0) as completion_tokens").
		Group("created_at").
		Order("created_at asc").
		Scan(&points).Error
	if err != nil {
		return nil, err
	}
	if points == nil {
		points = []HourlyQuotaPoint{}
	}
	return &CumulativeQuota{Models: models, Points: points}, nil
}

func rankCumulativeModels(rows []cumulativeModelUsage) CumulativeModelRanks {
	return CumulativeModelRanks{
		Quota:  rankCumulativeModelNames(rows, func(row cumulativeModelUsage) int64 { return row.Quota }),
		Tokens: rankCumulativeModelNames(rows, func(row cumulativeModelUsage) int64 { return row.TokenUsed }),
		Count:  rankCumulativeModelNames(rows, func(row cumulativeModelUsage) int64 { return row.Count }),
	}
}

func rankCumulativeModelNames(rows []cumulativeModelUsage, value func(cumulativeModelUsage) int64) []string {
	ranked := make([]cumulativeModelUsage, 0, len(rows))
	for _, row := range rows {
		if row.ModelName == "" || value(row) <= 0 {
			continue
		}
		ranked = append(ranked, row)
	}
	sort.Slice(ranked, func(i, j int) bool {
		left := value(ranked[i])
		right := value(ranked[j])
		if left != right {
			return left > right
		}
		return ranked[i].ModelName < ranked[j].ModelName
	})
	if len(ranked) > cumulativeModelLimit {
		ranked = ranked[:cumulativeModelLimit]
	}
	names := make([]string, 0, len(ranked))
	for _, row := range ranked {
		names = append(names, row.ModelName)
	}
	return names
}
