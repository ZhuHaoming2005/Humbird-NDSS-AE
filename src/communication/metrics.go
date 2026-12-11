package communication

import "sync/atomic"

// MetricsSnapshot is a point-in-time view of this replica's consensus traffic.
type MetricsSnapshot struct {
	SentBytes        uint64
	ReceivedBytes    uint64
	SentMessages     uint64
	ReceivedMessages uint64
}

var sentBytes atomic.Uint64
var receivedBytes atomic.Uint64
var sentMessages atomic.Uint64
var receivedMessages atomic.Uint64

// RecordConsensusMessageSent records one successfully completed consensus RPC.
func RecordConsensusMessageSent(size int) {
	if size < 0 {
		return
	}
	sentBytes.Add(uint64(size))
	sentMessages.Add(1)
}

// RecordConsensusMessageReceived records one consensus RPC accepted for dispatch.
func RecordConsensusMessageReceived(size int) {
	if size < 0 {
		return
	}
	receivedBytes.Add(uint64(size))
	receivedMessages.Add(1)
}

// ConsensusMetricsSnapshot returns the cumulative traffic since process start.
func ConsensusMetricsSnapshot() MetricsSnapshot {
	return MetricsSnapshot{
		SentBytes:        sentBytes.Load(),
		ReceivedBytes:    receivedBytes.Load(),
		SentMessages:     sentMessages.Load(),
		ReceivedMessages: receivedMessages.Load(),
	}
}
