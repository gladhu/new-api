package channelspeed

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
)

type Sample struct {
	Model        string
	ChannelID    int
	HasTtft      bool
	TtftMs       int64
	OutputTokens int64
	GenerationMs int64
}

type speedKey struct {
	model   string
	channel int
	bucket  int64
}

type speedCounters struct {
	requestCount int64
	ttftSumMs    int64
	ttftCount    int64
	outputTokens int64
	generationMs int64
}

type speedBucket struct {
	requestCount atomic.Int64
	ttftSumMs    atomic.Int64
	ttftCount    atomic.Int64
	outputTokens atomic.Int64
	generationMs atomic.Int64
}

var hotBuckets sync.Map

func Init() {
	go flushLoop()
}

func Record(sample Sample) {
	if sample.Model == "" || sample.ChannelID <= 0 {
		return
	}
	key := speedKey{
		model:   sample.Model,
		channel: sample.ChannelID,
		bucket:  hourStart(time.Now().Unix()),
	}
	actual, _ := hotBuckets.LoadOrStore(key, &speedBucket{})
	actual.(*speedBucket).add(sample)
}

func Query(modelName string, startTs int64, endTs int64, byChannel bool) (*model.ChannelSpeedSeries, error) {
	if err := model.EnsureChannelSpeedHistory(modelName, startTs, endTs); err != nil {
		return nil, err
	}
	return queryStored(modelName, startTs, endTs, byChannel)
}

// QueryStored reads hourly sums already on disk. A multi-day chart uses this so
// the request does not scan a long stretch of logs.
func QueryStored(modelName string, startTs int64, endTs int64) (*model.ChannelSpeedSeries, error) {
	return queryStored(modelName, startTs, endTs, false)
}

func queryStored(modelName string, startTs int64, endTs int64, byChannel bool) (*model.ChannelSpeedSeries, error) {
	rows, err := model.ListChannelSpeedHours(modelName, startTs, endTs)
	if err != nil {
		return nil, err
	}
	rows = append(rows, snapshotRows(modelName, startTs, endTs)...)
	return model.AggregateChannelSpeed(rows, byChannel)
}

func (b *speedBucket) add(sample Sample) {
	b.requestCount.Add(1)
	if sample.HasTtft && sample.TtftMs >= 0 {
		b.ttftSumMs.Add(sample.TtftMs)
		b.ttftCount.Add(1)
	}
	// Per-token time starts after the first streamed token. A non-stream response
	// has no first-token split, so its output does not enter this ratio.
	if sample.HasTtft && sample.OutputTokens > 0 && sample.GenerationMs > 0 {
		b.outputTokens.Add(sample.OutputTokens)
		b.generationMs.Add(sample.GenerationMs)
	}
}

func (b *speedBucket) snapshot() speedCounters {
	return speedCounters{
		requestCount: b.requestCount.Load(),
		ttftSumMs:    b.ttftSumMs.Load(),
		ttftCount:    b.ttftCount.Load(),
		outputTokens: b.outputTokens.Load(),
		generationMs: b.generationMs.Load(),
	}
}

func (b *speedBucket) drain() speedCounters {
	return speedCounters{
		requestCount: b.requestCount.Swap(0),
		ttftSumMs:    b.ttftSumMs.Swap(0),
		ttftCount:    b.ttftCount.Swap(0),
		outputTokens: b.outputTokens.Swap(0),
		generationMs: b.generationMs.Swap(0),
	}
}

func (b *speedBucket) addCounters(c speedCounters) {
	if c.requestCount != 0 {
		b.requestCount.Add(c.requestCount)
	}
	if c.ttftSumMs != 0 {
		b.ttftSumMs.Add(c.ttftSumMs)
	}
	if c.ttftCount != 0 {
		b.ttftCount.Add(c.ttftCount)
	}
	if c.outputTokens != 0 {
		b.outputTokens.Add(c.outputTokens)
	}
	if c.generationMs != 0 {
		b.generationMs.Add(c.generationMs)
	}
}

func snapshotRows(modelName string, startTs int64, endTs int64) []model.ChannelSpeedHour {
	rows := make([]model.ChannelSpeedHour, 0)
	hotBuckets.Range(func(key, value any) bool {
		k := key.(speedKey)
		if k.model != modelName || k.bucket < startTs || k.bucket > endTs {
			return true
		}
		snap := value.(*speedBucket).snapshot()
		if snap.requestCount == 0 {
			return true
		}
		rows = append(rows, model.ChannelSpeedHour{
			ModelName:    k.model,
			ChannelId:    k.channel,
			BucketTs:     k.bucket,
			RequestCount: snap.requestCount,
			TtftSumMs:    snap.ttftSumMs,
			TtftCount:    snap.ttftCount,
			OutputTokens: snap.outputTokens,
			GenerationMs: snap.generationMs,
		})
		return true
	})
	return rows
}

func flushLoop() {
	for {
		interval := perf_metrics_setting.GetFlushIntervalMinutes()
		time.Sleep(time.Duration(interval) * time.Minute)
		flushCompleted()
		setting := perf_metrics_setting.GetSetting()
		if setting.RetentionDays > 0 {
			cutoff := time.Now().Add(-time.Duration(setting.RetentionDays) * 24 * time.Hour).Unix()
			if err := model.DeleteChannelSpeedBefore(cutoff); err != nil {
				common.SysError("failed to cleanup channel speed hours: " + err.Error())
			}
		}
	}
}

func flushCompleted() {
	current := hourStart(time.Now().Unix())
	hotBuckets.Range(func(key, value any) bool {
		k := key.(speedKey)
		bucket := value.(*speedBucket)
		drained := bucket.drain()
		if drained.requestCount == 0 {
			if k.bucket < current {
				deleteOldBucket(k, key)
			}
			return true
		}
		err := model.UpsertChannelSpeedHour(&model.ChannelSpeedHour{
			ModelName:    k.model,
			ChannelId:    k.channel,
			BucketTs:     k.bucket,
			RequestCount: drained.requestCount,
			TtftSumMs:    drained.ttftSumMs,
			TtftCount:    drained.ttftCount,
			OutputTokens: drained.outputTokens,
			GenerationMs: drained.generationMs,
		})
		if err != nil {
			bucket.addCounters(drained)
			common.SysError(fmt.Sprintf("failed to flush channel speed model=%s channel=%d bucket=%d: %s", k.model, k.channel, k.bucket, err.Error()))
			return true
		}
		// The current hour stays in memory so later samples keep accumulating.
		// Finished hours are already stored, so the empty bucket can be dropped.
		if k.bucket < current {
			hotBuckets.Delete(key)
		}
		return true
	})
}

func deleteOldBucket(k speedKey, rawKey any) {
	if k.bucket < hourStart(time.Now().Add(-24*time.Hour).Unix()) {
		hotBuckets.Delete(rawKey)
	}
}

func hourStart(ts int64) int64 {
	return ts - (ts % 3600)
}

func clearHotBuckets() {
	hotBuckets.Range(func(key, _ any) bool {
		hotBuckets.Delete(key)
		return true
	})
}
