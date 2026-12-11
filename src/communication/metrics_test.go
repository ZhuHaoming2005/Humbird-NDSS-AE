package communication

import (
	"sync"
	"testing"
)

func resetConsensusMetricsForTest() {
	sentBytes.Store(0)
	receivedBytes.Store(0)
	sentMessages.Store(0)
	receivedMessages.Store(0)
}

func TestConsensusMetrics(t *testing.T) {
	resetConsensusMetricsForTest()
	if got := ConsensusMetricsSnapshot(); got != (MetricsSnapshot{}) {
		t.Fatalf("initial metrics = %+v, want zero values", got)
	}

	RecordConsensusMessageSent(12)
	RecordConsensusMessageSent(8)
	RecordConsensusMessageReceived(17)

	want := MetricsSnapshot{SentBytes: 20, ReceivedBytes: 17, SentMessages: 2, ReceivedMessages: 1}
	if got := ConsensusMetricsSnapshot(); got != want {
		t.Fatalf("metrics = %+v, want %+v", got, want)
	}
}

func TestConsensusMetricsConcurrentUpdates(t *testing.T) {
	resetConsensusMetricsForTest()
	const workers = 20
	const updates = 100

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < updates; j++ {
				RecordConsensusMessageSent(3)
				RecordConsensusMessageReceived(5)
			}
		}()
	}
	wg.Wait()

	wantCount := uint64(workers * updates)
	want := MetricsSnapshot{
		SentBytes:        wantCount * 3,
		ReceivedBytes:    wantCount * 5,
		SentMessages:     wantCount,
		ReceivedMessages: wantCount,
	}
	if got := ConsensusMetricsSnapshot(); got != want {
		t.Fatalf("metrics = %+v, want %+v", got, want)
	}
}
