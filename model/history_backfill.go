package model

import (
	"math"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	historyBackfillSpeed = "speed"
	historyBackfillCache = "cache"
)

// HistoryBackfill remembers that one model-hour was already read from logs.
// The chart can then use the stored hourly sums on later views.
type HistoryBackfill struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	Kind      string `json:"kind" gorm:"size:16;uniqueIndex:idx_hist_backfill,priority:1"`
	ModelName string `json:"model_name" gorm:"size:128;uniqueIndex:idx_hist_backfill,priority:2"`
	BucketTs  int64  `json:"bucket_ts" gorm:"uniqueIndex:idx_hist_backfill,priority:3"`
}

func (HistoryBackfill) TableName() string {
	return "history_backfills"
}

var historyGate sync.Mutex
var historyLocks = map[string]*sync.Mutex{}

func lockHistory(kind string, modelName string) func() {
	key := kind + "\x00" + modelName
	historyGate.Lock()
	mu := historyLocks[key]
	if mu == nil {
		mu = &sync.Mutex{}
		historyLocks[key] = mu
	}
	historyGate.Unlock()
	mu.Lock()
	return mu.Unlock
}

// EnsureChannelSpeedHistory fills TTFT and per-token time for completed hours
// that the live counter did not record. Each model-hour is scanned from logs once.
func EnsureChannelSpeedHistory(modelName string, startTs int64, endTs int64) error {
	return ensureHistory(historyBackfillSpeed, modelName, startTs, endTs)
}

// EnsureCacheHitHistory fills cache read and prompt sums for completed hours
// whose quota rows were written before those columns were recorded.
func EnsureCacheHitHistory(modelName string, startTs int64, endTs int64) error {
	return ensureHistory(historyBackfillCache, modelName, startTs, endTs)
}

func ensureHistory(kind string, modelName string, startTs int64, endTs int64) error {
	if modelName == "" || endTs < startTs {
		return nil
	}
	unlock := lockHistory(kind, modelName)
	defer unlock()

	hours, err := unmarkedHistoryHours(kind, modelName, startTs, endTs)
	if err != nil || len(hours) == 0 {
		return err
	}
	switch kind {
	case historyBackfillSpeed:
		err = backfillChannelSpeed(modelName, hours)
	case historyBackfillCache:
		err = backfillCacheHit(modelName, hours)
	}
	if err != nil {
		return err
	}
	return markHistoryHours(kind, modelName, hours)
}

func unmarkedHistoryHours(kind string, modelName string, startTs int64, endTs int64) ([]int64, error) {
	current := timeHour(common.GetTimestamp())
	hours := make([]int64, 0)
	for bucket := timeHour(startTs); bucket <= endTs && bucket < current; bucket += 3600 {
		if bucket < startTs {
			continue
		}
		hours = append(hours, bucket)
	}
	if len(hours) == 0 {
		return nil, nil
	}
	var marked []int64
	err := DB.Model(&HistoryBackfill{}).
		Where("kind = ? AND model_name = ? AND bucket_ts IN ?", kind, modelName, hours).
		Pluck("bucket_ts", &marked).Error
	if err != nil {
		return nil, err
	}
	done := make(map[int64]struct{}, len(marked))
	for _, bucket := range marked {
		done[bucket] = struct{}{}
	}
	pending := make([]int64, 0, len(hours))
	for _, bucket := range hours {
		if _, ok := done[bucket]; ok {
			continue
		}
		pending = append(pending, bucket)
	}
	return pending, nil
}

func markHistoryHours(kind string, modelName string, hours []int64) error {
	rows := make([]HistoryBackfill, 0, len(hours))
	for _, bucket := range hours {
		rows = append(rows, HistoryBackfill{Kind: kind, ModelName: modelName, BucketTs: bucket})
	}
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "kind"},
			{Name: "model_name"},
			{Name: "bucket_ts"},
		},
		DoNothing: true,
	}).CreateInBatches(&rows, 200).Error
}

func timeHour(ts int64) int64 {
	if ts < 0 {
		return 0
	}
	return ts - ts%3600
}

type historyLog struct {
	CreatedAt        int64
	UserId           int
	Username         string
	Group            string
	TokenId          int
	ChannelId        int
	PromptTokens     int
	CompletionTokens int
	UseTime          int
	IsStream         bool
	Other            string
}

func scanHistoryLogs(modelName string, hours []int64, visit func(historyLog)) error {
	if len(hours) == 0 {
		return nil
	}
	pending := make(map[int64]struct{}, len(hours))
	minHour := hours[0]
	maxHour := hours[0]
	for _, bucket := range hours {
		pending[bucket] = struct{}{}
		if bucket < minHour {
			minHour = bucket
		}
		if bucket > maxHour {
			maxHour = bucket
		}
	}
	var batch []Log
	return DB.Model(&Log{}).
		Select("id", "created_at", "user_id", "username", commonGroupCol, "token_id", "channel_id", "prompt_tokens", "completion_tokens", "use_time", "is_stream", "other").
		Where("type = ? AND model_name = ? AND created_at >= ? AND created_at <= ?", LogTypeConsume, modelName, minHour, maxHour+3599).
		FindInBatches(&batch, 1000, func(tx *gorm.DB, _ int) error {
			for i := range batch {
				row := batch[i]
				bucket := timeHour(row.CreatedAt)
				if _, ok := pending[bucket]; !ok {
					continue
				}
				visit(historyLog{
					CreatedAt:        row.CreatedAt,
					UserId:           row.UserId,
					Username:         row.Username,
					Group:            row.Group,
					TokenId:          row.TokenId,
					ChannelId:        row.ChannelId,
					PromptTokens:     row.PromptTokens,
					CompletionTokens: row.CompletionTokens,
					UseTime:          row.UseTime,
					IsStream:         row.IsStream,
					Other:            row.Other,
				})
			}
			return nil
		}).Error
}

func backfillChannelSpeed(modelName string, hours []int64) error {
	type acc struct {
		requests int64
		ttftSum  int64
		ttftN    int64
		output   int64
		genMs    int64
	}
	totals := make(map[int]map[int64]*acc)
	err := scanHistoryLogs(modelName, hours, func(row historyLog) {
		if row.ChannelId <= 0 {
			return
		}
		bucket := timeHour(row.CreatedAt)
		byHour := totals[row.ChannelId]
		if byHour == nil {
			byHour = make(map[int64]*acc)
			totals[row.ChannelId] = byHour
		}
		item := byHour[bucket]
		if item == nil {
			item = &acc{}
			byHour[bucket] = item
		}
		item.requests++
		if !row.IsStream {
			return
		}
		frt := otherFRT(row.Other)
		if frt <= 0 {
			return
		}
		item.ttftSum += frt
		item.ttftN++
		genMs := int64(row.UseTime)*1000 - frt
		if row.CompletionTokens > 0 && genMs > 0 {
			item.output += int64(row.CompletionTokens)
			item.genMs += genMs
		}
	})
	if err != nil {
		return err
	}
	rows := make([]ChannelSpeedHour, 0)
	for channelID, byHour := range totals {
		for bucket, item := range byHour {
			if item.requests == 0 {
				continue
			}
			rows = append(rows, ChannelSpeedHour{
				ModelName:    modelName,
				ChannelId:    channelID,
				BucketTs:     bucket,
				RequestCount: item.requests,
				TtftSumMs:    item.ttftSum,
				TtftCount:    item.ttftN,
				OutputTokens: item.output,
				GenerationMs: item.genMs,
			})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "model_name"},
			{Name: "channel_id"},
			{Name: "bucket_ts"},
		},
		DoNothing: true,
	}).CreateInBatches(&rows, 200).Error
}

type cacheHistoryKey struct {
	user     int
	username string
	group    string
	token    int
	channel  int
	hour     int64
}

func backfillCacheHit(modelName string, hours []int64) error {
	var quotaRows []QuotaData
	err := DB.Where("model_name = ? AND created_at IN ?", modelName, hours).Find(&quotaRows).Error
	if err != nil {
		return err
	}
	grouped := make(map[cacheHistoryKey][]QuotaData)
	for _, row := range quotaRows {
		key := cacheHistoryKey{
			user: row.UserID, username: row.Username, group: row.UseGroup,
			token: row.TokenID, channel: row.ChannelID, hour: row.CreatedAt,
		}
		grouped[key] = append(grouped[key], row)
	}
	type sums struct {
		read   int64
		prompt int64
	}
	fromLogs := make(map[cacheHistoryKey]sums)
	err = scanHistoryLogs(modelName, hours, func(row historyLog) {
		if row.PromptTokens <= 0 && otherCacheTokens(row.Other) <= 0 {
			return
		}
		key := cacheHistoryKey{
			user: row.UserId, username: row.Username, group: row.Group,
			token: row.TokenId, channel: row.ChannelId, hour: timeHour(row.CreatedAt),
		}
		item := fromLogs[key]
		if row.PromptTokens > 0 {
			item.prompt += int64(row.PromptTokens)
		}
		if read := otherCacheTokens(row.Other); read > 0 {
			item.read += int64(read)
		}
		fromLogs[key] = item
	})
	if err != nil {
		return err
	}
	for key, item := range fromLogs {
		rows := grouped[key]
		if len(rows) == 0 || item.prompt <= 0 && item.read <= 0 {
			continue
		}
		target := rows[0]
		recorded := false
		for _, row := range rows {
			if row.CachePromptTokens > 0 {
				recorded = true
			}
			if row.Id < target.Id {
				target = row
			}
		}
		if recorded {
			continue
		}
		err = DB.Model(&QuotaData{}).
			Where("id = ? AND cache_prompt_tokens = 0", target.Id).
			Updates(map[string]interface{}{
				"cache_read_tokens":   clampHistoryInt(item.read),
				"cache_prompt_tokens": clampHistoryInt(item.prompt),
			}).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func otherFRT(other string) int64 {
	value, ok := otherNumber(other, "frt")
	if !ok || value <= 0 {
		return 0
	}
	return value
}

func otherCacheTokens(other string) int64 {
	value, ok := otherNumber(other, "cache_tokens")
	if !ok || value <= 0 {
		return 0
	}
	return value
}

func otherNumber(other string, key string) (int64, bool) {
	if other == "" {
		return 0, false
	}
	parsed, err := common.StrToMap(other)
	if err != nil {
		return 0, false
	}
	switch n := parsed[key].(type) {
	case float64:
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	default:
		return 0, false
	}
}

func clampHistoryInt(value int64) int {
	if value > math.MaxInt32 {
		return math.MaxInt32
	}
	if value < 0 {
		return 0
	}
	return int(value)
}
