package channelspeed

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecordKeepsStreamingLatencyAndSkipsNonStreamOutput(t *testing.T) {
	clearHotBuckets()
	t.Cleanup(clearHotBuckets)

	Record(Sample{Model: "gpt-a", ChannelID: 2, HasTtft: true, TtftMs: 1000, OutputTokens: 40, GenerationMs: 2000})
	Record(Sample{Model: "gpt-a", ChannelID: 2, HasTtft: true, TtftMs: 3000, OutputTokens: 10, GenerationMs: 1000})
	Record(Sample{Model: "gpt-a", ChannelID: 2, HasTtft: false, TtftMs: 0, OutputTokens: 99, GenerationMs: 9000})
	Record(Sample{Model: "gpt-a", ChannelID: 2, HasTtft: true, TtftMs: -5, OutputTokens: 4, GenerationMs: 100})
	Record(Sample{Model: "", ChannelID: 2, HasTtft: true, TtftMs: 1})
	Record(Sample{Model: "gpt-a", ChannelID: 0, HasTtft: true, TtftMs: 1})

	rows := snapshotRows("gpt-a", 0, 1<<62)
	require.Len(t, rows, 1)
	require.Equal(t, int64(4), rows[0].RequestCount)
	require.Equal(t, int64(4000), rows[0].TtftSumMs)
	require.Equal(t, int64(2), rows[0].TtftCount)
	require.Equal(t, int64(54), rows[0].OutputTokens)
	require.Equal(t, int64(3100), rows[0].GenerationMs)
}
