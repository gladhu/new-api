package model

import (
	"sort"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const channelSpeedSeriesLimit = 8

// ChannelSpeedHour is one hour of relay latency for a model on one channel.
// TTFT and per-token time are ratios of these sums, computed when the chart is read.
type ChannelSpeedHour struct {
	Id           int    `json:"id" gorm:"primaryKey"`
	ModelName    string `json:"model_name" gorm:"size:128;uniqueIndex:idx_channel_speed_model_channel_bucket,priority:1"`
	ChannelId    int    `json:"channel_id" gorm:"uniqueIndex:idx_channel_speed_model_channel_bucket,priority:2"`
	BucketTs     int64  `json:"bucket_ts" gorm:"uniqueIndex:idx_channel_speed_model_channel_bucket,priority:3;index:idx_channel_speed_bucket_ts"`
	RequestCount int64  `json:"request_count" gorm:"default:0"`
	TtftSumMs    int64  `json:"ttft_sum_ms" gorm:"default:0"`
	TtftCount    int64  `json:"ttft_count" gorm:"default:0"`
	OutputTokens int64  `json:"output_tokens" gorm:"default:0"`
	GenerationMs int64  `json:"generation_ms" gorm:"default:0"`
}

func (ChannelSpeedHour) TableName() string {
	return "channel_speed_hours"
}

// SpeedModel is one model's token total, used to pick the chart's top models.
type SpeedModel struct {
	ModelName string `json:"model_name" gorm:"column:model_name"`
	TokenUsed int64  `json:"token_used" gorm:"column:token_used"`
}

// ChannelSpeedPoint is one hour's summed counters. A zero denominator is not a latency.
type ChannelSpeedPoint struct {
	CreatedAt    int64 `json:"created_at"`
	RequestCount int64 `json:"request_count"`
	TtftSumMs    int64 `json:"ttft_sum_ms"`
	TtftCount    int64 `json:"ttft_count"`
	OutputTokens int64 `json:"output_tokens"`
	GenerationMs int64 `json:"generation_ms"`
}

// ChannelSpeedChannel is one channel's hourly sums. RequestCount ranks the channel for the day.
type ChannelSpeedChannel struct {
	ChannelID    int                 `json:"channel_id"`
	ChannelName  string              `json:"channel_name"`
	RequestCount int64               `json:"request_count"`
	Points       []ChannelSpeedPoint `json:"points"`
}

// ChannelSpeedSeries is the hourly series for one model.
// Points always cover every channel. Channels is the top channelSpeedSeriesLimit channels by calls.
// Other is the remaining channels merged together.
type ChannelSpeedSeries struct {
	Points   []ChannelSpeedPoint   `json:"points"`
	Channels []ChannelSpeedChannel `json:"channels,omitempty"`
	Other    *ChannelSpeedChannel  `json:"other,omitempty"`
}

func UpsertChannelSpeedHour(row *ChannelSpeedHour) error {
	if row == nil || row.RequestCount == 0 || row.ModelName == "" || row.ChannelId <= 0 {
		return nil
	}
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "model_name"},
			{Name: "channel_id"},
			{Name: "bucket_ts"},
		},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"request_count": gorm.Expr("channel_speed_hours.request_count + ?", row.RequestCount),
			"ttft_sum_ms":   gorm.Expr("channel_speed_hours.ttft_sum_ms + ?", row.TtftSumMs),
			"ttft_count":    gorm.Expr("channel_speed_hours.ttft_count + ?", row.TtftCount),
			"output_tokens": gorm.Expr("channel_speed_hours.output_tokens + ?", row.OutputTokens),
			"generation_ms": gorm.Expr("channel_speed_hours.generation_ms + ?", row.GenerationMs),
		}),
	}).Create(row).Error
}

func ListChannelSpeedHours(modelName string, startTs int64, endTs int64) ([]ChannelSpeedHour, error) {
	rows := make([]ChannelSpeedHour, 0)
	if modelName == "" {
		return rows, nil
	}
	err := DB.Where("model_name = ? AND bucket_ts >= ? AND bucket_ts <= ?", modelName, startTs, endTs).
		Find(&rows).Error
	return rows, err
}

func DeleteChannelSpeedBefore(cutoffTs int64) error {
	if cutoffTs <= 0 {
		return nil
	}
	return DB.Where("bucket_ts < ?", cutoffTs).Delete(&ChannelSpeedHour{}).Error
}

// GetSpeedModels returns the models with the most tokens in the window.
// The ranking is global: it does not follow the dashboard username filter.
func GetSpeedModels(startTime int64, endTime int64, limit int) ([]SpeedModel, error) {
	if limit <= 0 {
		limit = 5
	}
	rows := make([]SpeedModel, 0)
	err := DB.Model(&QuotaData{}).
		Where("created_at >= ? AND created_at <= ?", startTime, endTime).
		Where("model_name <> ?", "").
		Select("model_name, COALESCE(SUM(token_used), 0) AS token_used").
		Group("model_name").
		Having("SUM(token_used) > 0").
		Order("SUM(token_used) DESC, model_name ASC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// AggregateChannelSpeed sums hour rows. byChannel also returns the busiest channels
// and merges the rest into Other. Points always include every channel.
func AggregateChannelSpeed(rows []ChannelSpeedHour, byChannel bool) (*ChannelSpeedSeries, error) {
	allHours := make(map[int64]ChannelSpeedPoint)
	for _, row := range rows {
		addSpeedPoint(allHours, row.BucketTs, row)
	}
	result := &ChannelSpeedSeries{Points: speedPointsFromMap(allHours)}
	if !byChannel {
		return result, nil
	}

	type channelAcc struct {
		id       int
		requests int64
		hours    map[int64]ChannelSpeedPoint
	}
	channels := make(map[int]*channelAcc)
	for _, row := range rows {
		acc := channels[row.ChannelId]
		if acc == nil {
			acc = &channelAcc{id: row.ChannelId, hours: make(map[int64]ChannelSpeedPoint)}
			channels[row.ChannelId] = acc
		}
		acc.requests += row.RequestCount
		addSpeedPoint(acc.hours, row.BucketTs, row)
	}

	ranked := make([]*channelAcc, 0, len(channels))
	for _, acc := range channels {
		if acc.requests <= 0 {
			continue
		}
		ranked = append(ranked, acc)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].requests != ranked[j].requests {
			return ranked[i].requests > ranked[j].requests
		}
		return ranked[i].id < ranked[j].id
	})

	shown := ranked
	var rest []*channelAcc
	if len(ranked) > channelSpeedSeriesLimit {
		shown = ranked[:channelSpeedSeriesLimit]
		rest = ranked[channelSpeedSeriesLimit:]
	}

	ids := make([]int, 0, len(shown))
	for _, acc := range shown {
		if acc.id > 0 {
			ids = append(ids, acc.id)
		}
	}
	names, err := cacheHitChannelNames(ids)
	if err != nil {
		return nil, err
	}

	result.Channels = make([]ChannelSpeedChannel, 0, len(shown))
	for _, acc := range shown {
		result.Channels = append(result.Channels, ChannelSpeedChannel{
			ChannelID:    acc.id,
			ChannelName:  names[acc.id],
			RequestCount: acc.requests,
			Points:       speedPointsFromMap(acc.hours),
		})
	}
	if len(rest) > 0 {
		otherHours := make(map[int64]ChannelSpeedPoint)
		var otherRequests int64
		for _, acc := range rest {
			otherRequests += acc.requests
			for ts, point := range acc.hours {
				merged := otherHours[ts]
				merged.CreatedAt = ts
				merged.RequestCount += point.RequestCount
				merged.TtftSumMs += point.TtftSumMs
				merged.TtftCount += point.TtftCount
				merged.OutputTokens += point.OutputTokens
				merged.GenerationMs += point.GenerationMs
				otherHours[ts] = merged
			}
		}
		result.Other = &ChannelSpeedChannel{
			RequestCount: otherRequests,
			Points:       speedPointsFromMap(otherHours),
		}
	}
	return result, nil
}

func addSpeedPoint(hours map[int64]ChannelSpeedPoint, bucket int64, row ChannelSpeedHour) {
	point := hours[bucket]
	point.CreatedAt = bucket
	point.RequestCount += row.RequestCount
	point.TtftSumMs += row.TtftSumMs
	point.TtftCount += row.TtftCount
	point.OutputTokens += row.OutputTokens
	point.GenerationMs += row.GenerationMs
	hours[bucket] = point
}

func speedPointsFromMap(hours map[int64]ChannelSpeedPoint) []ChannelSpeedPoint {
	points := make([]ChannelSpeedPoint, 0, len(hours))
	for _, point := range hours {
		points = append(points, point)
	}
	sort.Slice(points, func(i, j int) bool {
		return points[i].CreatedAt < points[j].CreatedAt
	})
	return points
}
