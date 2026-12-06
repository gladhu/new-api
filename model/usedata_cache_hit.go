package model

import (
	"sort"

	"gorm.io/gorm"
)

const cacheHitChannelLimit = 5

// CacheHitModel is one model's prompt-token total for the cache-hit ranking.
// PromptTokens counts only requests that recorded a cache-read value, including explicit zeros.
type CacheHitModel struct {
	ModelName    string `json:"model_name" gorm:"column:model_name"`
	PromptTokens int64  `json:"prompt_tokens" gorm:"column:prompt_tokens"`
}

// CacheHitPoint is one hour's summed cache read and prompt tokens.
// The hit rate is cache_read_tokens / prompt_tokens after summing. A zero prompt total is not a rate.
type CacheHitPoint struct {
	CreatedAt       int64 `json:"created_at" gorm:"column:created_at"`
	CacheReadTokens int64 `json:"cache_read_tokens" gorm:"column:cache_read_tokens"`
	PromptTokens    int64 `json:"prompt_tokens" gorm:"column:prompt_tokens"`
}

// CacheHitChannel is one channel's hourly sums. PromptTokens is the day total used to rank channels.
type CacheHitChannel struct {
	ChannelID    int             `json:"channel_id"`
	ChannelName  string          `json:"channel_name"`
	PromptTokens int64           `json:"prompt_tokens"`
	Points       []CacheHitPoint `json:"points"`
}

// CacheHitRate is the hourly series for one model.
// Points always cover every channel. Channels is the top cacheHitChannelLimit channels by prompt tokens.
type CacheHitRate struct {
	Points   []CacheHitPoint   `json:"points"`
	Channels []CacheHitChannel `json:"channels,omitempty"`
}

func cacheHitScope(startTime int64, endTime int64, username string) *gorm.DB {
	tx := DB.Model(&QuotaData{}).
		Where("created_at >= ? AND created_at <= ?", startTime, endTime)
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	return tx
}

// GetCacheHitModels returns the models with the most prompt tokens that were recorded with cache reads.
func GetCacheHitModels(startTime int64, endTime int64, username string, limit int) ([]CacheHitModel, error) {
	if limit <= 0 {
		limit = cacheHitChannelLimit
	}
	rows := make([]CacheHitModel, 0)
	err := cacheHitScope(startTime, endTime, username).
		Where("model_name <> ?", "").
		Select("model_name, COALESCE(SUM(cache_prompt_tokens), 0) AS prompt_tokens").
		Group("model_name").
		Having("SUM(cache_prompt_tokens) > 0").
		Order("SUM(cache_prompt_tokens) DESC, model_name ASC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// GetCacheHitRate returns hourly cache-read and prompt sums for one model.
// byChannel also returns the top channels; Points still includes every channel.
// Completed hours missing cache columns are filled from request logs first.
func GetCacheHitRate(startTime int64, endTime int64, username string, modelName string, byChannel bool) (*CacheHitRate, error) {
	return queryCacheHitRate(startTime, endTime, username, modelName, byChannel, true)
}

// GetStoredCacheHitRate sums the cache columns already stored on quota rows.
// A multi-day chart uses this so the request does not scan a long stretch of logs.
func GetStoredCacheHitRate(startTime int64, endTime int64, username string, modelName string) (*CacheHitRate, error) {
	return queryCacheHitRate(startTime, endTime, username, modelName, false, false)
}

func queryCacheHitRate(startTime int64, endTime int64, username string, modelName string, byChannel bool, backfill bool) (*CacheHitRate, error) {
	if backfill {
		if err := EnsureCacheHitHistory(modelName, startTime, endTime); err != nil {
			return nil, err
		}
	}
	tx := cacheHitScope(startTime, endTime, username).Where("model_name = ?", modelName)
	if !byChannel {
		points, err := scanCacheHitPoints(tx.
			Select("created_at, COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens, COALESCE(SUM(cache_prompt_tokens), 0) AS prompt_tokens").
			Group("created_at").
			Order("created_at ASC"))
		if err != nil {
			return nil, err
		}
		return &CacheHitRate{Points: points}, nil
	}

	type channelHour struct {
		ChannelID       int   `gorm:"column:channel_id"`
		CreatedAt       int64 `gorm:"column:created_at"`
		CacheReadTokens int64 `gorm:"column:cache_read_tokens"`
		PromptTokens    int64 `gorm:"column:prompt_tokens"`
	}
	var rows []channelHour
	err := tx.
		Select("channel_id, created_at, COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens, COALESCE(SUM(cache_prompt_tokens), 0) AS prompt_tokens").
		Group("channel_id, created_at").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	type channelAcc struct {
		id     int
		prompt int64
		hours  map[int64]CacheHitPoint
	}
	channels := make(map[int]*channelAcc)
	allHours := make(map[int64]CacheHitPoint)
	for _, row := range rows {
		acc := channels[row.ChannelID]
		if acc == nil {
			acc = &channelAcc{id: row.ChannelID, hours: make(map[int64]CacheHitPoint)}
			channels[row.ChannelID] = acc
		}
		acc.prompt += row.PromptTokens
		acc.hours[row.CreatedAt] = CacheHitPoint{
			CreatedAt:       row.CreatedAt,
			CacheReadTokens: row.CacheReadTokens,
			PromptTokens:    row.PromptTokens,
		}
		total := allHours[row.CreatedAt]
		total.CreatedAt = row.CreatedAt
		total.CacheReadTokens += row.CacheReadTokens
		total.PromptTokens += row.PromptTokens
		allHours[row.CreatedAt] = total
	}

	ranked := make([]*channelAcc, 0, len(channels))
	for _, acc := range channels {
		if acc.prompt <= 0 {
			continue
		}
		ranked = append(ranked, acc)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].prompt != ranked[j].prompt {
			return ranked[i].prompt > ranked[j].prompt
		}
		return ranked[i].id < ranked[j].id
	})
	if len(ranked) > cacheHitChannelLimit {
		ranked = ranked[:cacheHitChannelLimit]
	}

	ids := make([]int, 0, len(ranked))
	for _, acc := range ranked {
		if acc.id > 0 {
			ids = append(ids, acc.id)
		}
	}
	names, err := cacheHitChannelNames(ids)
	if err != nil {
		return nil, err
	}

	result := &CacheHitRate{
		Points:   cacheHitPointsFromMap(allHours),
		Channels: make([]CacheHitChannel, 0, len(ranked)),
	}
	for _, acc := range ranked {
		result.Channels = append(result.Channels, CacheHitChannel{
			ChannelID:    acc.id,
			ChannelName:  names[acc.id],
			PromptTokens: acc.prompt,
			Points:       cacheHitPointsFromMap(acc.hours),
		})
	}
	return result, nil
}

func scanCacheHitPoints(tx *gorm.DB) ([]CacheHitPoint, error) {
	points := make([]CacheHitPoint, 0)
	if err := tx.Scan(&points).Error; err != nil {
		return nil, err
	}
	return points, nil
}

func cacheHitPointsFromMap(hours map[int64]CacheHitPoint) []CacheHitPoint {
	points := make([]CacheHitPoint, 0, len(hours))
	for _, point := range hours {
		points = append(points, point)
	}
	sort.Slice(points, func(i, j int) bool {
		return points[i].CreatedAt < points[j].CreatedAt
	})
	return points
}

func cacheHitChannelNames(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	var rows []struct {
		Id   int
		Name string
	}
	if err := DB.Table("channels").Select("id, name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		names[row.Id] = row.Name
	}
	return names, nil
}
