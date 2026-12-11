package humbird

import pb "codebase/src/proto/communication"

// These runtime mirrors let the humbird subpackage read process-wide consensus state
// without directly depending on the root consensus package.
var id int64
var n int
var verbose bool
var GenesisTime int64
var RequestQueue requestQueueProxy

// requestQueueGrabber is injected by the root consensus package so Humbird engines can
// pull pending client requests without importing the root queue implementation.
var requestQueueGrabber func() []pb.RawMessage

// requestQueueProxy preserves the old GrabWithMaxLenAndClear call shape used by the engines.
type requestQueueProxy struct{}

// SyncRuntime refreshes the mirrored runtime values before engines are created or used.
func SyncRuntime(replicaID int64, replicaNum int, genesisTime int64, verboseEnabled bool) {
	id = replicaID
	n = replicaNum
	GenesisTime = genesisTime
	verbose = verboseEnabled
}

// SetRequestQueueGrabber injects the request queue callback used by the proxy.
func SetRequestQueueGrabber(grabber func() []pb.RawMessage) {
	requestQueueGrabber = grabber
}

// GrabWithMaxLenAndClear delegates to the injected queue grabber when available.
func (requestQueueProxy) GrabWithMaxLenAndClear() []pb.RawMessage {
	if requestQueueGrabber == nil {
		return nil
	}
	return requestQueueGrabber()
}
