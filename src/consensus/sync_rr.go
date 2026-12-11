package consensus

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
	"time"
)

// Protocol from: Optimal Good-case Latency for Rotating Leader Synchronous BFT
// Refer to: https://eprint.iacr.org/2021/1138

var SRREngine *SyncRR_Engine

type Consensus_Engine interface {
}

type SyncRR_Engine struct {
	sync.RWMutex
	GenesisBlock    message.SRRBlock
	Ledger          utils.StringSet           // hashes of finalized blocks.
	receivedBlocks  message.StringSRRBlockMap // (hash, block)
	hBlockCert      message.SRRCert           // the highest block cert
	Delta           int
	EpochDeltas     []SRREpochDeltaInfo
	epoch           SRREpoch // epoch manager
	N               int      // the total number of replicas in the consensus system
	QuorumSize      int      // the quorum size
	F               int      // the number of byzantine replicas
	commitTimers    utils.IntTimerMap
	epochChangeSync *sync.Cond // broadcast epoch change events and trigger waiting goroutines.

	equivBlockInEpoch  utils.IntStringsMap      // (epoch number, equivocation or not)
	latestVotedEpoch   utils.Int64Int64Map      // (id, latest voted epoch)
	receivedVotes      message.StringSRRMsgsMap // (blockHash, the set of votes)
	latestClockedEpoch utils.Int64Int64Map      // (id, latest clocked epoch)
	receivedClocks     message.IntSRRMsgsMap    // (epoch, the set of clocks)
	unfinalizedBlocks  utils.StringSet          // the set of the hashes of unfinalized blocks.

	started           bool  // whether the engine of consensus is started.
	firstBlockTime    int64 // For evaluation. the timestamp of the block of height 1.
	totalTxNum        int   // For evaluation. the accumulative total transaction number.
	lastRecordedEpoch int64
	epochStartTimes   map[int]int64 // (epoch number, timestamp when the epoch started)
	randIDSequence    []int64       // a random sequence of all replicas' IDs.

}

func NewSyncRREngine() *SyncRR_Engine {
	engine := new(SyncRR_Engine)
	d := config.SRRConfig.Delta
	nn := config.FetchNumReplicas()
	nf := config.SRRConfig.NumofMal
	ld := config.SRRConfig.LargeDelta
	lec := config.SRRConfig.LargeEpochCount

	infos := []SRREpochDeltaInfo{}
	if lec == 0 {
		infos = append(infos, SRREpochDeltaInfo{
			transitionEpoch: 1,
			Delta:           d,
		})
		log.Printf("Normal epoch delta is %d ms No large epoch.", d)
	} else if lec > 0 {
		infos = append(infos, SRREpochDeltaInfo{
			transitionEpoch: 1,
			Delta:           ld,
		})
		tepoch := 1 + lec
		infos = append(infos, SRREpochDeltaInfo{
			transitionEpoch: tepoch,
			Delta:           d,
		})
		log.Printf("Large epoch Delta is %d ms, normal epoch Delta is %d ms, transitionEpoch: %d", ld, d, tepoch)
	} else {
		log.Fatalf("largeEpochCount is < 0")
	}
	// engine.EpochDeltas = infos

	seq, err := utils.GenerateNonRepeatingRand(0, n-1, config.SRRConfig.FaultRandSeed)
	if err != nil {
		log.Fatalf("GenerateNonRepeatingRand err: %v", err)
	}
	testType := config.SRRConfig.Test
	if testType == "leader-random-m=n/2" {
		log.Printf("Random fault ID sequence: %v", seq[:(n-1)/2])
	}
	if testType == "leader-random-m=n/4" {
		log.Printf("Random fault ID sequence: %v", seq[:n/4])
	}

	engine.Init(nn, nf, infos, seq)
	return engine
}

func (engine *SyncRR_Engine) Init(n int, f int, infos []SRREpochDeltaInfo, randSeq []int) {
	engine.Lock()
	defer engine.Unlock()
	engine.GenesisBlock = message.SRRBlock{
		Epoch:  -1,
		Height: 0,
		OPS:    nil,
		HashP:  "",
		Hash:   "",
		Sig:    nil,
	}
	engine.GenesisBlock.SetHash()
	engine.Ledger.Init()
	if valid, err := engine.checkEpochDeltas(infos); !valid {
		log.Fatalf("[Error] %v", err)
	}
	engine.EpochDeltas = infos
	engine.Delta = infos[0].Delta

	engine.epoch.Init(infos[0].Delta*7, infos[0].Delta*5)
	engine.hBlockCert.Init(message.SRRBLOCKCERT)
	engine.hBlockCert.BlockHash = engine.GenesisBlock.Hash
	engine.receivedBlocks.Init()
	engine.commitTimers.Init()
	engine.epochChangeSync = sync.NewCond(&sync.Mutex{})
	engine.equivBlockInEpoch.Init()
	engine.latestVotedEpoch.Init()
	engine.receivedVotes.Init()
	engine.latestClockedEpoch.Init()
	engine.receivedClocks.Init()
	engine.unfinalizedBlocks.Init()
	engine.started = false
	engine.totalTxNum = 0
	engine.lastRecordedEpoch = 0
	engine.epochStartTimes = make(map[int]int64)
	engine.firstBlockTime = utils.MakeTimestamp()

	engine.N = n
	engine.F = f
	engine.QuorumSize = f + 1
	if n < 2*f+1 {
		log.Fatalf("[Error] Incorrect config: n<2f+1")
	}
	// log.Printf("n:%d, f:%d, quorum: %d", n, f, engine.QuorumSize)

	engine.randIDSequence = make([]int64, n)
	for i := 0; i < n; i++ {
		engine.randIDSequence[i] = int64(randSeq[i])
	}
}

// The entry function of consensus
func (engine *SyncRR_Engine) StartConsensus() {
	engine.Lock()
	defer engine.Unlock()

	//only for test. Check whether the replica is available or crashed.
	if !engine.checkAvailibility(id) {
		return
	}

	// start the timer for epoch 1
	engine.epoch.StartFirstEpoch(engine, 1)
	engine.started = true
	engine.epochChangeSync.Broadcast()
	e := engine.epoch.Load()
	engine.epochStartTimes[e] = utils.MakeTimestamp() // record the start time of the first epoch
	leader := engine.leaderIDofEpoch(e)
	p := fmt.Sprintf("[New Epoch] Entering Epoch: %d, Leader: %d", e, leader)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)

	// start the leader of epoch 1 and propose the first block.
	if leader == id {
		batch := RequestQueue.GrabWithMaxLenAndClear()
		log.Println("batchSize:", len(batch))
		engine.propose(e, batch)
	}
}

// This func is invoked by the leader to broadcast a new proposal.
// input the current epoch number and the batch of transactions.
func (engine *SyncRR_Engine) propose(e int, batch []pb.RawMessage) {
	parent := message.SRRBlock{}
	var exist bool
	height := 0
	if engine.hBlockCert.BlockHash == engine.GenesisBlock.Hash {
		parent.Copy(&engine.GenesisBlock)
		height = parent.Height + 1
	} else {
		parent, exist = engine.receivedBlocks.Get(engine.hBlockCert.BlockHash)
		if !exist {
			p := fmt.Sprintf("[Warning] When proposing a new block, the block for hCert of epoch %d is not found.", engine.hBlockCert.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			height = engine.hBlockCert.Height + 1 // temporary solution. We assume adversary does not cheat on this parameter.
		} else {
			height = parent.Height + 1
		}
	}

	block := message.SRRBlock{
		Epoch:     e,
		OPS:       batch,
		HashP:     engine.hBlockCert.BlockHash,
		Height:    height,
		Hash:      "",
		Source:    id,
		Sig:       nil,
		Timestamp: utils.MakeTimestamp(),
	}
	block.SetHash()
	p := fmt.Sprintf("[Propose] proposing a block of epoch %v", e)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	msg := message.SyncRRMessage{
		Mtype:         message.SRRMessage_PROPOSAL,
		Block:         block,
		Source:        id,
		Epoch:         e,
		TS:            utils.MakeTimestamp(),
		CertP:         engine.hBlockCert,
		EpochBLockSig: nil,
	}

	// sign on the epoch+block.
	sig := cryptolib.GenSig(id, utils.StringToBytes(utils.IntToString(e)+block.Hash))
	msg.EpochBLockSig = sig
	if !cryptolib.VerifySig(id, utils.StringToBytes(utils.IntToString(e)+block.Hash), msg.EpochBLockSig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}

	// broadcast the proposal message.
	msgbyte, _ := msg.Serialize()
	request, _ := message.SerializeWithSignature(id, msgbyte)
	go engine.HandleSyncRRMessage(request) // this message is first ``received'' by the replica itself.
	sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
}

func (engine *SyncRR_Engine) HandleSyncRRMessage(inputMsg []byte) {
	//only for test. Check whether the replica is available or crashed.
	if !engine.checkAvailibility(id) {
		return
	}

	tmp := message.DeserializeMessageWithSignature(inputMsg)
	input := tmp.Msg
	//TODO: tmp.Sig should be verified.

	content := message.SyncRRMessage{}
	err := content.Deserialize(input)
	if err != nil {
		log.Fatalf("Deserialize SyncRRMessage failed: %v", err)
	}

	mtype := content.Mtype
	source := content.Source
	communication.SetLive(utils.Int64ToString(source))

	// wait for the epoch change to the content.Epoch
	engine.epochChangeSync.L.Lock()
	for content.Epoch > engine.epoch.Load() || engine.started == false {
		engine.epochChangeSync.Wait()
	}
	engine.epochChangeSync.L.Unlock()

	engine.Lock() // this should be after the wait operation to prevent dead lock.
	defer engine.Unlock()
	switch mtype {
	case message.SRRMessage_PROPOSAL:
		engine.handleProposal(content)
	case message.SRRMessage_VOTE:
		engine.handleVote(content)
	case message.SRRMessage_EPOCHANGE:
		engine.handleEpochChangeMsg(content)
	case message.SRRMessage_CLOCK:
		engine.handleClockMsg(content)
	case message.SRRMessage_BLOCKSIG:
		engine.handleBlockSigMsg(content)
	default:
		log.Fatalf("[Error] Unknown message type: %v", mtype)
	}
}

// function to handle SRRMessage_PROPOSAL.
func (engine *SyncRR_Engine) handleProposal(content message.SyncRRMessage) {
	// check the epoch number of the message
	if content.Epoch > engine.epoch.Load() {
		log.Printf("[Error] Directly handling an Proposal message from a future epoch.")
		return
	}

	p := fmt.Sprintf("Processing a proposal of epoch %d", content.Epoch)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)

	// check the validity of proposal.
	valid, err := engine.checkProposal(content)
	if !valid {
		p := fmt.Sprintf("[Error] The proposal of epoch %d is not valid: %v\n", content.Epoch, err)
		log.Printf(p)
		// logging.PrintLog(true, logging.ErrorLog, p)
		return
	}

	// Record the new valid block.
	_, exist := engine.receivedBlocks.Get(content.Block.Hash)
	if exist {
		p = fmt.Sprintf("Receiving the same proposal of epoch %v.", content.Epoch)
		logging.PrintLog(verbose, logging.NormalLog, p)
		log.Printf(p)
		return
	}
	engine.receivedBlocks.Insert(content.Block.Hash, content.Block)
	if engine.unfinalizedBlocks.HasItem(content.Block.Hash) {
		engine.finalizeAncestorAndSelf(content.Block)
	}

	// Check equivocation.
	equivHashs, exist := engine.equivBlockInEpoch.Get(content.Epoch)
	equiv := false
	if len(equivHashs) > 1 {
		equiv = true
	}
	if !exist {
		engine.equivBlockInEpoch.InsertItem(content.Epoch, content.Block.Hash)
		if config.SRRConfig.FwdProposal == true {
			// forward the proposal message.
			msgbyte, err := content.Serialize()
			if err != nil {
				log.Fatalf("[Error] Serialize SyncRRMessage failed: %v", err)
			}
			p = fmt.Sprintf("[Forward] forwarding the received block of epoch %d", content.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
		} else {
			// forward the epochblocksig.
			msg := message.SyncRRMessage{
				Mtype:         message.SRRMessage_BLOCKSIG,
				Epoch:         content.Epoch,
				Hash:          content.Block.Hash,
				EpochBLockSig: content.EpochBLockSig,
			}
			msgbyte, err := msg.Serialize()
			if err != nil {
				logging.PrintLog(true, logging.ErrorLog, "[Vote Error] Not able to serialize the message")
				return
			}
			p = fmt.Sprintf("[Forward] Broadcasting the EpochBlockSig for the block of epoch %v.", content.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
		}
	} else if equiv { // Equivocation is observed.
		// Once this happens, we do not vote in this epoch,
		//no matter whether the replica has voted in this epoch.
		return
	} else { // len(equivHashs) == 1
		// Forward.
		if config.SRRConfig.FwdProposal == true {
			// forward the equivocating proposal message.
			msgbyte, err := content.Serialize()
			if err != nil {
				log.Fatalf("[Error] Serialize SyncRRMessage failed: %v", err)
			}
			p = fmt.Sprintf("[Forward] forwarding the equivocating block of epoch %d", content.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
		} else {
			// forward the epochblocksig.
			msg := message.SyncRRMessage{
				Mtype:         message.SRRMessage_BLOCKSIG,
				Epoch:         content.Epoch,
				Hash:          content.Block.Hash,
				EpochBLockSig: content.EpochBLockSig,
			}
			msgbyte, err := msg.Serialize()
			if err != nil {
				logging.PrintLog(true, logging.ErrorLog, "[Vote Error] Not able to serialize the message")
				return
			}
			p = fmt.Sprintf("[Forward] Broadcasting the EpochBlockSig for the block of epoch %v.", content.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
		}
		if equivHashs[0] != content.Block.Hash { // Equivocation is observed. Record.
			engine.equivBlockInEpoch.InsertItem(content.Epoch, content.Block.Hash)
			engine.onEquivInEpoch(content.Epoch)
			p = fmt.Sprintf("[Warning] The proposal of epoch %d is an equivocating message. Record equivocation.", content.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			return
		} else {
			// This might happen when the proposal is received after receiving the epochblocksig.
			log.Printf("Have received the hash for a block of epoch %d before receiving its proposal.", content.Epoch)
		}
	}

	if content.Epoch < engine.epoch.Load() {
		// only record the proposal but do not vote for it.
		return
	}

	// verify block by vote rule.
	if !engine.verifybyVoteRule(&content.CertP) {
		p = fmt.Sprintf("[Verification Fail] The proposed block (parent.epoch:%d) does not extend the highest blockcert (epoch:%d).", content.CertP.Epoch, engine.hBlockCert.Epoch)
		logging.PrintLog(verbose, logging.NormalLog, p)
		log.Printf(p)
		return
	}

	// Prepare and send vote.
	msg := message.SyncRRMessage{
		Mtype:  message.SRRMessage_VOTE,
		Source: id,
		Hash:   content.Block.Hash,
		Epoch:  content.Epoch,
		Block:  message.SRRBlock{Height: content.Block.Height},
	}
	// sign on the block.
	sig := cryptolib.GenSig(id, utils.StringToBytes(content.Block.Hash))
	msg.Sig = sig // a signature for the voted block, not for the entire message
	if !cryptolib.VerifySig(id, utils.StringToBytes(content.Block.Hash), msg.Sig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}
	msgbyte, err := msg.Serialize()
	if err != nil {
		logging.PrintLog(true, logging.ErrorLog, "[Vote Error] Not able to serialize the message")
		return
	}
	msgwithsig, _ := message.SerializeWithSignature(id, msgbyte)
	// the message is first received by the replica itself.
	go engine.HandleSyncRRMessage(msgwithsig)
	p = fmt.Sprintf("[Vote] Broadcasting the vote for the block of epoch %v.", content.Epoch)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
}

func (engine *SyncRR_Engine) verifybyVoteRule(cert *message.SRRCert) bool {
	if cert.Epoch < engine.hBlockCert.Epoch {
		return false
	}
	return true
}

func (engine *SyncRR_Engine) checkProposal(prop message.SyncRRMessage) (bool, error) {
	// Check block
	// TODO: the sig of block should be verified. (Now the sig of block is unused and nil.)
	if prop.Epoch != prop.Block.Epoch {
		return false, errors.New("prop.Epoch != prop.Block.Epoch")
	}
	if prop.Source != prop.Block.Source || prop.Source != engine.leaderIDofEpoch(prop.Epoch) {
		return false, errors.New("prop.Source != prop.Block.Source || prop.Source != LeaderID(prop.Epoch)")
	}
	if prop.Block.HashP == "" {
		return false, errors.New("prop.Block.HashP == nil")
	} else {
		parent := message.SRRBlock{}
		var exist bool
		parent, exist = engine.receivedBlocks.Get(prop.Block.HashP)
		if !exist && prop.Block.HashP != engine.GenesisBlock.Hash {
			//return false, errors.New("prop.Block.parent is not received && prop.Block.HashP != GenesisBlock.Hash")
			//TODO: we need to wait for the coming of the parent, since there exists a cert for it. (so actually we need to first verify the cert)
			//We temporarily lay aside this part, since it need more complicated mechanism for this waiting.
		} else {
			if prop.Block.HashP == engine.GenesisBlock.Hash {
				parent.Copy(&engine.GenesisBlock)
			}
			if prop.Block.Height != parent.Height+1 || parent.Epoch >= prop.Block.Epoch {
				p := fmt.Sprintf("prop.Block.Height:%d != parent.Height+1:%d || parent.Epoch:%d >= prop.Block.Epoch:%d", prop.Block.Height, parent.Height+1, parent.Epoch, prop.Block.Epoch)
				return false, errors.New(p)
			}
		}
	}
	var b = message.SRRBlock{}
	b.Copy(&prop.Block)
	b.Hash = ""
	b.SetHash()
	if prop.Block.Hash != b.Hash {
		return false, errors.New("prop.Block.Hash != b.Hash")
	}

	// Verify the epochblocksig.
	if !cryptolib.VerifySig(prop.Source, utils.StringToBytes(utils.IntToString(prop.Epoch)+prop.Block.Hash), prop.EpochBLockSig) {
		err := fmt.Sprintf("[Error] the signature for epoch+block from epoch %v and source %v is not verified", prop.Epoch, prop.Source)
		return false, errors.New(err)
	}

	// Check cer
	if prop.CertP.BlockHash != prop.Block.HashP {
		return false, errors.New("prop.CertP.BlockHash != prop.Block.HashP")
	}
	if prop.CertP.BlockHash == engine.GenesisBlock.Hash {
		return true, nil
	}
	if !prop.CertP.VerifyVotes(engine.QuorumSize) {
		return false, errors.New("prop.CertP.VerifyVotes(qrm) == false")
	}

	return true, nil
}

func (engine *SyncRR_Engine) onEquivInEpoch(e int) {
	// stop the commit Timer of epoch e.
	ct, exist := engine.commitTimers.Get(e)
	if !exist {
		return
	}
	ct.Stop()

	// Broadcast a clock message.
	if engine.epoch.Load() > e {
		return
	}
	var msg = message.SyncRRMessage{
		Mtype:  message.SRRMessage_CLOCK,
		Source: id,
		Epoch:  e,
		Sig:    nil,
	}
	// sign on the epoch.
	msg.Sig = cryptolib.GenSig(id, utils.IntToBytes(e))
	if !cryptolib.VerifySig(id, utils.IntToBytes(e), msg.Sig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}
	msgbyte, err := msg.Serialize()
	if err != nil {
		logging.PrintLog(true, logging.ErrorLog, "[Message Error] Not able to serialize the message")
		return
	}
	msgwithsig, _ := message.SerializeWithSignature(id, msgbyte)
	// the message is first received by the replica itself.
	go engine.HandleSyncRRMessage(msgwithsig)
	p := fmt.Sprintf("[Clock] Broadcasting the clock message for the epoch %v (due to Equivocation).", e)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
}

// function to handle SRRMessage_VOTE.
func (engine *SyncRR_Engine) handleVote(content message.SyncRRMessage) {
	// check the epoch number of the message
	if content.Epoch > engine.epoch.Load() {
		log.Printf("[Error] Directly handling an vote message from a future epoch.")
		return
	} else if content.Epoch < engine.epoch.Load() {
		p := fmt.Sprintf("[Warning] Handling a vote message from an old epoch :%d (curent epoch: %d). Ignore it.", content.Epoch, engine.epoch.Load())
		logging.PrintLog(verbose, logging.NormalLog, p)
		return
	}

	// Check the validity of the vote massage.
	if !engine.checkVote(content) {
		return
	}

	// Record the vote message.
	// One replica votes once in one epoch. If two votes are received, the source must be byzantine.
	// In that case, we don't need to process the vote.
	lepoch, exist := engine.latestVotedEpoch.Get(content.Source)
	if exist && lepoch >= int64(content.Epoch) {
		return
	}
	if engine.receivedVotes.GetLen(content.Hash) >= engine.QuorumSize {
		return
	}
	engine.receivedVotes.InsertItem(content.Hash, content)
	engine.latestVotedEpoch.Insert(content.Source, int64(content.Epoch)) // update lepoch
	// log.Printf("engine.receivedVotes.GetLen(content.Hash:%v):%d", content.Hash, engine.receivedVotes.GetLen(content.Hash))
	if engine.receivedVotes.GetLen(content.Hash) >= engine.QuorumSize {
		votes, _ := engine.receivedVotes.Get(content.Hash)
		var ids = make([]int64, 0)
		var sigs = make([][]byte, 0)
		for i := 0; i < len(votes); i++ {
			ids = append(ids, votes[i].Source)
			sigs = append(sigs, votes[i].Sig)
		}
		cer := message.SRRCert{
			CType:     message.SRRBLOCKCERT,
			Epoch:     content.Epoch,
			BlockHash: content.Hash,
			IDs:       ids,
			Sigs:      sigs,
			Height:    content.Block.Height,
		}
		engine.updateHBlockCert(&cer)

		// start commit timer.
		if engine.epoch.NoCommitTimer == nil {
			log.Fatalf("engine.epoch.NoCommitTimer == nil")
		}
		stopped := engine.epoch.NoCommitTimer.Stop()
		if stopped { // stop nocommit timer successfully, which means epoch timer stil > 2Delta
			// Check whether an equivocation in this epoch has been observed.
			equiv := false
			num := engine.equivBlockInEpoch.GetLen(content.Epoch)
			if num > 1 {
				equiv = true
			}
			if equiv {
				return
			}
			_, exist := engine.commitTimers.Get(content.Epoch)
			if exist {
				log.Fatalf("the commit timer for epoch %v has been created. we should have entered epoch %v", content.Epoch, content.Epoch+1)
			}
			var ct *time.Timer = nil
			if config.SRRConfig.ImmediateCommit == false {
				ct = time.AfterFunc(time.Duration(2*engine.Delta)*time.Millisecond, func() {
					engine.TryFinalize(cer)
				})
			} else {
				ct = time.AfterFunc(time.Duration(0)*time.Millisecond, func() {
					engine.TryFinalize(cer)
				})
			}
			engine.commitTimers.Insert(content.Epoch, ct)
		} else {
			log.Printf("[Warning] the epoch.NoCommitTimer of epoch %d has already stopped, the block will not be finalized.", content.Epoch)
		}

		// change to the next epoch
		engine.epochChange(cer)
	}
}

func (engine *SyncRR_Engine) TryFinalize(blockcert message.SRRCert) {
	engine.Lock()
	defer engine.Unlock()
	// Check equivocation again.
	equiv := false
	num := engine.equivBlockInEpoch.GetLen(blockcert.Epoch)
	if num > 1 {
		equiv = true
	}
	if equiv {
		return
	}

	block, exist := engine.receivedBlocks.Get(blockcert.BlockHash)
	if !exist {
		log.Printf("[Error] Not able to find the block of epoch %d when trying to finalize.", blockcert.Epoch)
		return
	}

	// finalize block.
	engine.finalizeAncestorAndSelf(block)
}

// This is a recursive function to finalize the chain led by the block.
func (engine *SyncRR_Engine) finalizeAncestorAndSelf(block message.SRRBlock) {
	if engine.Ledger.HasItem(block.Hash) {
		return
	}
	// Finalize ancestors.
	if block.HashP != "" && block.HashP != engine.GenesisBlock.Hash {
		parent, exist := engine.receivedBlocks.Get(block.HashP)
		if !exist {
			log.Printf("[Error] The parent block of the block (epoch %v)"+
				" to be finalized is not found.", block.Epoch)
			if !engine.unfinalizedBlocks.HasItem(block.HashP) {
				engine.unfinalizedBlocks.AddItem(block.HashP)
			}
		} else {
			finalized := engine.Ledger.HasItem(block.HashP)
			if !finalized {
				engine.finalizeAncestorAndSelf(parent)
				log.Printf("Have finalized Parent Block of epoch %v. "+
					"Current block from epoch %v.", parent.Epoch, block.Epoch)
			}
		}
	}

	// Finalize the block itself.
	//TODO: persist the finalized Block.
	engine.Ledger.AddItem(block.Hash)
	if engine.unfinalizedBlocks.HasItem(block.Hash) {
		engine.unfinalizedBlocks.RemoveItem(block.Hash)
	}
	p := fmt.Sprintf("[Finalize] Finalizing Block of epoch %v", block.Epoch)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	if config.EvalMode() > 0 {
		engine.recordPerformance(block)
	}
}

func (engine *SyncRR_Engine) recordPerformance(block message.SRRBlock) {
	if block.Height == 6 { // In WAN, the block of height 1 might timeout and be not finalized.
		//So We count the performance from the block of height 6.
		engine.firstBlockTime = block.Timestamp
		engine.totalTxNum = 0
		engine.lastRecordedEpoch = int64(block.Epoch)
	}

	etime := utils.MakeTimestamp() - engine.firstBlockTime

	// Fill in virtual transaction records for skipped epochs (where the leader crashed and no block was proposed).
	if config.RecordVirtualTxInfo() && engine.lastRecordedEpoch > 0 {
		for e := engine.lastRecordedEpoch + 1; e < int64(block.Epoch); e++ {
			leader := engine.leaderIDofEpoch(int(e))
			epochStartTime := int64(0)
			if t, ok := engine.epochStartTimes[int(e)]; ok {
				epochStartTime = t - engine.firstBlockTime
			}
			p1 := fmt.Sprintf("[Performance] the transaction with (proposer %d, epoch/slot %d, height %d) "+
				"proposed at time %d is finalized at time %d and contains %d transactions. Latency:%d ms, Throughput: %d tx/s.",
				leader, e, block.Height, epochStartTime, etime, 0, etime-epochStartTime, 0)
			logging.PrintLog(true, logging.EvaluationLog, p1)
			p2 := fmt.Sprintf("[Performance] the transaction with (proposer %d, slot %d, height %d) "+
				"is finalized and contains %d transactions. Latency:%d ms, Throughput: %d tx/s.",
				leader, e, block.Height, 0, etime-epochStartTime, 0)
			log.Printf(p2)
		}
	}

	stime := block.Timestamp - engine.firstBlockTime
	txnum := len(block.OPS)
	engine.totalTxNum += txnum
	etime = utils.MakeTimestamp() - engine.firstBlockTime
	source := block.Source
	throughput := math.Round(float64(engine.totalTxNum*1000) / float64(etime-0))
	//p1 := fmt.Sprintf("[Performance] the block of height %d proposed by %d at time %d is finalized" +
	//	" at time %d and contains %d transactions. Latency:%d ms, Throughput: %v tx/s.",
	//	block.Height, source, stime, etime, txnum, etime-stime, throughput)
	p1 := fmt.Sprintf("[Performance] the block with "+
		"(proposer %d, epoch/slot %d, height %d) proposed at time %d "+
		"is finalized at time %d and contains %d transactions. Latency:%d ms, Throughput: %v tx/s.",
		source, block.Epoch, block.Height, stime, etime, txnum, etime-stime, throughput)
	logging.PrintLog(true, logging.EvaluationLog, p1)
	p2 := fmt.Sprintf("[Performance] the block with (proposer %d, epoch %d, height %d)"+
		" is finalized and contains %d transactions. Latency:%d ms, Throughput: %d*1000/%d = %v tx/s.",
		source, block.Epoch, block.Height, txnum, etime-stime, engine.totalTxNum, etime, throughput)
	log.Printf(p2)

	// Update lastRecordedEpoch to the latest epoch that has been recorded.
	if engine.lastRecordedEpoch > 0 && int64(block.Epoch) > engine.lastRecordedEpoch {
		engine.lastRecordedEpoch = int64(block.Epoch)
	}
}

func (engine *SyncRR_Engine) updateHBlockCert(cert *message.SRRCert) {
	if cert.Epoch > engine.hBlockCert.Epoch {
		engine.hBlockCert.Copy(cert)
		hser, _ := engine.hBlockCert.Serialize()
		cser, _ := cert.Serialize()
		if string(hser) != string(cser) {
			log.Fatalf("string(hser) != string(cser)")
		}
		p := fmt.Sprintf("[Update hBlockCert] the hBlockCert is set as a certificate of epoch %d", engine.hBlockCert.Epoch)
		logging.PrintLog(verbose, logging.NormalLog, p)
		log.Printf(p)
	}
}

func (engine *SyncRR_Engine) checkVote(vote message.SyncRRMessage) bool {
	block, exist := engine.receivedBlocks.Get(vote.Hash)
	if !exist { // this rule is not necessary.
		p := fmt.Sprintf("[Warning] Not able to find the block corresponding to the vote")
		logging.PrintLog(verbose, logging.NormalLog, p)
		// log.Printf(p)
	} else {
		if vote.Epoch != block.Epoch {
			return false
		}
	}
	// TODO: acturally, the voter should sign the block plus the epoch number, instead of only the hash of the block.
	// Verify the signature. Necessary rule.
	if !cryptolib.VerifySig(vote.Source, utils.StringToBytes(vote.Hash), vote.Sig) {
		p := fmt.Sprintf("[Error] the signature for a vote from epoch %v and source %v is not verified", vote.Epoch, vote.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	return true
}

func (engine *SyncRR_Engine) handleEpochChangeMsg(content message.SyncRRMessage) {
	// check the epoch number of the message
	if content.CertE.Epoch > engine.epoch.Load() {
		log.Printf("[Error] Directly handling an epoch change message from a future epoch.")
		return
	} else if content.CertE.Epoch < engine.epoch.Load() {
		p := fmt.Sprintf("[Warning] Handling an epoch change message from an old epoch :%d (curent epoch: %d). Ignore it.", content.CertE.Epoch, engine.epoch.Load())
		logging.PrintLog(verbose, logging.NormalLog, p)
		return
	}

	// Check the validity of the certificate.
	if !content.CertE.VerifyVotes(engine.QuorumSize) {
		return
	}
	if content.CertE.CType == message.SRRBLOCKCERT {
		// Check validity.
		block, exist := engine.receivedBlocks.Get(content.CertE.BlockHash)
		if !exist {
			p := fmt.Sprintf("[Warning] Not able to find the block when receiving the certificate of epoch %v.", content.CertE.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			// log.Printf(p)
		} else {
			if block.Epoch != content.CertE.Epoch || block.Height != content.CertE.Height {
				log.Fatalf("[Error] block.Epoch != content.CertE.Epoch || block.Height != content.CertE.Height. The certidicate might was wrongly generated. Check the code.")
				return
			}
		}
		engine.updateHBlockCert(&content.CertE)
		// start commit timer.
		stopped := engine.epoch.NoCommitTimer.Stop()
		if stopped { // stop nocommit timer successfully, which means epoch timer stil > 2Delta
			// Check whether an equivocation in this epoch has been observed.
			equiv := false
			num := engine.equivBlockInEpoch.GetLen(content.CertE.Epoch)
			if num > 1 {
				equiv = true
			}
			if equiv {
				return
			}
			_, exist = engine.commitTimers.Get(content.CertE.Epoch)
			if exist {
				log.Fatalf("the commit timer for epoch %v has been created. we should have entered epoch %v", content.CertE.Epoch, content.CertE.Epoch+1)
			}
			var ct *time.Timer = nil
			if config.SRRConfig.ImmediateCommit == false {
				ct = time.AfterFunc(time.Duration(2*engine.Delta)*time.Millisecond, func() {
					engine.TryFinalize(content.CertE)
				})
			} else {
				ct = time.AfterFunc(time.Duration(0)*time.Millisecond, func() {
					engine.TryFinalize(content.CertE)
				})
			}
			engine.commitTimers.Insert(content.CertE.Epoch, ct)
		} else {
			log.Printf("[Warning] the epoch.NoCommitTimer of epoch %d has already stopped, the block will not be finalized.", content.Epoch)
		}
		engine.epochChange(content.CertE)
	} else if content.CertE.CType == message.SRRCLOCKCERT {
		engine.epochChange(content.CertE)
	} else {
		p := fmt.Sprintf("[Error] Received invalid certificate type.")
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Printf(p)
	}
}

// Broadcast epoch change message, increment the epoch, enter the next epoch, and propose new block (if is the leader).
func (engine *SyncRR_Engine) epochChange(cert message.SRRCert) {
	// Check whether cert.epoch == current epoch
	if cert.Epoch != engine.epoch.Load() {
		log.Printf("[Error] Processing an epoch certificate in an epoch != CerE.epoch. Check the code.")
		return
	}

	// send the epoch change message.
	msg := message.SyncRRMessage{
		Mtype:  message.SRRMessage_EPOCHANGE,
		Source: id,
		Epoch:  cert.Epoch,
		CertE:  cert,
	}
	msgbyte, _ := msg.Serialize()
	var p string
	if cert.CType == message.SRRBLOCKCERT {
		p = fmt.Sprintf("[Epoch Change] Broadcasting the certificate for the block of epoch %v.", cert.Epoch)
	} else if cert.CType == message.SRRCLOCKCERT {
		p = fmt.Sprintf("[Epoch Change] Broadcasting the certificate for the clock of epoch %v.", cert.Epoch)
	}
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)

	// enter the next epoch.
	engine.epoch.Increment(engine)
	// signal all goroutines that wait for epoch change events.
	engine.epochChangeSync.Broadcast()

	// start the leader and propose the block.
	e := engine.epoch.Load()
	engine.epochStartTimes[e] = utils.MakeTimestamp() // record the start time of the new epoch
	leader := engine.leaderIDofEpoch(e)
	p = fmt.Sprintf("[New Epoch] Entering Epoch: %d, Leader: %d", e, leader)
	logging.PrintLog(verbose, logging.NormalLog, p)
	log.Printf(p)
	if leader == id {
		batch := RequestQueue.GrabWithMaxLenAndClear()
		log.Println("batchSize:", len(batch))
		if engine.hBlockCert.Epoch == e-1 {
			engine.propose(e, batch)
		} else if engine.hBlockCert.Epoch < e-1 {
			// wait for 2Delta to collect replicas' highest block certificate.
			time.AfterFunc(time.Duration(2*engine.Delta)*time.Millisecond, func() {
				engine.Lock()
				engine.propose(e, batch)
				engine.Unlock()
			})
		} else {
			log.Fatalf("[Error] When entering epoch: %d, engine.hBlockCert.Epoch > %d", e, e-1)
		}
	}
}

// The callback function invoked when the epoch timer expires.
func (engine *SyncRR_Engine) OnEpochTimerExpire(epoch int) {
	engine.Lock()
	defer engine.Unlock()
	if engine.epoch.Load() > epoch {
		// Note that when this function is invoked, it is possible that engine.epoch > epoch.
		// In this case, do nothing.
		return
	}
	if stopped := engine.epoch.EpochTimer.Stop(); stopped {
		log.Fatalf("[Error] The epoch timer is not expired but the callback function is invoked.")
	} else {
		// send <clock> message.
		var msg = message.SyncRRMessage{
			Mtype:  message.SRRMessage_CLOCK,
			Source: id,
			Epoch:  epoch,
			Sig:    nil,
		}
		// sign on the epoch.
		msg.Sig = cryptolib.GenSig(id, utils.IntToBytes(epoch))
		if !cryptolib.VerifySig(id, utils.IntToBytes(epoch), msg.Sig) {
			p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
			logging.PrintLog(true, logging.ErrorLog, p)
			log.Fatalf(p)
			return
		}
		msgbyte, err := msg.Serialize()
		if err != nil {
			logging.PrintLog(true, logging.ErrorLog, "[Message Error] Not able to serialize the message")
			return
		}
		msgwithsig, _ := message.SerializeWithSignature(id, msgbyte)
		// the message is first received by the replica itself.
		go engine.HandleSyncRRMessage(msgwithsig)
		p := fmt.Sprintf("[Clock] Broadcasting the clock message for the epoch %v. (due to Epoch Timer Expiration)", epoch)
		logging.PrintLog(verbose, logging.NormalLog, p)
		log.Printf(p)
		sender.RBCByteBroadcast(msgbyte, message.SyncRR_Msg)
	}
}

func (engine *SyncRR_Engine) handleClockMsg(content message.SyncRRMessage) {
	//log.Printf("receive clock msg from %d", content.Source)
	// check the epoch number of the message
	if content.Epoch > engine.epoch.Load() {
		log.Printf("[Error] Directly handling an clock message from a future epoch.")
		return
	} else if content.Epoch < engine.epoch.Load() {
		p := fmt.Sprintf("[Warning] Handling a clock message from an old epoch :%d (curent epoch: %d). Ignore it.", content.Epoch, engine.epoch.Load())
		logging.PrintLog(verbose, logging.NormalLog, p)
		return
	}
	// Check the validity of the clock massage.
	if !engine.checkClock(content) {
		return
	}

	// Record the clock message.
	// One replica sends clock once in one epoch.
	lepoch, exist := engine.latestClockedEpoch.Get(content.Source)
	if exist && lepoch >= int64(content.Epoch) {
		return
	}
	if engine.receivedClocks.GetLen(content.Epoch) >= engine.QuorumSize {
		return
	}
	engine.receivedClocks.InsertItem(content.Epoch, content)

	engine.latestClockedEpoch.Insert(content.Source, int64(content.Epoch))
	// log.Printf("engine.receivedClocks.GetLen(content.Epoch:%v):%d", content.Epoch, engine.receivedClocks.GetLen(content.Epoch))
	if engine.receivedClocks.GetLen(content.Epoch) >= engine.QuorumSize {
		clocks, _ := engine.receivedClocks.Get(content.Epoch)
		var ids = make([]int64, 0)
		var sigs = make([][]byte, 0)
		for i := 0; i < len(clocks); i++ {
			ids = append(ids, clocks[i].Source)
			sigs = append(sigs, clocks[i].Sig)
		}
		cer := message.SRRCert{
			CType: message.SRRCLOCKCERT,
			Epoch: content.Epoch,
			IDs:   ids,
			Sigs:  sigs,
		}
		engine.epochChange(cer)
	}
}

func (engine *SyncRR_Engine) checkClock(clock message.SyncRRMessage) bool {
	// Verify the signature. Necessary rule.
	if !cryptolib.VerifySig(clock.Source, utils.IntToBytes(clock.Epoch), clock.Sig) {
		p := fmt.Sprintf("[Error] the signature for a clock from epoch %v and source %v is not verified", clock.Epoch, clock.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	return true
}

func (engine *SyncRR_Engine) handleBlockSigMsg(content message.SyncRRMessage) {
	// check the epoch number of the message
	if content.Epoch > engine.epoch.Load() {
		log.Printf("[Error] Directly handling an BlockSig message from a future epoch.")
		return
	}

	// Verify the epochblocksig.
	leader := engine.leaderIDofEpoch(content.Epoch)
	if !cryptolib.VerifySig(leader, utils.StringToBytes(utils.IntToString(content.Epoch)+content.Hash), content.EpochBLockSig) {
		log.Fatalf("[Warning] EpochBlockSig from leader %v epoch %v is not verified.", leader, content.Epoch)
		return
	}

	// Check equivocation and Record.
	equivHashs, exist := engine.equivBlockInEpoch.Get(content.Epoch)
	equiv := false
	if len(equivHashs) > 1 {
		equiv = true
	}
	if !exist {
		engine.equivBlockInEpoch.InsertItem(content.Epoch, content.Hash)
	} else if equiv { // Equivocation is observed.
		// Once this happens, we do not vote in this epoch,
		//no matter whether the replica has voted in this epoch.
		return
	} else { // len(equivHashs) == 1
		if equivHashs[0] != content.Hash { // Equivocation is observed. Record.
			engine.equivBlockInEpoch.InsertItem(content.Epoch, content.Hash)
			engine.onEquivInEpoch(content.Epoch)
			p := fmt.Sprintf("[Warning] The proposal of epoch %d is an equivocating message. Record equivocation.", content.Epoch)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			return
		}
	}
}

func (engine *SyncRR_Engine) leaderIDofEpoch(e int) int64 {
	if config.FetchRandomLeaderElection() {
		nn := config.FetchNumReplicas()
		seed := utils.DeriveDeterministicSeed(config.FetchLeaderRandSeed(), int64(e))
		seq, err := utils.GenerateNonRepeatingRand(0, nn-1, seed)
		if err != nil {
			log.Fatalf("[Error] GenerateNonRepeatingRand in leaderIDofEpoch err: %v", err)
		}
		return int64(seq[0])
	}
	return int64((e - 1) % engine.N)
}

func (engine *SyncRR_Engine) checkAvailibility(id int64) bool {
	nf := config.SRRConfig.NumofMal
	nn := config.FetchNumReplicas()
	switch config.SRRConfig.Test {
	case "leader-1h1m":
		if 2*nf+2 < nn {
			log.Fatalf("test param error: leader-1h1m but 2f+2<n. should be 2f+1/2f+2=n")
		}
		if 2*nf+1 == nn {
			if id%2 == 0 {
				return true
			}
			return false
		} else if 2*nf+2 == nn {
			if id%2 == 0 {
				return true
			}
			if id == int64(nn-1) {
				return true
			}
			return false
		}
	case "leader-allh":
		return true
	case "leader-3h1m":
		mn := nn / 4
		if nf < mn {
			log.Fatalf("test param error: leader-3h1m but f<n/4.")
		}
		if id%4 == 3 {
			return false
		}
		return true
	case "leader-random-m=n/2":
		mn := (nn - 1) / 2
		if nf < mn {
			log.Fatalf("test param error: leader-random-m=n/2 but f<n/2.")
		}
		faultSequence := engine.randIDSequence[:mn]
		for i := 0; i < len(faultSequence); i++ {
			if id == faultSequence[i] {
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
			if id == faultSequence[i] {
				return false
			}
		}
		return true
	default:
		log.Fatalf("Undefined test type.")
	}
	return true
}

func (engine *SyncRR_Engine) checkEpochDeltas(infos []SRREpochDeltaInfo) (bool, error) {
	if len(infos) == 0 {
		return false, errors.New("len(infos) == 0")
	}
	first_delta := infos[0]
	if infos[0].transitionEpoch != 1 || infos[0].Delta == 0 {
		return false, errors.New("infos[0].transitionEpoch != 1 || infos[0].Delta == 0")
	}
	last_delta := first_delta
	for i := 1; i < len(infos); i++ {
		if last_delta.transitionEpoch >= infos[i].transitionEpoch {
			return false, errors.New("last_delta.transitionEpoch >= infos[i].transitionEpoch")
		}
		if infos[i].Delta == 0 {
			return false, errors.New("infos[i].Delta == 0")
		}
		last_delta = infos[i]
	}
	return true, nil
}

type SRREpoch struct {
	inner         int
	durationBound int         // millisecond. The length of the epoch.
	commitBound   int         // millisecond. The duration where replicas can start commit timers.
	EpochTimer    *time.Timer // 7Delta. When the timer expires, the epoch ends. (but not directly enter the next epoch).
	NoCommitTimer *time.Timer // 5Delta. When the timer expires, No commit timer in this epoch can be started.
	sync.RWMutex
}

type SRREpochDeltaInfo struct {
	Delta           int
	transitionEpoch int // the epoch from where Delta changes to Delta.
}

func (s *SRREpoch) Init(db int, cb int) {
	s.Lock()
	defer s.Unlock()
	s.inner = 1 // we'd better not set the first number (which is meaningful) as the default number of golang.
	s.durationBound = db
	s.commitBound = cb
}

// load the slot number.
func (s *SRREpoch) Load() int {
	s.RLock()
	defer s.RUnlock()
	return s.inner
}

// This function sets the first epoch and starts the epoch timer.
// Utility: This function is only expected to start the timer of the first epoch.
func (s *SRREpoch) StartFirstEpoch(engine *SyncRR_Engine, fepoch int) {
	s.Lock()
	defer s.Unlock()
	s.inner = fepoch
	s.EpochTimer = time.AfterFunc(time.Duration(s.durationBound)*time.Millisecond, func() {
		engine.OnEpochTimerExpire(fepoch)
	})
	s.NoCommitTimer = time.NewTimer(time.Duration(s.commitBound) * time.Millisecond)
}

// get the upper bound of an epoch's duration.
func (s *SRREpoch) GetDurationBound() int {
	return s.durationBound
}

// increment the slot number and reset the timer for the new epoch.
func (s *SRREpoch) Increment(engine *SyncRR_Engine) {
	s.Lock()
	defer s.Unlock()

	s.EpochTimer.Stop()
	s.NoCommitTimer.Stop() // no more commit in epoch e.

	s.inner = s.inner + 1
	for i := 0; i < len(engine.EpochDeltas); i++ {
		if s.inner < engine.EpochDeltas[i].transitionEpoch {
			break
		}
		if s.inner == engine.EpochDeltas[i].transitionEpoch {
			engine.Delta = engine.EpochDeltas[i].Delta
			s.durationBound = engine.Delta * 7
			s.commitBound = engine.Delta * 5
			log.Printf("Change Delta to %d ms, durationBound to %d ms, commitBound to %d ms", engine.Delta, s.durationBound, s.commitBound)
			break
		}
	}

	// start a new timer for the new epoch
	s.EpochTimer = time.AfterFunc(time.Duration(s.durationBound)*time.Millisecond, func() {
		engine.OnEpochTimerExpire(s.inner)
	})
	s.NoCommitTimer = time.NewTimer(time.Duration(s.commitBound) * time.Millisecond)
}
