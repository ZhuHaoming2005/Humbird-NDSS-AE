package simplex

import (
	"codebase/src/communication"
	"codebase/src/communication/sender"
	"codebase/src/config"
	"codebase/src/cryptolib"
	"codebase/src/logging"
	"codebase/src/message"
	pb "codebase/src/proto/communication"
	"codebase/src/utils"
	"errors"
	"fmt"
	"log"
	"math"
	"sync"
)

var id int64
var n int
var GenesisTime int64
var verbose bool
var requestQueueGrabber func() []pb.RawMessage

func simplexMessageTypeName(mtype message.SimplexMessageType) string {
	switch mtype {
	case message.SIMPLEXMessage_PROPOSAL:
		return "proposal"
	case message.SIMPLEXMessage_VOTE:
		return "vote"
	case message.SIMPLEXMessage_FINALIZE:
		return "finalize"
	case message.SIMPLEXMessage_VIEWCHANGE:
		return "viewchange"
	case message.SIMPLEXMessage_CLOCK:
		return "clock"
	default:
		return "unknown"
	}
}

func logSimplexMessageSize(direction string, mtype message.SimplexMessageType, view int, size int) {
	if verbose {
		log.Printf("[Message Size] protocol=simplex direction=%s type=%s view=%d bytes=%d", direction, simplexMessageTypeName(mtype), view, size)
	}
}

// SyncRuntime mirrors the root consensus runtime into the simplex subpackage.
func SyncRuntime(rid int64, replicaNum int, genesisTime int64, isVerbose bool) {
	id = rid
	n = replicaNum
	GenesisTime = genesisTime
	verbose = isVerbose
}

// SetRequestQueueGrabber injects the root request queue accessor.
func SetRequestQueueGrabber(grabber func() []pb.RawMessage) {
	requestQueueGrabber = grabber
}

func grabRequestBatch() []pb.RawMessage {
	if requestQueueGrabber == nil {
		return nil
	}
	return requestQueueGrabber()
}

// Simplex_Engine implements the Simplex consensus flow.
//
// Locking boundary:
//  1. Fields in this struct are shared protocol state and must be read/written
//     under the engine lock unless a narrower container lock already applies.
//  2. Message/block/certificate values referenced by these fields are treated as
//     immutable snapshots once inserted; synchronization lives at this engine or
//     at the container wrapper, not inside the message-layer value types.
type Simplex_Engine struct {
	sync.RWMutex
	// Chain state shared by all handlers.
	GenesisBlock   message.SimplexBlock
	Ledger         utils.StringSet
	receivedBlocks message.StringSimplexBlockMap
	hBlockCert     message.SimplexCert

	// View scheduling state shared across message handling and timer callbacks.
	Delta      int
	ViewDeltas []ViewDeltaInfo
	view       View

	// Static quorum parameters.
	N          int
	QuorumSize int
	F          int

	// Synchronization and quorum caches shared by concurrent message handlers.
	viewChangeSync      *sync.Cond
	latestVotedView     utils.Int64Int64Map
	receivedVotes       message.StringSimplexMsgsMap
	latestClockedView   utils.Int64Int64Map
	receivedClocks      message.IntSimplexMsgsMap
	knownClockCertViews utils.IntBoolMap
	latestFinalizedView utils.Int64Int64BoolMap
	receivedFinalizes   message.StringSimplexMsgsMap
	unfinalizedBlocks   utils.StringSet

	// Per-view local send markers.
	sentVoteView     int
	sentFinalizeView int
	sentClockView    int

	// Lifecycle and evaluation counters.
	started        bool
	firstBlockTime int64
	totalTxNum     int
	randIDSequence []int64
}

// NewSimplexEngine builds a Simplex engine from the current configuration.
func NewSimplexEngine() *Simplex_Engine {
	engine := new(Simplex_Engine)
	d := config.SXConfig.Delta
	nn := config.FetchNumReplicas()
	nf := config.SXConfig.NumofMal
	ld := config.SXConfig.LargeDelta
	lvc := config.SXConfig.LargeViewCount

	infos := []ViewDeltaInfo{}
	if lvc == 0 {
		infos = append(infos, ViewDeltaInfo{TransitionView: 1, Delta: d})
		log.Printf("Normal view delta is %d ms. No large view.", d)
	} else if lvc > 0 {
		infos = append(infos, ViewDeltaInfo{TransitionView: 1, Delta: ld})
		infos = append(infos, ViewDeltaInfo{TransitionView: 1 + lvc, Delta: d})
		log.Printf("Large view Delta is %d ms, normal view Delta is %d ms, transition view: %d", ld, d, 1+lvc)
	} else {
		log.Fatalf("largeViewCount is < 0")
	}

	seq, err := utils.GenerateNonRepeatingRand(0, n-1, config.SXConfig.FaultRandSeed)
	if err != nil {
		log.Fatalf("GenerateNonRepeatingRand err: %v", err)
	}
	engine.Init(nn, nf, infos, seq)
	return engine
}

// Init resets the Simplex engine state.
func (engine *Simplex_Engine) Init(replicaNum int, byzNum int, infos []ViewDeltaInfo, randSeq []int) {
	engine.Lock()
	defer engine.Unlock()

	engine.GenesisBlock = message.SimplexBlock{
		View:   -1,
		Height: 0,
		OPS:    nil,
		HashP:  "",
		Hash:   "",
		Sig:    nil,
	}
	engine.GenesisBlock.SetHash()
	engine.Ledger.Init()
	engine.receivedBlocks.Init()
	engine.hBlockCert.Init(message.SIMPLEXBLOCKCERT)
	engine.hBlockCert.BlockHash = engine.GenesisBlock.Hash
	engine.viewChangeSync = sync.NewCond(&sync.Mutex{})
	engine.latestVotedView.Init()
	engine.receivedVotes.Init()
	engine.latestClockedView.Init()
	engine.receivedClocks.Init()
	engine.knownClockCertViews.Init()
	engine.latestFinalizedView.Init()
	engine.receivedFinalizes.Init()
	engine.unfinalizedBlocks.Init()
	engine.sentVoteView = -1
	engine.sentFinalizeView = -1
	engine.sentClockView = -1
	engine.started = false
	engine.totalTxNum = 0
	engine.firstBlockTime = utils.MakeTimestamp()

	if valid, err := engine.checkViewDeltas(infos); !valid {
		log.Fatalf("[Error] %v", err)
	}
	engine.ViewDeltas = infos
	engine.Delta = infos[0].Delta
	engine.view.Init(engine.Delta * 3)

	engine.N = replicaNum
	engine.F = byzNum
	engine.QuorumSize = replicaNum - byzNum
	if replicaNum < 3*byzNum+1 {
		log.Fatalf("[Error] Incorrect config: n<3f+1")
	}

	engine.randIDSequence = make([]int64, replicaNum)
	for i := 0; i < replicaNum; i++ {
		engine.randIDSequence[i] = int64(randSeq[i])
	}
}

// StartConsensus starts view 1 and lets the first leader propose.
func (engine *Simplex_Engine) StartConsensus() {
	engine.Lock()
	defer engine.Unlock()

	if !engine.checkAvailability(id) {
		return
	}

	engine.view.StartFirstView(engine, 1)
	engine.started = true
	engine.viewChangeSync.Broadcast()

	v := engine.view.Load()
	leader := engine.leaderIDofView(v)
	p := fmt.Sprintf("[New View] Entering View: %d, Leader: %d", v, leader)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)

	if leader == id {
		batch := grabRequestBatch()
		log.Println("batchSize:", len(batch))
		engine.propose(v, batch)
	}
}

// propose broadcasts the leader proposal for the current view.
func (engine *Simplex_Engine) propose(view int, batch []pb.RawMessage) {
	// Pick the parent carried by the highest known block certificate.
	parent := message.SimplexBlock{}
	height := 0
	if engine.hBlockCert.BlockHash == engine.GenesisBlock.Hash {
		parent.Copy(&engine.GenesisBlock)
		height = parent.Height + 1
	} else {
		candidate, exist := engine.receivedBlocks.Get(engine.hBlockCert.BlockHash)
		if !exist {
			p := fmt.Sprintf("[Warning] When proposing a new block, the block for hBlockCert of view %d is not found.", engine.hBlockCert.View)
			logging.PrintLog(verbose, logging.NormalLog, p)
			height = engine.hBlockCert.Height + 1
		} else {
			parent.Copy(&candidate)
			height = candidate.Height + 1
		}
	}

	// Build and hash the new proposal block for this view.
	rawBlock := message.SimplexBlock{
		View:      view,
		OPS:       batch,
		HashP:     engine.hBlockCert.BlockHash,
		Height:    height,
		Hash:      "",
		Source:    id,
		Sig:       nil,
		Timestamp: utils.MakeTimestamp(),
	}
	block := message.SimplexBlock{}
	block.Copy(&rawBlock)
	block.SetHash()

	p := fmt.Sprintf("[Propose] proposing a block of view %v", view)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)

	// Attach the parent certificate and the leader's signature on (view, block).
	msg := message.SimplexMessage{
		Mtype:        message.SIMPLEXMessage_PROPOSAL,
		Source:       id,
		View:         view,
		TS:           utils.MakeTimestamp(),
		ViewBlockSig: nil,
	}
	msg.Block.Copy(&block)
	msg.CertP.Copy(&engine.hBlockCert)

	sig := cryptolib.GenSig(id, utils.StringToBytes(utils.IntToString(view)+block.Hash))
	msg.ViewBlockSig = sig
	if !cryptolib.VerifySig(id, utils.StringToBytes(utils.IntToString(view)+block.Hash), msg.ViewBlockSig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}

	// Handle the proposal locally first, then broadcast it to the remaining replicas.
	msgBytes, _ := msg.Serialize()
	logSimplexMessageSize("broadcast", message.SIMPLEXMessage_PROPOSAL, view, len(msgBytes))
	request, _ := message.SerializeWithSignature(id, msgBytes)
	go engine.HandleMessage(request)
	sender.RBCByteBroadcast(msgBytes, message.Simplex_Msg)
}

// HandleMessage dispatches a serialized Simplex message after waiting for the local view.
func (engine *Simplex_Engine) HandleMessage(inputMsg []byte) {
	if !engine.checkAvailability(id) {
		return
	}

	// Decode the envelope and refresh the sender liveness marker.
	tmp := message.DeserializeMessageWithSignature(inputMsg)
	input := tmp.Msg
	content := message.SimplexMessage{}
	err := content.Deserialize(input)
	if err != nil {
		log.Fatalf("Deserialize SimplexMessage failed: %v", err)
	}
	logSimplexMessageSize("receive", content.Mtype, content.View, len(input))
	communication.SetLive(utils.Int64ToString(content.Source))

	// Future-view messages wait until the local replica catches up to that view.
	engine.viewChangeSync.L.Lock()
	for content.View > engine.view.Load() || !engine.started {
		engine.viewChangeSync.Wait()
	}
	engine.viewChangeSync.L.Unlock()

	// Proposal voting may depend on clock certificates that arrive later, so wait
	// outside the engine lock until either the vote rule is satisfied or voting in
	// this view is no longer possible.
	if content.Mtype == message.SIMPLEXMessage_PROPOSAL {
		valid, err := engine.checkProposal(content)
		if !valid {
			log.Printf("[Error] The proposal of view %d is not valid: %v", content.View, err)
			engine.Lock()
			engine.recordProposalBlock(content)
			engine.Unlock()
			return
		}
		if !engine.waitForProposalCanBeVoted(content) {
			engine.Lock()
			engine.recordProposalBlock(content)
			engine.Unlock()
			return
		}
	}

	// Once the view is ready, route the message to the handler.
	engine.Lock()
	defer engine.Unlock()

	switch content.Mtype {
	case message.SIMPLEXMessage_PROPOSAL:
		engine.handleProposal(content)
	case message.SIMPLEXMessage_VOTE:
		engine.handleVote(content)
	case message.SIMPLEXMessage_FINALIZE:
		engine.handleFinalizeMsg(content)
	case message.SIMPLEXMessage_CLOCK:
		engine.handleClockMsg(content)
	case message.SIMPLEXMessage_VIEWCHANGE:
		engine.handleViewChangeMsg(content)
	default:
		log.Fatalf("[Error] Unknown Simplex message type: %v", content.Mtype)
	}
}

// handleProposal validates the proposal and casts at most one vote in the view.
func (engine *Simplex_Engine) handleProposal(content message.SimplexMessage) {
	if content.View > engine.view.Load() {
		log.Printf("[Error] Directly handling a proposal from a future view.")
		return
	}

	p := fmt.Sprintf("Processing a proposal of view %d", content.View)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)

	// Cache the block so later votes/finalizes can reconstruct the chain.
	engine.recordProposalBlock(content)

	// Only the current-view path may emit a vote, and each replica votes at most once per view.
	// By the time execution reaches here, the vote rule has already been satisfied
	// by the pre-lock wait path in HandleMessage.
	if content.View < engine.view.Load() {
		return
	}
	if engine.sentVoteView >= content.View || engine.sentClockView == content.View || engine.sentFinalizeView == content.View {
		return
	}

	// Build the vote carrying the proposal's view-block signature for later certificate checks.
	msg := message.SimplexMessage{
		Mtype:  message.SIMPLEXMessage_VOTE,
		Source: id,
		Hash:   content.Block.Hash,
		View:   content.View,
		Block:  message.SimplexBlock{Height: content.Block.Height},
	}
	if content.ViewBlockSig != nil {
		msg.ViewBlockSig = make([]byte, len(content.ViewBlockSig))
		copy(msg.ViewBlockSig, content.ViewBlockSig)
	}
	sig := cryptolib.GenSig(id, utils.StringToBytes(content.Block.Hash))
	msg.Sig = sig
	if !cryptolib.VerifySig(id, utils.StringToBytes(content.Block.Hash), msg.Sig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}
	engine.sentVoteView = content.View

	msgBytes, err := msg.Serialize()
	if err != nil {
		logging.PrintLog(true, logging.ErrorLog, "[Vote Error] Not able to serialize the message")
		return
	}
	logSimplexMessageSize("broadcast", message.SIMPLEXMessage_VOTE, content.View, len(msgBytes))
	msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
	go engine.HandleMessage(msgWithSig)
	p = fmt.Sprintf("[Vote] Broadcasting the vote for the block of view %v.", content.View)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	sender.RBCByteBroadcast(msgBytes, message.Simplex_Msg)
}

func (engine *Simplex_Engine) recordProposalBlock(content message.SimplexMessage) {
	_, exist := engine.receivedBlocks.Get(content.Block.Hash)
	if exist {
		return
	}
	engine.receivedBlocks.Insert(content.Block.Hash, content.Block)
	if engine.unfinalizedBlocks.HasItem(content.Block.Hash) {
		engine.finalizeAncestorAndSelf(content.Block)
	}
}

func (engine *Simplex_Engine) checkProposal(prop message.SimplexMessage) (bool, error) {
	// The view/leader fields in the envelope and block must agree.
	if prop.View != prop.Block.View {
		return false, errors.New("prop.View != prop.Block.View")
	}
	if prop.Source != prop.Block.Source || prop.Source != engine.leaderIDofView(prop.View) {
		return false, errors.New("prop.Source != prop.Block.Source || prop.Source != leaderIDofView(prop.View)")
	}
	if prop.Block.HashP == "" {
		return false, errors.New("prop.Block.HashP == nil")
	}

	// Recompute the block hash and the leader's signed payload.
	checkBlock := message.SimplexBlock{}
	checkBlock.Copy(&prop.Block)
	checkBlock.Hash = ""
	checkBlock.SetHash()
	if prop.Block.Hash != checkBlock.Hash {
		return false, errors.New("prop.Block.Hash != b.Hash")
	}

	if !cryptolib.VerifySig(prop.Source, utils.StringToBytes(utils.IntToString(prop.View)+prop.Block.Hash), prop.ViewBlockSig) {
		err := fmt.Sprintf("[Error] the signature for view+block from view %v and source %v is not verified", prop.View, prop.Source)
		return false, errors.New(err)
	}

	// The proposal must carry the parent block certificate that justifies voting in this view.
	if prop.CertP.CType != message.SIMPLEXBLOCKCERT {
		return false, errors.New("prop.CertP.CType != SIMPLEXBLOCKCERT")
	}
	if prop.CertP.BlockHash != prop.Block.HashP {
		return false, errors.New("prop.CertP.BlockHash != prop.Block.HashP")
	}
	if prop.CertP.BlockHash != engine.GenesisBlock.Hash && !prop.CertP.VerifyVotes(engine.QuorumSize) {
		return false, errors.New("prop.CertP.VerifyVotes(quorum) == false")
	}

	// Rebuild the parent relation when the parent block is available locally.
	// Otherwise fall back to the certified parent height/view so the replica can
	// accept a proposal after learning only the parent certificate.
	parentHeight := 0
	parentView := -1
	if prop.Block.HashP == engine.GenesisBlock.Hash {
		parentHeight = engine.GenesisBlock.Height
		parentView = engine.GenesisBlock.View
	} else {
		candidate, exist := engine.receivedBlocks.Get(prop.Block.HashP)
		if exist {
			if candidate.View != prop.CertP.View || candidate.Height != prop.CertP.Height {
				return false, errors.New("local parent block conflicts with parent certificate")
			}
			parentHeight = candidate.Height
			parentView = candidate.View
		} else {
			parentHeight = prop.CertP.Height
			parentView = prop.CertP.View
		}
	}
	if prop.Block.Height != parentHeight+1 || parentView >= prop.Block.View {
		p := fmt.Sprintf("prop.Block.Height:%d != parent.Height+1:%d || parent.View:%d >= prop.Block.View:%d", prop.Block.Height, parentHeight+1, parentView, prop.Block.View)
		return false, errors.New(p)
	}

	return true, nil
}

func (engine *Simplex_Engine) hasClockCertChain(cert *message.SimplexCert, view int) bool {
	startView := cert.View + 1
	if startView < 1 {
		startView = 1
	}
	for current := startView; current < view; current++ {
		if !engine.knownClockCertViews.GetStatus(current) {
			return false
		}
	}
	return true
}

func (engine *Simplex_Engine) waitForProposalCanBeVoted(prop message.SimplexMessage) bool {
	engine.viewChangeSync.L.Lock()
	defer engine.viewChangeSync.L.Unlock()

	for {
		engine.RLock()
		started := engine.started
		currentView := engine.view.Load()
		sentVoteView := engine.sentVoteView
		sentFinalizeView := engine.sentFinalizeView
		sentClockView := engine.sentClockView
		engine.RUnlock()

		if !started || prop.View > currentView {
			engine.viewChangeSync.Wait()
			continue
		}
		if prop.View < currentView {
			return false
		}
		if sentVoteView >= prop.View || sentFinalizeView == prop.View || sentClockView == prop.View {
			return false
		}
		if engine.hasClockCertChain(&prop.CertP, prop.View) {
			return true
		}
		engine.viewChangeSync.Wait()
	}
}

func (engine *Simplex_Engine) recordKnownClockCert(view int) {
	engine.knownClockCertViews.Insert(view, true)
}

// handleVote forms a block certificate and triggers finalize plus view advancement.
func (engine *Simplex_Engine) handleVote(content message.SimplexMessage) {
	if content.View > engine.view.Load() {
		log.Printf("[Error] Directly handling a vote from a future view.")
		return
	} else if content.View < engine.view.Load() {
		return
	}

	if !engine.checkVote(content) {
		return
	}

	// Keep only the first vote from each replica in a view and stop once quorum is already reached.
	latestView, exist := engine.latestVotedView.Get(content.Source)
	if exist && latestView >= int64(content.View) {
		return
	}
	if engine.receivedVotes.GetLen(content.Hash) >= engine.QuorumSize {
		return
	}
	engine.receivedVotes.InsertItem(content.Hash, content)
	engine.latestVotedView.Insert(content.Source, int64(content.View))
	if engine.receivedVotes.GetLen(content.Hash) < engine.QuorumSize {
		return
	}

	// Aggregate the quorum votes into a block certificate.
	votes, _ := engine.receivedVotes.Get(content.Hash)
	ids := make([]int64, 0, len(votes))
	sigs := make([][]byte, 0, len(votes))
	for i := 0; i < len(votes); i++ {
		ids = append(ids, votes[i].Source)
		sigCopy := make([]byte, len(votes[i].Sig))
		copy(sigCopy, votes[i].Sig)
		sigs = append(sigs, sigCopy)
	}
	cer := message.SimplexCert{
		CType:     message.SIMPLEXBLOCKCERT,
		View:      content.View,
		BlockHash: content.Hash,
		IDs:       ids,
		Sigs:      sigs,
		Height:    content.Block.Height,
	}
	engine.updateHBlockCert(&cer)

	engine.tryBroadcastFinalizeMsg(cer.View, cer.BlockHash)

	// Any quorum certificate for the current view is enough to move the protocol forward.
	engine.advanceView(cer)
}

func (engine *Simplex_Engine) tryBroadcastFinalizeMsg(view int, blockHash string) {
	if view != engine.view.Load() {
		return
	}
	if engine.sentClockView == view || engine.sentFinalizeView >= view {
		return
	}

	finalizeMsg := message.SimplexMessage{
		Mtype:  message.SIMPLEXMessage_FINALIZE,
		Source: id,
		View:   view,
		Hash:   blockHash,
	}
	finalizeMsg.Sig = cryptolib.GenSig(id, utils.StringToBytes(utils.IntToString(view)+blockHash))
	if !cryptolib.VerifySig(id, utils.StringToBytes(utils.IntToString(view)+blockHash), finalizeMsg.Sig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated finalize sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}

	engine.sentFinalizeView = view
	msgBytes, _ := finalizeMsg.Serialize()
	logSimplexMessageSize("broadcast", message.SIMPLEXMessage_FINALIZE, view, len(msgBytes))
	msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
	go engine.HandleMessage(msgWithSig)
	log.Printf("[FinalizeMsg] Broadcasting the finalize message for the block of view %v.", view)
	sender.RBCByteBroadcast(msgBytes, message.Simplex_Msg)
}

func (engine *Simplex_Engine) checkVote(vote message.SimplexMessage) bool {
	block, exist := engine.receivedBlocks.Get(vote.Hash)
	if exist && (vote.View != block.View || vote.Block.Height != block.Height) {
		return false
	}
	leader := engine.leaderIDofView(vote.View)
	if !cryptolib.VerifySig(leader, utils.StringToBytes(utils.IntToString(vote.View)+vote.Hash), vote.ViewBlockSig) {
		return false
	}
	if !cryptolib.VerifySig(vote.Source, utils.StringToBytes(vote.Hash), vote.Sig) {
		p := fmt.Sprintf("[Error] the signature for a vote from view %v and source %v is not verified", vote.View, vote.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	return true
}

// handleFinalize finalizes a block once a quorum of finalize messages is collected.
func (engine *Simplex_Engine) handleFinalizeMsg(content message.SimplexMessage) {
	if content.View > engine.view.Load() {
		log.Printf("[Error] Directly handling a finalize msg from a future view.")
		return
	}
	if !engine.checkFinalize(content) {
		return
	}

	// Keep only one finalize from each replica for the same view.
	if received, exist := engine.latestFinalizedView.Get(content.Source, int64(content.View)); exist && received {
		return
	}
	if engine.receivedFinalizes.GetLen(content.Hash) >= engine.QuorumSize {
		return
	}
	engine.receivedFinalizes.InsertItem(content.Hash, content)
	engine.latestFinalizedView.Insert(content.Source, int64(content.View), true)
	if engine.receivedFinalizes.GetLen(content.Hash) < engine.QuorumSize {
		return
	}
	if engine.Ledger.HasItem(content.Hash) {
		return
	}

	// Finalize immediately if the block is available; otherwise remember the hash for later completion.
	block, exist := engine.receivedBlocks.Get(content.Hash)
	if !exist {
		if !engine.unfinalizedBlocks.HasItem(content.Hash) {
			engine.unfinalizedBlocks.AddItem(content.Hash)
		}
		return
	}
	if block.View != content.View {
		log.Fatalf("[Error] block.View != finalize.View when handling finalize")
		return
	}
	engine.finalizeAncestorAndSelf(block)
}

func (engine *Simplex_Engine) checkFinalize(finalize message.SimplexMessage) bool {
	if !cryptolib.VerifySig(finalize.Source, utils.StringToBytes(utils.IntToString(finalize.View)+finalize.Hash), finalize.Sig) {
		p := fmt.Sprintf("[Error] the signature for a finalize from view %v and source %v is not verified", finalize.View, finalize.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	return true
}

// OnViewTimerExpire broadcasts a clock message if the view has not advanced in time.
func (engine *Simplex_Engine) OnViewTimerExpire(view int) {
	engine.Lock()
	defer engine.Unlock()

	// A view that already moved on, finalized, or clocked does not emit another timeout signal.
	if engine.view.Load() > view || engine.sentFinalizeView == view || engine.sentClockView == view {
		return
	}

	// Broadcast the local timeout proof for this view and process it locally as well.
	msg := message.SimplexMessage{
		Mtype:  message.SIMPLEXMessage_CLOCK,
		Source: id,
		View:   view,
	}
	msg.Sig = cryptolib.GenSig(id, utils.IntToBytes(view))
	if !cryptolib.VerifySig(id, utils.IntToBytes(view), msg.Sig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}
	engine.sentClockView = view
	msgBytes, err := msg.Serialize()
	if err != nil {
		logging.PrintLog(true, logging.ErrorLog, "[Message Error] Not able to serialize the message")
		return
	}
	logSimplexMessageSize("broadcast", message.SIMPLEXMessage_CLOCK, view, len(msgBytes))
	msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
	go engine.HandleMessage(msgWithSig)
	log.Printf("[Clock] Broadcasting the clock message for the view %v. (due to View Timer Expiration)", view)
	sender.RBCByteBroadcast(msgBytes, message.Simplex_Msg)
}

// handleClockMsg collects local timeout messages and forms a clock certificate.
func (engine *Simplex_Engine) handleClockMsg(content message.SimplexMessage) {
	if content.View > engine.view.Load() {
		log.Printf("[Error] Directly handling a clock message from a future view.")
		return
	} else if content.View < engine.view.Load() {
		return
	}
	if !engine.checkClock(content) {
		return
	}

	// Keep only one clock from each replica per view and stop once quorum is already formed.
	latestView, exist := engine.latestClockedView.Get(content.Source)
	if exist && latestView >= int64(content.View) {
		return
	}
	if engine.receivedClocks.GetLen(content.View) >= engine.QuorumSize {
		return
	}
	engine.receivedClocks.InsertItem(content.View, content)
	engine.latestClockedView.Insert(content.Source, int64(content.View))
	if engine.receivedClocks.GetLen(content.View) < engine.QuorumSize {
		return
	}

	// Aggregate the timeout signatures into a clock certificate for this view.
	clocks, _ := engine.receivedClocks.Get(content.View)
	ids := make([]int64, 0, len(clocks))
	sigs := make([][]byte, 0, len(clocks))
	for i := 0; i < len(clocks); i++ {
		ids = append(ids, clocks[i].Source)
		sigCopy := make([]byte, len(clocks[i].Sig))
		copy(sigCopy, clocks[i].Sig)
		sigs = append(sigs, sigCopy)
	}
	cer := message.SimplexCert{
		CType: message.SIMPLEXCLOCKCERT,
		View:  content.View,
		IDs:   ids,
		Sigs:  sigs,
	}
	engine.recordKnownClockCert(cer.View)
	engine.viewChangeSync.Broadcast()
	engine.advanceView(cer)
}

func (engine *Simplex_Engine) checkClock(clock message.SimplexMessage) bool {
	if !cryptolib.VerifySig(clock.Source, utils.IntToBytes(clock.View), clock.Sig) {
		p := fmt.Sprintf("[Error] the signature for a clock from view %v and source %v is not verified", clock.View, clock.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	return true
}

// handleViewChangeMsg processes forwarded block/clock certificates and enters the next view.
func (engine *Simplex_Engine) handleViewChangeMsg(content message.SimplexMessage) {
	if content.CertV.View > engine.view.Load() {
		log.Printf("[Error] Directly handling a view-change certificate from a future view.")
		return
	}

	if content.CertV.CType == message.SIMPLEXCLOCKCERT {
		if !content.CertV.VerifyVotes(engine.QuorumSize) {
			return
		}
		engine.recordKnownClockCert(content.CertV.View)
		engine.viewChangeSync.Broadcast()
	}

	// A block certificate can justify entering the next view even if this replica
	// has not received the certified block yet. Only cross-check the block fields
	// when the block is already present locally.
	if content.CertV.CType == message.SIMPLEXBLOCKCERT {
		if engine.hBlockCert.View >= content.CertV.View {
			// The local highest block certificate is already no lower than the forwarded one, so no need to process this one.
			return
		}
		if !content.CertV.VerifyVotes(engine.QuorumSize) {
			return
		}
		block, exist := engine.receivedBlocks.Get(content.CertV.BlockHash)
		if exist && (block.View != content.CertV.View || block.Height != content.CertV.Height) {
			log.Fatalf("[Error] block.View != content.CertV.View || block.Height != content.CertV.Height")
			return
		}
		engine.updateHBlockCert(&content.CertV)
		engine.tryBroadcastFinalizeMsg(content.CertV.View, content.CertV.BlockHash)
	}
	if content.CertV.View < engine.view.Load() {
		return
	}
	engine.advanceView(content.CertV)
}

// advanceView broadcasts the local view-change certificate, enters the next view and starts the leader.
func (engine *Simplex_Engine) advanceView(cert message.SimplexCert) {
	if cert.View != engine.view.Load() {
		return
	}

	if cert.CType == message.SIMPLEXBLOCKCERT {
		engine.updateHBlockCert(&cert)
	} else if cert.CType == message.SIMPLEXCLOCKCERT {
		engine.recordKnownClockCert(cert.View)
	}

	// Forward the quorum certificate so slower replicas can justify the same view transition.
	// When fwdNoCert is enabled (test mode), skip the broadcast to keep n^2 complexity.
	if !config.SXConfig.FwdNoCert {
		msg := message.SimplexMessage{
			Mtype:  message.SIMPLEXMessage_VIEWCHANGE,
			Source: id,
			View:   cert.View,
		}
		msg.CertV.Copy(&cert)
		msgBytes, _ := msg.Serialize()
		if cert.CType == message.SIMPLEXBLOCKCERT {
			log.Printf("[View Change] Broadcasting the certificate for the block of view %v.", cert.View)
		} else if cert.CType == message.SIMPLEXCLOCKCERT {
			log.Printf("[View Change] Broadcasting the certificate for the clock of view %v.", cert.View)
		}
		logSimplexMessageSize("broadcast", message.SIMPLEXMessage_VIEWCHANGE, cert.View, len(msgBytes))
		sender.RBCByteBroadcast(msgBytes, message.Simplex_Msg)
	}

	// Enter the next view locally and wake any messages waiting on the view barrier.
	engine.view.Increment(engine)
	engine.viewChangeSync.Broadcast()

	// If this replica is the new leader, it can immediately propose on the new view.
	v := engine.view.Load()
	leader := engine.leaderIDofView(v)
	p := fmt.Sprintf("[New View] Entering View: %d, Leader: %d", v, leader)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	if leader == id {
		batch := grabRequestBatch()
		log.Println("batchSize:", len(batch))
		engine.propose(v, batch)
	}
}

// finalizeAncestorAndSelf recursively finalizes the block and its ancestors.
func (engine *Simplex_Engine) finalizeAncestorAndSelf(block message.SimplexBlock) {
	// Finalize ancestors first so the ledger is always extended in parent-before-child order.
	if block.HashP != "" && block.HashP != engine.GenesisBlock.Hash {
		parent, exist := engine.receivedBlocks.Get(block.HashP)
		if !exist {
			log.Printf("[Error] The parent block of the block (view %v) to be finalized is not found.", block.View)
			if !engine.unfinalizedBlocks.HasItem(block.HashP) {
				engine.unfinalizedBlocks.AddItem(block.HashP)
			}
		} else if !engine.Ledger.HasItem(block.HashP) {
			engine.finalizeAncestorAndSelf(parent)
			log.Printf("Have finalized Parent Block of view %v. Current block from view %v.", parent.View, block.View)
		}
	}

	// Record the finalized block and clear any deferred-finalization marker.
	engine.Ledger.AddItem(block.Hash)
	if engine.unfinalizedBlocks.HasItem(block.Hash) {
		engine.unfinalizedBlocks.RemoveItem(block.Hash)
	}
	p := fmt.Sprintf("[Finalize] Finalizing Block of view %v", block.View)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	if config.EvalMode() > 0 {
		engine.recordPerformance(block)
	}
}

func (engine *Simplex_Engine) recordPerformance(block message.SimplexBlock) {
	if block.Height == 6 {
		engine.firstBlockTime = block.Timestamp
		engine.totalTxNum = 0
	}
	stime := block.Timestamp - engine.firstBlockTime
	txnum := len(block.OPS)
	engine.totalTxNum += txnum
	etime := utils.MakeTimestamp() - engine.firstBlockTime
	throughput := math.Round(float64(engine.totalTxNum*1000) / float64(etime))
	metrics := communication.ConsensusMetricsSnapshot()
	p1 := fmt.Sprintf("[Performance] the block with (proposer %d, view %d, height %d) proposed at time %d is finalized at time %d and contains %d transactions. Latency:%d ms, Throughput: %v tx/s. "+
		"sent_bytes=%d received_bytes=%d sent_messages=%d received_messages=%d", block.Source, block.View, block.Height, stime, etime, txnum, etime-stime, throughput,
		metrics.SentBytes, metrics.ReceivedBytes, metrics.SentMessages, metrics.ReceivedMessages)
	logging.PrintLog(true, logging.EvaluationLog, p1)
	log.Printf(p1)
}

func (engine *Simplex_Engine) updateHBlockCert(cert *message.SimplexCert) {
	if cert.View > engine.hBlockCert.View {
		engine.hBlockCert.Copy(cert)
		log.Printf("[Update hBlockCert] the hBlockCert is set as a certificate of view %d", engine.hBlockCert.View)
	}
}

func (engine *Simplex_Engine) leaderIDofView(view int) int64 {
	return int64((view - 1) % engine.N)
}

func (engine *Simplex_Engine) checkAvailability(replicaID int64) bool {
	nf := config.SXConfig.NumofMal
	nn := config.FetchNumReplicas()
	switch config.SXConfig.Test {
	case "leader-1h1m":
		if 2*nf+2 < nn {
			log.Fatalf("test param error: leader-1h1m but 2f+2<n. should be 2f+1/2f+2=n")
		}
		if 2*nf+1 == nn {
			return replicaID%2 == 0
		}
		if 2*nf+2 == nn {
			if replicaID%2 == 0 {
				return true
			}
			return replicaID == int64(nn-1)
		}
	case "leader-allh":
		return true
	case "leader-3h1m":
		mn := nn / 4
		if nf < mn {
			log.Fatalf("test param error: leader-3h1m but f<n/4.")
		}
		return replicaID%4 != 3
	case "leader-random-m=n/2":
		mn := (nn - 1) / 2
		if nf < mn {
			log.Fatalf("test param error: leader-random-m=n/2 but f<n/2.")
		}
		faultSequence := engine.randIDSequence[:mn]
		for i := 0; i < len(faultSequence); i++ {
			if replicaID == faultSequence[i] {
				return false
			}
		}
		return true
	case "leader-random-m=n/4":
		mn := nn / 4
		if nf < mn {
			log.Fatalf("test param error: leader-random-m=n/4 but f<n/4.")
		}
		faultSequence := engine.randIDSequence[:mn]
		for i := 0; i < len(faultSequence); i++ {
			if replicaID == faultSequence[i] {
				return false
			}
		}
		return true
	default:
		log.Fatalf("Undefined test type.")
	}
	return true
}

func (engine *Simplex_Engine) checkViewDeltas(infos []ViewDeltaInfo) (bool, error) {
	if len(infos) == 0 {
		return false, errors.New("len(infos) == 0")
	}
	if infos[0].TransitionView != 1 || infos[0].Delta == 0 {
		return false, errors.New("infos[0].TransitionView != 1 || infos[0].Delta == 0")
	}
	lastInfo := infos[0]
	for i := 1; i < len(infos); i++ {
		if lastInfo.TransitionView >= infos[i].TransitionView {
			return false, errors.New("lastInfo.TransitionView >= infos[i].TransitionView")
		}
		if infos[i].Delta == 0 {
			return false, errors.New("infos[i].Delta == 0")
		}
		lastInfo = infos[i]
	}
	return true, nil
}
