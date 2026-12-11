package humbird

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
	"sync"
	"time"
)

var HB2Engine *Humbird2_Engine

func humbird2MessageTypeName(mtype message.HBMessageType) string {
	switch mtype {
	case message.HBMessage_PROPOSAL:
		return "proposal"
	case message.HBMessage_VOTE:
		return "vote"
	case message.HBMessage_CERC:
		return "cerc"
	case message.HBMessage_COMMIT:
		return "commit"
	default:
		return "unknown"
	}
}

func logHumbird2MessageSize(direction string, mtype message.HBMessageType, slot int64, size int) {
	if verbose {
		log.Printf("[Message Size] protocol=humbird-2 direction=%s type=%s slot=%d bytes=%d", direction, humbird2MessageTypeName(mtype), slot, size)
	}
}

type Humbird2_Engine struct {
	sync.RWMutex
	slot              Slot
	forkChoice        ForkChoiceRule
	uncleBlock        message.HBBlock
	seenProposalSlots utils.Int64Int64Map      // (slot number, source of the valid proposal observed in the slot)
	receivedBlocks    message.StringHBBlockMap // (hash, serialized block)
	latestVotedSlot   utils.Int64Int64Map      // (id, latest voted slot)
	receivedVotes     message.StringHBMsgsMap  // (blockHash, the slice of votes)
	latestCommitSlot  utils.Int64Int64Map      // (id, latest committed slot)
	receivedCommits   message.StringHBMsgsMap  // (blockHash, the slice of commits)
	ledger            utils.StringSet          // (hashes of finalized blocks)
	unfinalizedBlocks utils.StringStringMap    // (hash of the unfinalized block which is not received, "canonical" or "uncle")
	proposedSlot      int64                    // the highest slot where the replica has proposed a block.
	packedBlocks      message.Int64HBBlockMap  // (slot number, the block which has been packed in advance.)
	packedProposals   utils.StringBytesMap     // (string(slot), the bytes of the proposal which has been packed in advance)
	started           bool                     // whether the humbird-2 is started
	slotStart         *sync.Cond               // control the handler function to wait for the start of the consensus or the start of a new slot.
	sentVoteSlot      int64
	sentCommitSlot    int64
	firstBlockTime    int64
	totalTxNum        int
	randIDSequence    []int64
}

func NewHumbird2Engine() *Humbird2_Engine {
	engine := new(Humbird2_Engine)
	engine.Init(config.FetchNumReplicas(), engine.hbConfig().NumOfMal)
	return engine
}

func (engine *Humbird2_Engine) hbConfig() config.Humbird2Config {
	return config.HB2Config
}

func (engine *Humbird2_Engine) Init(replicaNum int, byzNum int) {
	engine.Lock()
	defer engine.Unlock()

	initGenesisBlock()
	engine.forkChoice.Init()
	engine.uncleBlock = message.HBBlock{}
	engine.uncleBlock.Copy(&GenesisBlock)

	engine.seenProposalSlots.Init()
	engine.receivedBlocks.Init()
	engine.latestVotedSlot.Init()
	engine.receivedVotes.Init()
	engine.latestCommitSlot.Init()
	engine.receivedCommits.Init()
	engine.ledger.Init()
	engine.unfinalizedBlocks.Init()
	engine.proposedSlot = -1
	engine.packedBlocks.Init()
	engine.packedProposals.Init()
	engine.started = false
	engine.sentVoteSlot = -1
	engine.sentCommitSlot = -1
	engine.slotStart = sync.NewCond(&sync.Mutex{})
	cryptolib.StartECDSA(id)

	if 3*byzNum+1 > replicaNum {
		log.Fatalf("[Error] Incorrect config: n<3f+1")
	}

	d1 := engine.hbConfig().Delta
	d2 := engine.hbConfig().Delta
	d := 2 * engine.hbConfig().Delta
	ld1 := engine.hbConfig().LargeDelta
	ld2 := engine.hbConfig().LargeDelta
	ld := 2 * engine.hbConfig().LargeDelta
	lsc := engine.hbConfig().LargeSlotCount
	slotDurations := []SlotDurationInfo{}
	if lsc == 0 {
		slotDurations = append(slotDurations, SlotDurationInfo{
			TransitionTimestamp: 0,
			TransitionSlot:      0,
			SlotDuration:        d,
			SlotDelta1:          d1,
			SlotDelta2:          d2,
		})
		log.Printf("Normal slot duration is %d ms No large slot.", d)
	} else if lsc > 0 {
		slotDurations = append(slotDurations, SlotDurationInfo{
			TransitionTimestamp: 0,
			TransitionSlot:      0,
			SlotDuration:        ld,
			SlotDelta1:          ld1,
			SlotDelta2:          ld2,
		})
		tslot := GenesisTime/int64(ld) + int64(lsc) + 1
		ttime := tslot * int64(ld)
		slotDurations = append(slotDurations, SlotDurationInfo{
			TransitionTimestamp: ttime,
			TransitionSlot:      tslot,
			SlotDuration:        d,
			SlotDelta1:          d1,
			SlotDelta2:          d2,
		})
		log.Printf("Large slot duration is %d ms, normal slot duration is %d ms, transition_slot: %d", ld, d, tslot)
	} else {
		log.Fatalf("largeSlotCount is < 0")
	}
	engine.slot.Init(slotDurations)

	engine.totalTxNum = 0
	engine.firstBlockTime = utils.MakeTimestamp()

	if engine.hbConfig().Test == "leader-random-m=n/2" || engine.hbConfig().Test == "leader-random-m=n/4" {
		seq, err := utils.GenerateNonRepeatingRand(0, n-1, engine.hbConfig().FaultRandSeed)
		if err != nil {
			log.Fatalf("GenerateNonRepeatingRand err: %v", err)
		}
		engine.randIDSequence = make([]int64, n)
		for i := 0; i < n; i++ {
			engine.randIDSequence[i] = int64(seq[i])
		}
		testType := engine.hbConfig().Test
		if testType == "leader-random-m=n/2" {
			log.Printf("Random fault ID sequence: %v", engine.randIDSequence[:(n-1)/2])
		}
		if testType == "leader-random-m=n/4" {
			log.Printf("Random fault ID sequence: %v", engine.randIDSequence[:n/4])
		}
	}
}

func (engine *Humbird2_Engine) StartConsensus() {
	engine.Lock()
	defer engine.Unlock()

	engine.slot.Calibrate()
	engine.startSlotTimer()
	engine.started = true
	// signal all goroutines that wait for the start of the consensus.
	engine.slotStart.Broadcast()
}

func (engine *Humbird2_Engine) HandleMessage(inputMsg []byte) {
	if !engine.checkAvailability(id) {
		return
	}

	tmp := message.DeserializeMessageWithSignature(inputMsg)
	input := tmp.Msg
	content := message.HumbirdMessage{}
	err := content.Deserialize(input)
	if err != nil {
		log.Fatalf("Deserialize HumbirdMessage failed: %v", err)
	}
	logHumbird2MessageSize("receive", content.Mtype, content.Slot, len(input))
	communication.SetLive(utils.Int64ToString(content.Source))

	engine.slotStart.L.Lock()
	for content.Slot > engine.slot.Load() || !engine.started {
		switch content.Mtype {
		case message.HBMessage_PROPOSAL:
			log.Printf("Receiving a %v message. content.Slot:%d > slot.Load():%d.", "HBMessage_PROPOSAL", content.Slot, engine.slot.Load())
		case message.HBMessage_VOTE:
			log.Printf("Receiving a %v message. content.Slot:%d > slot.Load():%d || started:%v == false. Wait for the correct slot.", "HBMessage_VOTE", content.Slot, engine.slot.Load(), engine.started)
		}
		engine.slotStart.Wait()
	}
	engine.slotStart.L.Unlock()

	engine.Lock()
	defer engine.Unlock()

	switch content.Mtype {
	case message.HBMessage_PROPOSAL:
		engine.handleProposal(&content)
	case message.HBMessage_VOTE:
		engine.handleVote(&content)
	case message.HBMessage_CERC:
		engine.handleCerCMsg(&content)
	case message.HBMessage_COMMIT:
		engine.handleCommitMsg(&content)
	}
}

// This func starts a timer for the current slot.
// When the timer for the current slot expires, handler function starts another timer for the next slot.
// SO this func starts the slot mechanism which changes after fixed duration and
// realizes the main cycle of the Humbird-2 consensus.
func (engine *Humbird2_Engine) startSlotTimer() {
	redur := engine.slot.RemainingToNext()
	time.AfterFunc(time.Duration(redur)*time.Millisecond, func() {
		engine.onSlotTimerExpire()
	})
}

// the handler function invoked when the slot timer expires.
func (engine *Humbird2_Engine) onSlotTimerExpire() {
	engine.Lock()
	defer engine.Unlock()

	if engine.slot.RemainingToNext() == 0 {
		engine.slot.Increment()
		engine.tryUpdateHeadOnSlotTransition()
		// signal all goroutines that wait for new slot events.
		engine.slotStart.Broadcast()
		t := engine.slot.Load()
		proposer := engine.proposerID(t)
		log.Printf("[New Slot] Entering Slot: %d, Proposer: %d", engine.slot.Load(), proposer)
		if engine.proposedSlot < t && proposer == id {
			var proposalBytes []byte
			if engine.hbConfig().OptimizeFor1h1m {
				block, exist := engine.packedBlocks.Get(t)
				if exist && block.HashP == engine.forkChoice.CerC.BlockHash {
					if t%2 == 1 {
						proposalBytes, _ = engine.packedProposals.Get(utils.Int64ToString(t))
					} else {
						log.Fatalf("[Warning] Why is a block of an even slot %d packed in advance? We only allow a proposer pack its block of its odd slot when the previous proposer is crashed.", t)
						return
					}
				}
			}

			gt := utils.MakeTimestamp()
			var batch []pb.RawMessage
			if proposalBytes == nil {
				batch = RequestQueue.GrabWithMaxLenAndClear()
				log.Println("batchSize:", len(batch))
			}
			engine.propose(proposalBytes, t, gt, batch)
		}

		if engine.hbConfig().OptimizeFor1h1m && t%2 == 0 && engine.proposerID(t+1) == id {
			// Check whether the proposer has proposed a block in its first (i.e. odd) slot
			if !engine.checkAvailability(id) {
				return
			}
			_, exist := engine.seenProposalSlots.Get(t - 1)
			if !exist {
				log.Printf("Replica %d: The proposer:%d of slot %d seems to be crashed. Try to pack the block of slot %d in slot %d.", id, proposer, t-1, t+1, t)
				batch := RequestQueue.GrabWithMaxLenAndClear()
				log.Println("batchSize:", len(batch))
				gt, _ := engine.slot.GetEndTime()
				block, msgBytes := engine.packProposal(t+1, gt, batch)
				engine.packedBlocks.Insert(t+1, block)
				engine.packedProposals.Insert(utils.Int64ToString(t+1), msgBytes)
			}
		}
	}

	engine.startSlotTimer()
}

func (engine *Humbird2_Engine) tryUpdateHeadOnSlotTransition() {
	engine.forkChoice.RLock()
	latestCer := message.HBCert{}
	latestCer.Copy(&engine.forkChoice.CerC)
	engine.forkChoice.RUnlock()

	block, exist := engine.receivedBlocks.Get(latestCer.BlockHash)
	if !exist {
		return
	}
	if block.Slot != latestCer.Slot || block.Height != latestCer.Height {
		log.Fatalf("[Error] block.Slot != latestCer.Slot || block.Height != latestCer.Height")
		return
	}
	engine.forkChoice.updateHeadWithSlot(&block, &engine.slot)
}

func (engine *Humbird2_Engine) finalizeAncestorAndSelf(block *message.HBBlock, chain string) {
	// Finalize ancestors.
	if chain == "canonical" {
		if block.HashP != "" && block.HashP != GenesisBlock.Hash {
			parent, exist := engine.receivedBlocks.Get(block.HashP)
			if !exist {
				log.Printf("[Error] The parent block of the block (slot %v) to be finalized is not found.", block.Slot)
				if v, found := engine.unfinalizedBlocks.Get(block.HashP); !found || v == "uncle" {
					engine.unfinalizedBlocks.Insert(block.HashP, "canonical")
				}
			} else if !engine.ledger.HasItem(block.HashP) {
				engine.finalizeAncestorAndSelf(&parent, "canonical")
				log.Printf("Have finalized Parent Block of slot %v. Current block from slot %v.", parent.Slot, block.Slot)
			}
		}

		if block.HashU != "" && block.HashU != GenesisBlock.Hash {
			uncle, exist := engine.receivedBlocks.Get(block.HashU)
			if !exist {
				log.Printf("[Error] The uncle block of the block (slot %v) to be finalized is not found.", block.Slot)
				if _, found := engine.unfinalizedBlocks.Get(block.HashU); !found {
					engine.unfinalizedBlocks.Insert(block.HashU, "uncle")
				}
			} else if !engine.ledger.HasItem(block.HashU) {
				engine.finalizeAncestorAndSelf(&uncle, "uncle")
				log.Printf("Have finalized Uncle Block of slot %v. Current block from slot %v.", uncle.Slot, block.Slot)
			}
		}
	} else if chain == "uncle" {
		if block.HashP != "" && block.HashP != GenesisBlock.Hash {
			parent, exist := engine.receivedBlocks.Get(block.HashP)
			if !exist {
				log.Printf("[Error] The parent block of the block (slot %v) to be finalized is not found.", block.Slot)
				if _, found := engine.unfinalizedBlocks.Get(block.HashP); !found {
					engine.unfinalizedBlocks.Insert(block.HashP, "uncle")
				}
			} else if !engine.ledger.HasItem(block.HashP) {
				engine.finalizeAncestorAndSelf(&parent, "uncle")
				log.Printf("Have finalized Parent Block of slot %v. Current block from slot %v.", parent.Slot, block.Slot)
			}
		}
	} else {
		log.Fatalf("[Error] Undefined chain type: %v in FinalizeAncestorAndSelf.", chain)
	}

	// finalize the block itself.
	// TODO: persist the finalized Block.
	engine.ledger.AddItem(block.Hash)
	if _, exist := engine.unfinalizedBlocks.Get(block.Hash); exist {
		engine.unfinalizedBlocks.Delete(block.Hash)
	}
	log.Printf("[Finalize] Finalizing Block of slot %v", block.Slot)
	if config.EvalMode() > 0 {
		engine.recordPerformance(block)
	}
}

// This func is invoked by the proposer to broadcast a new proposal.
func (engine *Humbird2_Engine) propose(msgBytes []byte, t int64, generateTime int64, batch []pb.RawMessage) {
	// only for test. Check whether the replica is available or crashed.
	if !engine.checkAvailability(id) {
		return
	}

	if msgBytes == nil {
		if engine.hbConfig().OptimizeFor1h1m && t%2 == 1 {
			log.Printf("slot %d is an odd slot but msgbyte == nil: there is no packed proposal.", t)
		}
		_, msgBytes = engine.packProposal(t, generateTime, batch)
	}

	log.Printf("[Propose] proposing a block of slot %v", t)
	logHumbird2MessageSize("broadcast", message.HBMessage_PROPOSAL, t, len(msgBytes))
	request, _ := message.SerializeWithSignature(id, msgBytes)
	go engine.HandleMessage(request)
	sender.RBCByteBroadcast(msgBytes, message.Humbird1_Msg)

	if engine.proposedSlot < t {
		engine.proposedSlot = t
	} else {
		log.Printf("[Error] When updating proposedSlot to %d, proposedSlot == %d. Is something wrong?", t, engine.proposedSlot)
	}
}

// Pack a block of slot t.
func (engine *Humbird2_Engine) packProposal(t int64, generateTime int64, batch []pb.RawMessage) (message.HBBlock, []byte) {
	height := 0
	if engine.forkChoice.CerC.BlockHash == GenesisBlock.Hash {
		height = GenesisBlock.Height + 1
	} else {
		candidate, exist := engine.receivedBlocks.Get(engine.forkChoice.CerC.BlockHash)
		if !exist {
			p := fmt.Sprintf("[Warning] When proposing a new block, the block for cer_c of slot %d is not found.", engine.forkChoice.CerC.Slot)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			height = engine.forkChoice.CerC.Height + 1
		} else {
			height = candidate.Height + 1
		}
	}

	block := message.HBBlock{
		Slot:      t,
		OPS:       batch,
		HashU:     "",
		HashP:     engine.forkChoice.CerC.BlockHash,
		Height:    height,
		Hash:      "",
		Cflag:     1,
		Source:    id,
		Sig:       nil,
		Timestamp: generateTime,
	}

	if t%2 == 0 {
		if engine.forkChoice.CerC.Slot < t-1 {
			if engine.uncleBlock.Slot != t-1 {
				log.Printf("[Warning] Current slot: %d, the slot of UncleBlock: %d\n", t, engine.uncleBlock.Slot)
				log.Printf("Ignore this warning if this is the first proposed block.")
			}
			if engine.uncleBlock.Hash == "" {
				log.Fatalf("[Error] the Hash of the uncle block is nil.")
			}
			block.HashU = engine.uncleBlock.Hash
		}
	} else {
		if engine.forkChoice.CerC.Slot < t-1 {
			// Since in the first slot t >> 1 but forkchoice.CerC.Slot == 0,
			// this condition will make the first slot (if is an odd slot) Cflag = 0.
			// In that case we sacrifice the first slot so that the second slot must produce liveness.
			block.Cflag = 0
		}
		engine.uncleBlock.Copy(&block)
		engine.uncleBlock.SetHash()
	}
	block.SetHash()

	log.Printf("Packing a block of slot %v", t)
	msg := message.HumbirdMessage{
		Mtype:        message.HBMessage_PROPOSAL,
		Block:        block,
		Source:       id,
		Slot:         t,
		TS:           generateTime,
		CertC:        engine.forkChoice.CerC,
		SlotBlockSig: nil,
		Sig:          nil,
	}

	// sign on the slot+block.
	sig := cryptolib.GenSig(id, utils.StringToBytes(utils.Int64ToString(t)+block.Hash))
	msg.SlotBlockSig = sig
	if !cryptolib.VerifySig(id, utils.StringToBytes(utils.Int64ToString(t)+block.Hash), msg.SlotBlockSig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
	}
	msgBytes, _ := msg.Serialize()
	return block, msgBytes
}

// function to handle HBMessage_PROPOSAL.
func (engine *Humbird2_Engine) handleProposal(content *message.HumbirdMessage) {
	// Record the new block (despite its validity), so that blocks from earlier slots can also be record.
	_, exist := engine.receivedBlocks.Get(content.Block.Hash)
	if exist {
		log.Printf("Receiving the same proposal of slot %v.", content.Slot)
		return
	}
	engine.receivedBlocks.Insert(content.Block.Hash, content.Block)
	chain, unfinalized := engine.unfinalizedBlocks.Get(content.Block.Hash)
	if content.Slot <= engine.slot.Load() && unfinalized {
		engine.finalizeAncestorAndSelf(&content.Block, chain)
	}

	// check the slot number of the message
	if engine.slot.Load() != content.Slot {
		log.Printf("[Error] The proposal's slot:%d is not equal to the current slot:%d", content.Slot, engine.slot.Load())
		return
	}

	// check the validity of proposal.
	valid, err := engine.checkProposal(content)
	if !valid {
		log.Printf("[Error] The proposal of slot %d is not valid: %v\n", content.Slot, err)
		return
	}

	engine.seenProposalSlots.Insert(content.Slot, content.Source)
	engine.tryVoteFor(content)
}

// After verify the proposal, try to vote for the proposal, or send the cerc to the proposer of next slot.
func (engine *Humbird2_Engine) tryVoteFor(content *message.HumbirdMessage) {
	// check the slot number of the message
	if engine.slot.Load() != content.Slot {
		log.Printf("[Error] the proposal's slot:%d is not equal to the current slot:%d", content.Slot, engine.slot.Load())
		return
	}
	if engine.sentVoteSlot >= content.Slot {
		return
	}

	// verify block by fork choice rule --- vote rule.
	if !engine.forkChoice.ConsistentWithCanonical(&content.CertC) {
		log.Printf("[Error] The block (with cerc of slot %d) is not consistent with the canonical chain (with head of slot %d).", content.CertC.Slot, engine.forkChoice.Head.Slot)
		if engine.slot.Load()%2 == 1 {
			// send its Cerc to the proposer
			proposer := engine.proposerID(engine.slot.Load() + 1)
			log.Printf("[Forward] Sending the cer_c of slot %v to the proposer %d.", engine.forkChoice.CerC.Slot, proposer)
			msg := message.HumbirdMessage{
				Mtype:  message.HBMessage_CERC,
				Slot:   engine.forkChoice.CerC.Slot,
				Source: id,
				CertC:  engine.forkChoice.CerC,
			}
			msgBytes, err := msg.Serialize()
			if err != nil {
				logging.PrintLog(true, logging.ErrorLog, "[Message Error] Not able to serialize the message")
				return
			}
			logHumbird2MessageSize("send", message.HBMessage_CERC, msg.Slot, len(msgBytes))
			go sender.SendToNode(msgBytes, proposer, message.Humbird1)
		}
		return
	}

	// Prepare and send vote.
	msg := message.HumbirdMessage{
		Mtype:        message.HBMessage_VOTE,
		Source:       id,
		Hash:         content.Block.Hash,
		Slot:         engine.slot.Load(),
		SlotBlockSig: content.SlotBlockSig,
		Block:        message.HBBlock{Height: content.Block.Height, Cflag: content.Block.Cflag},
	}
	// sign on the block.
	sig := cryptolib.GenSig(id, utils.StringToBytes(content.Block.Hash))
	msg.Sig = sig
	if !cryptolib.VerifySig(id, utils.StringToBytes(content.Block.Hash), msg.Sig) {
		p := fmt.Sprintf("[Error] %d can not verify its newly generated sig!", id)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return
	}
	engine.sentVoteSlot = content.Slot
	msgBytes, _ := msg.Serialize()
	logHumbird2MessageSize("broadcast", message.HBMessage_VOTE, content.Slot, len(msgBytes))
	msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
	// the message is first received by the replica itself.
	go engine.HandleMessage(msgWithSig)
	log.Printf("[Vote] Broadcasting the vote for the block of slot %v.", content.Slot)
	sender.RBCByteBroadcast(msgBytes, message.Humbird1_Msg)
}

// Check the validity of the proposal and block itself.
func (engine *Humbird2_Engine) checkProposal(prop *message.HumbirdMessage) (bool, error) {
	// Check block
	// TODO: the sig of block should be verified. (Now the sig of block is unused and nil.)
	if prop.Slot != prop.Block.Slot {
		return false, errors.New("prop.Slot != prop.Block.Slot")
	}
	if prop.Source != prop.Block.Source || prop.Source != engine.proposerID(prop.Slot) {
		return false, errors.New("prop.Source != prop.Block.Source || prop.Source != proposerID(prop.Slot)")
	}
	if prop.Block.HashP == "" {
		return false, errors.New("prop.Block.HashP == nil")
	}

	parent, exist := engine.receivedBlocks.Get(prop.Block.HashP)
	if !exist && prop.Block.HashP != GenesisBlock.Hash {
		return false, errors.New("prop.Block.parent is not received && prop.Block.HashP != genesisBlock.Hash")
	}
	if prop.Block.HashP == GenesisBlock.Hash {
		parent = message.HBBlock{}
		parent.Copy(&GenesisBlock)
	}
	if prop.Block.Height != parent.Height+1 || parent.Slot >= prop.Block.Slot {
		p := fmt.Sprintf("prop.Block.Height:%d != parent.Height+1:%d || parent.Slot:%d >= prop.Block.Slot:%d", prop.Block.Height, parent.Height+1, parent.Slot, prop.Block.Slot)
		return false, errors.New(p)
	}

	if prop.Block.HashU != "" {
		_, exist = engine.receivedBlocks.Get(prop.Block.HashU)
		if !exist && prop.Block.HashU != GenesisBlock.Hash {
			return false, errors.New("prop.Block.uncle is not received && prop.Block.HashU != genesisBlock.Hash")
		}
	}

	checkBlock := message.HBBlock{}
	checkBlock.Copy(&prop.Block)
	checkBlock.Hash = ""
	checkBlock.SetHash()
	if prop.Block.Hash != checkBlock.Hash {
		return false, errors.New("prop.Block.Hash != b.Hash")
	}

	// Verify the slotblocksig.
	if !cryptolib.VerifySig(prop.Source, utils.StringToBytes(utils.Int64ToString(prop.Slot)+prop.Block.Hash), prop.SlotBlockSig) {
		err := fmt.Sprintf("[Error] the signature for slot+block from slot %v and source %v is not verified", prop.Slot, prop.Source)
		return false, errors.New(err)
	}

	// Check cer
	if prop.CertC.BlockHash != prop.Block.HashP {
		return false, errors.New("prop.CertC.BlockHash != prop.Block.HashP")
	}
	if prop.CertC.BlockHash == GenesisBlock.Hash {
		return true, nil
	}
	qrm, _ := engine.quorumSize()
	if !prop.CertC.VerifyVotes(qrm) {
		return false, errors.New("prop.CertC.VerifyVotes(qrm) == false")
	}
	return true, nil
}

// function to handle HBMessage_VOTE.
func (engine *Humbird2_Engine) handleVote(content *message.HumbirdMessage) {
	// Check the necessity to handle the vote.
	size, _ := engine.quorumSize()
	if engine.receivedVotes.GetLen(content.Hash) >= size {
		// This vote is no longer useful once a quorum certificate for content.Hash has formed.
		return
	}

	// check the slot number of the message
	if engine.slot.Load() != content.Slot {
		log.Printf("[Error] the vote's slot:%d is not equal to the current slot:%d.", content.Slot, engine.slot.Load())
		return
	}

	// Check the validity of the vote massage.
	if !engine.checkVote(content) {
		log.Fatalf("[Error] checkVote(content) == false")
		return
	}

	// Record the vote message.
	latestSlot, exist := engine.latestVotedSlot.Get(content.Source)
	if exist && latestSlot >= content.Slot {
		return
	}

	engine.receivedVotes.InsertItem(content.Hash, *content)
	engine.latestVotedSlot.Insert(content.Source, content.Slot)
	if engine.receivedVotes.GetLen(content.Hash) < size {
		return
	}

	votes, _ := engine.receivedVotes.Get(content.Hash)
	ids := make([]int64, 0, len(votes))
	sigs := make([][]byte, 0, len(votes))
	allCFlagOne := true
	for i := 0; i < len(votes); i++ {
		ids = append(ids, votes[i].Source)
		sigs = append(sigs, votes[i].Sig)
		if votes[i].Block.Cflag != 1 {
			allCFlagOne = false
		}
	}
	cer := message.HBCert{
		Slot:      content.Slot,
		BlockHash: content.Hash,
		IDs:       ids,
		Sigs:      sigs,
		Height:    content.Block.Height,
	}
	engine.forkChoice.UpdateCerC(&cer)
	if allCFlagOne && engine.sentCommitSlot < content.Slot && engine.slot.Load() == content.Slot {
		certifiedBlock, blockExist := engine.receivedBlocks.Get(content.Hash)
		if !blockExist {
			log.Printf("[Warning] Certified block of slot %d is not available locally when trying to update head before broadcasting commit.", content.Slot)
		} else {
			engine.forkChoice.Lock()
			if certifiedBlock.Hash == cer.BlockHash && certifiedBlock.Slot == cer.Slot && certifiedBlock.Height == cer.Height && certifiedBlock.Cflag == 1 {
				if certifiedBlock.Slot > engine.forkChoice.Head.Slot {
					engine.forkChoice.Head.Copy(&certifiedBlock)
					log.Printf("[Fork Choice Rule] The head is set as a certified block of slot %d", engine.forkChoice.Head.Slot)
				}
			} else {
				log.Printf("[Warning] Certified block of slot %d does not match the certificate when trying to update head before broadcasting commit.", content.Slot)
			}
			engine.forkChoice.Unlock()
		}
		commitMsg := message.HumbirdMessage{
			Mtype:  message.HBMessage_COMMIT,
			Source: id,
			Slot:   content.Slot,
			Hash:   content.Hash,
		}
		commitSig := cryptolib.GenSig(id, utils.StringToBytes(utils.Int64ToString(content.Slot)+content.Hash))
		commitMsg.Sig = commitSig
		if !cryptolib.VerifySig(id, utils.StringToBytes(utils.Int64ToString(content.Slot)+content.Hash), commitMsg.Sig) {
			p := fmt.Sprintf("[Error] %d can not verify its newly generated commit sig!", id)
			logging.PrintLog(true, logging.ErrorLog, p)
			log.Fatalf(p)
			return
		}
		engine.sentCommitSlot = content.Slot
		msgBytes, _ := commitMsg.Serialize()
		logHumbird2MessageSize("broadcast", message.HBMessage_COMMIT, content.Slot, len(msgBytes))
		msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
		go engine.HandleMessage(msgWithSig)
		log.Printf("[Commit] Broadcasting the commit for the block of slot %v.", content.Slot)
		sender.RBCByteBroadcast(msgBytes, message.Humbird1_Msg)
	}

	// Propose the new block for the next slot when early proposal is enabled.
	if !engine.hbConfig().AllowEarlyProposal {
		return
	}

	if engine.proposedSlot >= content.Slot+1 {
		log.Printf("[Error] When try to propose a new block of slot %d in slot %d, "+
			"proposedSlot: %d >= that slot.", content.Slot+1, engine.slot.Load(), engine.proposedSlot)
		return
	}

	proposer := engine.proposerID(content.Slot + 1)
	if proposer == id {
		log.Printf("Propose the new block of slot %d in slot %d. Proposer: %d", content.Slot+1, engine.slot.Load(), proposer)
		batch := RequestQueue.GrabWithMaxLenAndClear()
		log.Println("batchSize:", len(batch))
		gt, _ := engine.slot.GetEndTime()
		engine.propose(nil, content.Slot+1, gt, batch)
	}
}

func (engine *Humbird2_Engine) checkVote(vote *message.HumbirdMessage) bool {
	block, exist := engine.receivedBlocks.Get(vote.Hash)
	// In the reality (e.g., with a state transfer mechanism),
	// it is possible that we have not yet received the corresponding block.
	// So the vote should not be ignored even if the block is not observed.
	if exist && (vote.Slot != block.Slot || vote.Block.Height != block.Height || vote.Block.Cflag != block.Cflag) {
		return false
	}

	// Verify the slotblocksig.
	proposer := engine.proposerID(vote.Slot)
	if !cryptolib.VerifySig(proposer, utils.StringToBytes(utils.Int64ToString(vote.Slot)+vote.Hash), vote.SlotBlockSig) {
		return false
	}

	// Verify the signature. Necessary rule.
	if !cryptolib.VerifySig(vote.Source, utils.StringToBytes(vote.Hash), vote.Sig) {
		p := fmt.Sprintf("[Error] The signature for a vote from slot %v and source %v is not verified", vote.Slot, vote.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	return true
}

func (engine *Humbird2_Engine) handleCommitMsg(content *message.HumbirdMessage) {
	size, _ := engine.quorumSize()
	if engine.receivedCommits.GetLen(content.Hash) >= size {
		return
	}

	if !engine.checkCommit(content) {
		log.Fatalf("[Error] checkCommit(content) == false")
		return
	}

	latestSlot, exist := engine.latestCommitSlot.Get(content.Source)
	if exist && latestSlot >= content.Slot {
		return
	}

	engine.receivedCommits.InsertItem(content.Hash, *content)
	engine.latestCommitSlot.Insert(content.Source, content.Slot)
	if engine.receivedCommits.GetLen(content.Hash) < size {
		return
	}
	log.Printf("[Commit Cert] A quorum of commits received for the block of slot %v. The block of slot %v can be finalized.", content.Slot, content.Slot)

	if engine.ledger.HasItem(content.Hash) {
		return
	}

	block, exist := engine.receivedBlocks.Get(content.Hash)
	if !exist {
		if _, found := engine.unfinalizedBlocks.Get(content.Hash); !found {
			engine.unfinalizedBlocks.Insert(content.Hash, "canonical")
		}
		return
	}
	if block.Slot != content.Slot {
		log.Fatalf("[Error] block.Slot != content.Slot when handling commit")
		return
	}

	engine.finalizeAncestorAndSelf(&block, "canonical")
}

func (engine *Humbird2_Engine) checkCommit(commit *message.HumbirdMessage) bool {
	if commit.Mtype != message.HBMessage_COMMIT {
		return false
	}
	if !cryptolib.VerifySig(commit.Source, utils.StringToBytes(utils.Int64ToString(commit.Slot)+commit.Hash), commit.Sig) {
		p := fmt.Sprintf("[Error] The signature for a commit from slot %v and source %v is not verified", commit.Slot, commit.Source)
		logging.PrintLog(true, logging.ErrorLog, p)
		log.Fatalf(p)
		return false
	}
	block, exist := engine.receivedBlocks.Get(commit.Hash)
	if exist && block.Slot != commit.Slot {
		return false
	}
	return true
}

func (engine *Humbird2_Engine) handleCerCMsg(content *message.HumbirdMessage) {
	// check the slot number of the CertC
	if engine.slot.Load() < content.CertC.Slot {
		log.Printf("[Error] The cert's slot is higher than the current slot, is something wrong?")
		return
	}

	// simple Check for the necessity of handling this msg.
	neededForCerC := content.CertC.Slot > engine.forkChoice.CerC.Slot
	if !neededForCerC {
		return
	}

	// Check the validity of the certificate.
	block, exist := engine.receivedBlocks.Get(content.CertC.BlockHash)
	if exist && (block.Slot != content.CertC.Slot || block.Height != content.CertC.Height) {
		log.Fatalf("[Error] block.Slot != content.CertC.Slot || block.Height != content.CertC.Height")
		return
	}

	size, _ := engine.quorumSize()
	if !content.CertC.VerifyVotes(size) {
		return
	}
	engine.forkChoice.UpdateCerC(&content.CertC)
}

func (engine *Humbird2_Engine) proposerID(slot int64) int64 {
	return ((slot - 1) / 2) % int64(config.FetchNumReplicas())
}

func (engine *Humbird2_Engine) quorumSize() (int, error) {
	num := config.FetchNumReplicas()
	byzNum := engine.hbConfig().NumOfMal
	if num < 3*byzNum+1 {
		log.Fatalf("[Error] Incorrect config: n<3f+1")
		return 0, errors.New("[Error] Incorrect config: n<3f+1")
	}
	return num - byzNum, nil
}

func (engine *Humbird2_Engine) checkAvailability(replicaID int64) bool {
	nf := engine.hbConfig().NumOfMal
	nn := config.FetchNumReplicas()
	switch engine.hbConfig().Test {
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

func (engine *Humbird2_Engine) recordPerformance(block *message.HBBlock) {
	if block.Height == 6 {
		// In WAN, the block of height 1 might timeout and be not finalized.
		// So We count the performance from the block of height 6.
		engine.firstBlockTime = block.Timestamp
		engine.totalTxNum = 0
	}
	stime := block.Timestamp - engine.firstBlockTime
	txnum := len(block.OPS)
	engine.totalTxNum += txnum
	etime := utils.MakeTimestamp() - engine.firstBlockTime
	throughput := (engine.totalTxNum * 1000) / int(etime-0)
	metrics := communication.ConsensusMetricsSnapshot()
	p1 := fmt.Sprintf("[Performance] the block with (proposer %d, epoch/slot %d, height %d) "+
		"proposed at time %d is finalized at time %d and contains %d transactions. Latency:%d ms, Throughput: %d tx/s. "+
		"sent_bytes=%d received_bytes=%d sent_messages=%d received_messages=%d", block.Source, block.Slot, block.Height, stime, etime, txnum, etime-stime, throughput,
		metrics.SentBytes, metrics.ReceivedBytes, metrics.SentMessages, metrics.ReceivedMessages)
	logging.PrintLog(true, logging.EvaluationLog, p1)
	p2 := fmt.Sprintf("[Performance] the block with (proposer %d, slot %d, height %d) "+
		"is finalized and contains %d transactions. Latency:%d ms, Throughput: %d*1000/%d = %d tx/s. "+
		"sent_bytes=%d received_bytes=%d sent_messages=%d received_messages=%d", block.Source, block.Slot, block.Height, txnum, etime-stime, engine.totalTxNum, etime, throughput,
		metrics.SentBytes, metrics.ReceivedBytes, metrics.SentMessages, metrics.ReceivedMessages)
	log.Printf(p2)
}
