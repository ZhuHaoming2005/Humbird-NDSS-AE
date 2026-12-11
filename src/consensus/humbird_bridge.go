package consensus

import (
	humbirdpkg "codebase/src/consensus/humbird"
	simplexpkg "codebase/src/consensus/simplex"
	pb "codebase/src/proto/communication"
	"log"
)

type Humbird1_Engine = humbirdpkg.Humbird1_Engine

type Humbird2_Engine = humbirdpkg.Humbird2_Engine

type Simplex_Engine = simplexpkg.Simplex_Engine

// Root-package engine handles are preserved for older initialization paths.
var HB1Engine *Humbird1_Engine
var HB2Engine *Humbird2_Engine
var SimplexEngine *Simplex_Engine

// syncHumbirdRuntime pushes root consensus runtime state into the humbird subpackage.
func syncHumbirdRuntime() {
	humbirdpkg.SyncRuntime(id, n, GenesisTime, verbose)
	humbirdpkg.SetRequestQueueGrabber(func() []pb.RawMessage {
		return RequestQueue.GrabWithMaxLenAndClear()
	})
}

func syncSimplexRuntime() {
	simplexpkg.SyncRuntime(id, n, GenesisTime, verbose)
	simplexpkg.SetRequestQueueGrabber(func() []pb.RawMessage {
		return RequestQueue.GrabWithMaxLenAndClear()
	})
}

// NewHumbird1Engine constructs the H1 engine after syncing shared runtime state.
func NewHumbird1Engine() *Humbird1_Engine {
	syncHumbirdRuntime()
	HB1Engine = humbirdpkg.NewHumbird1Engine()
	return HB1Engine
}

// NewHumbird2Engine constructs the H2 engine after syncing shared runtime state.
func NewHumbird2Engine() *Humbird2_Engine {
	syncHumbirdRuntime()
	HB2Engine = humbirdpkg.NewHumbird2Engine()
	return HB2Engine
}

func NewSimplexEngine() *Simplex_Engine {
	syncSimplexRuntime()
	SimplexEngine = simplexpkg.NewSimplexEngine()
	return SimplexEngine
}

// HandleConsensusMessage dispatches a serialized consensus message to the active engine.
func HandleConsensusMessage(inputMsg []byte) {
	syncHumbirdRuntime()
	syncSimplexRuntime()
	switch consensus {
	case Humbird1:
		if HB1Engine == nil {
			log.Printf("[Error] Humbird1 message received before HB1Engine is initialized")
			return
		}
		HB1Engine.HandleMessage(inputMsg)
	case Humbird2:
		if HB2Engine == nil {
			log.Printf("[Error] Humbird2 message received before HB2Engine is initialized")
			return
		}
		HB2Engine.HandleMessage(inputMsg)
	case Simplex:
		if SimplexEngine == nil {
			log.Printf("[Error] Simplex message received before SimplexEngine is initialized")
			return
		}
		SimplexEngine.HandleMessage(inputMsg)
	default:
		log.Printf("[Error] consensus message received when consensus type is %v", consensus)
	}
}
