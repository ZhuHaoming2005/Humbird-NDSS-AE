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

var HB1Engine *Humbird1_Engine

type Humbird1_Engine struct {
	sync.RWMutex
	slot              Slot
	forkChoice        ForkChoiceRule
	uncleBlock        message.HBBlock
	receivedBlocks    message.StringHBBlockMap // (hash, serialized block)
	equivBlockInSlot  utils.Int64StringsMap    // (slot number, equivocation blocks)
	latestVotedSlot   utils.Int64Int64Map      // (id, latest voted slot)
	receivedVotes     message.StringHBMsgsMap  // (blockHash, the slice of votes)
	ledger            utils.StringSet          // (hashes of finalized blocks)
	unfinalizedBlocks utils.StringStringMap    // (hash of the unfinalized block which is not received, "canonical" or "uncle")
	proposedSlot      int64                    // the highest slot where the replica has proposed a block.
	packedBlocks      message.Int64HBBlockMap  // (slot number, the block which has been packed in advance.)
	packedProposals   utils.StringBytesMap     // (string(slot), the bytes of the proposal which has been packed in advance)
	started           bool                     // whether the humbird-1 is started
	slotStart         *sync.Cond               // control the handler function to wait for the start of the consensus or the start of a new slot.
	firstBlockTime    int64
	totalTxNum        int
	lastRecordedSlot  int64
	randIDSequence    []int64
}

func NewHumbird1Engine() *Humbird1_Engine {
	engine := new(Humbird1_Engine)
	engine.Init(config.FetchNumReplicas(), engine.hbConfig().NumOfMal)
	HB1Engine = engine
	return engine
}

func (engine *Humbird1_Engine) hbConfig() config.Humbird1Config {
	return config.HB1Config
}

func (engine *Humbird1_Engine) Init(replicaNum int, byzNum int) {
	engine.Lock()
	defer engine.Unlock()

	initGenesisBlock()
	engine.forkChoice.Init()
	engine.uncleBlock = message.HBBlock{}
	engine.uncleBlock.Copy(&GenesisBlock)

	engine.receivedBlocks.Init()
	engine.equivBlockInSlot.Init()
	engine.latestVotedSlot.Init()
	engine.receivedVotes.Init()
	engine.ledger.Init()
	engine.unfinalizedBlocks.Init()
	engine.proposedSlot = -1
	engine.packedBlocks.Init()
	engine.packedProposals.Init()
	engine.started = false
	engine.slotStart = sync.NewCond(&sync.Mutex{})
	cryptolib.StartECDSA(id)

	if 2*byzNum+1 > replicaNum {
		log.Fatalf("[Error] Incorrect config: n<2f+1")
	}

	d1 := engine.hbConfig().Delta1
	d2 := engine.hbConfig().Delta2
	d := d1 + d2
	ld1 := engine.hbConfig().LargeDelta1
	ld2 := engine.hbConfig().LargeDelta2
	ld := ld1 + ld2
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

func (engine *Humbird1_Engine) StartConsensus() {
	engine.Lock()
	defer engine.Unlock()

	engine.slot.Calibrate()
	engine.startSlotTimer()
	engine.started = true
	// signal all goroutines that wait for the start of the consensus.
	engine.slotStart.Broadcast()
}

func (engine *Humbird1_Engine) HandleMessage(inputMsg []byte) {
	//only for test. Check whether the replica is available or crashed.
	if !engine.checkAvailability(id) {
		return
	}

	tmp := message.DeserializeMessageWithSignature(inputMsg)
	input := tmp.Msg
	//TODO: tmp.Sig should be verified.
	content := message.HumbirdMessage{}
	err := content.Deserialize(input)
	if err != nil {
		log.Fatalf("Deserialize HumbirdMessage failed: %v", err)
	}
	communication.SetLive(utils.Int64ToString(content.Source))

	// Check the slot number of the message.
	engine.slotStart.L.Lock()
	for content.Slot > engine.slot.Load() || !engine.started {
		switch content.Mtype {
		case message.HBMessage_PROPOSAL:
			log.Printf("Receiving a %v message. content.Slot:%d > slot.Load():%d.", "HBMessage_PROPOSAL", content.Slot, engine.slot.Load())
		case message.HBMessage_VOTE:
			log.Printf("[Warning] Receiving a %v message. content.Slot:%d > slot.Load():%d || started:%v == false. Wait for the correct slot.", "HBMessage_VOTE", content.Slot, engine.slot.Load(), engine.started)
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
	}
}

// This func starts a timer for the current slot.
// When the timer for the current slot expires, handler function starts another timer for the next slot.
// So this func starts the slot mechanism which changes after fixed duration and
// realizes the main cycle of the Humbird-1 consensus.
func (engine *Humbird1_Engine) startSlotTimer() {
	redur := engine.slot.RemainingToNext()
	time.AfterFunc(time.Duration(redur)*time.Millisecond, func() {
		engine.onSlotTimerExpire()
	})
}

// the handler function invoked when the slot timer expires.
func (engine *Humbird1_Engine) onSlotTimerExpire() {
	engine.Lock()
	defer engine.Unlock()

	if engine.slot.RemainingToNext() == 0 {
		forkChoice := &ForkChoiceRule{}
		forkChoice.Copy(&engine.forkChoice)
		engine.slot.Increment()
		// signal all goroutines that wait for new slot events.
		engine.slotStart.Broadcast()
		t := engine.slot.Load()
		go engine.tryFinality(t-1, forkChoice)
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
			_, exist := engine.equivBlockInSlot.Get(t - 1)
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

// This is a recursive function to finalize the chain led by the block.
func (engine *Humbird1_Engine) tryFinality(t int64, forkchoice *ForkChoiceRule) {
	engine.Lock()
	defer engine.Unlock()

	// check whether there is block for the certificate of slot t.
	block, exist := engine.receivedBlocks.Get(forkchoice.CerC.BlockHash)
	if !exist && forkchoice.CerC.BlockHash != GenesisBlock.Hash {
		log.Printf("[Error] the block (of slot %d) to be finalized is not found. Is not be finalized now.", forkchoice.CerC.Slot)
		// Since block.Cflag is not known, the block is not finalized.
		return
	}

	equiv := engine.equivBlockInSlot.GetLen(t) > 1
	// a certificate for a block of slot t must exist.
	// no other block of slot t exists.
	// block.Cflag == 1.
	if forkchoice.CerC.Slot == t && !equiv && exist && block.Cflag == 1 {
		// Finalize blocks and record performance.
		engine.finalizeAncestorAndSelf(&block, "canonical")
		// forward the certificate for the block.
		log.Printf("[Forward] Broadcasting the certificate for the block of slot %v.", block.Slot)
		msg := message.HumbirdMessage{
			Mtype:  message.HBMessage_CERC,
			Source: id,
			Slot:   t + 1,
			CertC:  forkchoice.CerC,
		}
		msgBytes, err := msg.Serialize()
		if err != nil {
			logging.PrintLog(true, logging.ErrorLog, "[Message Error] Not able to serialize the message")
			return
		}
		msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
		// the message is first received by the replica itself.
		go engine.HandleMessage(msgWithSig)
		sender.RBCByteBroadcast(msgBytes, message.Humbird1_Msg)
	}
}

func (engine *Humbird1_Engine) finalizeAncestorAndSelf(block *message.HBBlock, chain string) {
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
func (engine *Humbird1_Engine) propose(msgBytes []byte, t int64, generateTime int64, batch []pb.RawMessage) {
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
	request, _ := message.SerializeWithSignature(id, msgBytes)
	go engine.HandleMessage(request) // this message is first ``received'' by the node itself.
	sender.RBCByteBroadcast(msgBytes, message.Humbird1_Msg)

	if engine.proposedSlot < t {
		engine.proposedSlot = t
	} else {
		log.Printf("[Error] When updating proposedSlot to %d, proposedSlot == %d. Is something wrong?", t, engine.proposedSlot)
	}
}

// Pack a block of slot t.
func (engine *Humbird1_Engine) packProposal(t int64, generateTime int64, batch []pb.RawMessage) (message.HBBlock, []byte) {
	height := 0
	if engine.forkChoice.CerC.BlockHash == GenesisBlock.Hash {
		height = GenesisBlock.Height + 1
	} else {
		candidate, exist := engine.receivedBlocks.Get(engine.forkChoice.CerC.BlockHash)
		if !exist {
			p := fmt.Sprintf("[Warning] When proposing a new block, the block for cer_c of slot %d is not found.", engine.forkChoice.CerC.Slot)
			logging.PrintLog(verbose, logging.NormalLog, p)
			log.Printf(p)
			height = engine.forkChoice.CerC.Height + 1 // temporary solution.
			// We assume adversary does not cheat on this parameter.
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
func (engine *Humbird1_Engine) handleProposal(content *message.HumbirdMessage) {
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

	// Check equivocation.
	// We also check equivocation when handling votes, which is to guarantee safety.
	// Here the main point is not to vote twice in one slot.
	equivHashes, exist := engine.equivBlockInSlot.Get(content.Slot)
	if !exist {
		engine.equivBlockInSlot.InsertItem(content.Slot, content.Block.Hash)
	} else if len(equivHashes) == 1 && equivHashes[0] == content.Block.Hash {
		// This might happen when the proposal is received after a vote for it.
		// Since the replicas can vote after receiving a latest cerc, this might be normal.
		log.Printf("Have received the hash for a block of slot %d before receiving its proposal.", content.Slot)
	} else { // Equivocation is observed.
		// Once this happens, we do not vote in this slot,
		// no matter whether the replica has voted in this slot.
		if len(equivHashes) > 1 {
			return
		}
		engine.equivBlockInSlot.InsertItem(content.Slot, content.Block.Hash)
		log.Printf("[Warning] The proposal of slot %d is an equivocating message. Record equivocation.", content.Slot)
		return
	}

	// wait for \tau_t+\Delta
	st, err := engine.slot.GetStartTime()
	if err != nil {
		log.Fatalf("[Error] %v", err)
		return
	}
	rem := RemainingToTime(st + int64(engine.slot.GetDelta1()))
	// Only proposals received before \tau_t_Delta can be voted.
	if rem == 0 {
		slotStartTime, _ := engine.slot.GetStartTime()
		ex := time.Now().UnixMilli() - slotStartTime
		log.Printf("[Warning] Receiving a proposal of slot %d after tau_t+Delta, the excess time is %d", content.Slot, ex)
		if engine.hbConfig().VoteAtDelta {
			// the replica must vote at \tau_t+Delta, but now the time is > \tau_t+Delta.
			return
		}
		// If VoteAtDelta == false, we can vote, but risking violating the safety. Only for evaluation.
	} else if engine.forkChoice.Head.Slot == engine.slot.Load()-1 {
		rem = 0
	}

	if rem > 0 {
		proposal := message.HumbirdMessage{}
		proposal.Copy(content)
		time.AfterFunc(time.Duration(rem)*time.Millisecond, func() {
			engine.Lock()
			defer engine.Unlock()
			engine.tryVoteFor(&proposal)
		})
	} else {
		engine.tryVoteFor(content)
	}
}

// After verify the proposal, try to vote for the proposal, or send the cerc to the proposer of next slot.
func (engine *Humbird1_Engine) tryVoteFor(content *message.HumbirdMessage) {
	// check the slot number of the message
	if engine.slot.Load() != content.Slot {
		log.Printf("[Error] the proposal's slot:%d is not equal to the current slot:%d", content.Slot, engine.slot.Load())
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
				Slot:   engine.forkChoice.CerC.Slot, // This requires proposers to receive and handle the cerc at least (i.e., >=) in cerc.Slot.
				Source: id,
				CertC:  engine.forkChoice.CerC,
			}
			msgBytes, err := msg.Serialize()
			if err != nil {
				logging.PrintLog(true, logging.ErrorLog, "[Message Error] Not able to serialize the message")
				return
			}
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
		Block:        message.HBBlock{Height: content.Block.Height},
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
	msgBytes, _ := msg.Serialize()
	msgWithSig, _ := message.SerializeWithSignature(id, msgBytes)
	// the message is first received by the replica itself.
	go engine.HandleMessage(msgWithSig)
	log.Printf("[Vote] Broadcasting the vote for the block of slot %v.", content.Slot)
	sender.RBCByteBroadcast(msgBytes, message.Humbird1_Msg)
}

// Check the validity of the proposal and block itself.
func (engine *Humbird1_Engine) checkProposal(prop *message.HumbirdMessage) (bool, error) {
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
func (engine *Humbird1_Engine) handleVote(content *message.HumbirdMessage) {
	// Check the necessity to handle the vote.
	size, _ := engine.quorumSize()
	if engine.receivedVotes.GetLen(content.Hash) >= size {
		// This vote is no use for recording equivocation or generating cert for content.Hash.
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

	// Check equivocation.
	equivHashes, exist := engine.equivBlockInSlot.Get(content.Slot)
	if !exist {
		engine.equivBlockInSlot.InsertItem(content.Slot, content.Hash)
	} else if len(equivHashes) == 1 && equivHashes[0] != content.Hash {
		// Record Equivocation.
		engine.equivBlockInSlot.InsertItem(content.Slot, content.Hash)
		log.Printf("[Warning] The vote of slot %d is for an equivocating block. Record equivocation.", content.Slot)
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
	for i := 0; i < len(votes); i++ {
		ids = append(ids, votes[i].Source)
		sigs = append(sigs, votes[i].Sig)
	}
	cer := message.HBCert{
		Slot:      content.Slot,
		BlockHash: content.Hash,
		IDs:       ids,
		Sigs:      sigs,
		Height:    content.Block.Height,
	}
	engine.forkChoice.UpdateCerC(&cer)

	// Propose the new block for the next slot.
	if engine.proposedSlot >= content.Slot+1 {
		log.Printf("[Error] When try to propose a new block of slot %d in slot %d, proposedSlot: %d >= that slot.", content.Slot+1, engine.slot.Load(), engine.proposedSlot)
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

func (engine *Humbird1_Engine) checkVote(vote *message.HumbirdMessage) bool {
	block, exist := engine.receivedBlocks.Get(vote.Hash)
	// In the reality (e.g., with a state transfer mechanism),
	// it is possible that we have not yet received the corresponding block.
	// So the vote should not be ignored even if the block is not observed.
	if exist && (vote.Slot != block.Slot || vote.Block.Height != block.Height) {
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

func (engine *Humbird1_Engine) handleCerCMsg(content *message.HumbirdMessage) {
	// check the slot number of the CertC
	if engine.slot.Load() < content.CertC.Slot {
		log.Printf("[Error] The cert's slot is higher than the current slot, is something wrong?")
		return
	}

	// simple Check for the necessity of handling this msg.
	neededForCerC := content.CertC.Slot > engine.forkChoice.CerC.Slot
	if !neededForCerC {
		neededForHead := content.CertC.Slot > engine.forkChoice.Head.Slot
		if neededForHead {
			st, _ := engine.slot.GetStartTime()
			if content.CertC.Slot != engine.slot.Load()-1 || RemainingToTime(st+int64(engine.slot.Delta1Value())) == 0 {
				neededForHead = false
			}
		}
		if !neededForHead {
			return
		}
	}

	// Check the validity of the certificate.
	block, exist := engine.receivedBlocks.Get(content.CertC.BlockHash)
	if !exist && !neededForCerC {
		log.Printf("[Error] Not able to find the block corresponding to the certificate of slot %v", content.CertC.Slot)
		log.Printf("[Safety Violation] The head is not updated to the lost block, which might have been finalized by some replica.")
		return
	}
	if exist && (block.Slot != content.CertC.Slot || block.Height != content.CertC.Height) {
		log.Fatalf("[Error] block.Slot != content.CertC.Slot || block.Height != content.CertC.Height")
		return
	}

	size, _ := engine.quorumSize()
	if !content.CertC.VerifyVotes(size) {
		return
	}
	engine.forkChoice.UpdateCerC(&content.CertC)
	if exist {
		engine.forkChoice.updateHeadWithSlot(&block, &engine.slot)
	}
}

func (engine *Humbird1_Engine) proposerID(slot int64) int64 {
	if config.FetchRandomLeaderElection() {
		nn := config.FetchNumReplicas()
		// Humbird-1 uses one leader for two consecutive slots: (2k+1, 2k+2).
		leaderRound := (slot - 1) / 2
		seed := utils.DeriveDeterministicSeed(config.FetchLeaderRandSeed(), leaderRound)
		seq, err := utils.GenerateNonRepeatingRand(0, nn-1, seed)
		if err != nil {
			log.Fatalf("[Error] GenerateNonRepeatingRand in proposerID err: %v", err)
		}
		return int64(seq[0])
	}
	return ((slot - 1) / 2) % int64(config.FetchNumReplicas())
}

func (engine *Humbird1_Engine) quorumSize() (int, error) {
	num := config.FetchNumReplicas()
	byzNum := engine.hbConfig().NumOfMal
	if num < 2*byzNum+1 {
		log.Fatalf("[Error] Incorrect config: n<2f+1")
		return 0, errors.New("[Error] Incorrect config: n<2f+1")
	}
	return byzNum + 1, nil
}

func (engine *Humbird1_Engine) checkAvailability(replicaID int64) bool {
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

func (engine *Humbird1_Engine) recordPerformance(block *message.HBBlock) {
	if block.Height == 6 {
		// In WAN, the block of height 1 might timeout and be not finalized.
		// So We count the performance from the block of height 6.
		engine.firstBlockTime = block.Timestamp
		engine.totalTxNum = 0
		engine.lastRecordedSlot = block.Slot // activate gap-filling from this slot onwards
	}

	etime := utils.MakeTimestamp() - engine.firstBlockTime

	// Fill in virtual transaction records for skipped slots (where the leader crashed and no block was proposed).
	// These records represent transactions submitted at the start of each skipped slot,
	// which are eventually finalized together with the current block.
	if config.RecordVirtualTxInfo() && engine.lastRecordedSlot > 0 {
		for s := engine.lastRecordedSlot + 1; s < block.Slot; s++ {
			proposer := engine.proposerID(s)
			slotStartTime := engine.slot.GetSlotStartTime(s) - engine.firstBlockTime
			p1 := fmt.Sprintf("[Performance] the transaction with (proposer %d, epoch/slot %d, height %d) "+
				"proposed at time %d is finalized at time %d and contains %d transactions. Latency:%d ms, Throughput: %d tx/s.",
				proposer, s, block.Height, slotStartTime, etime, 0, etime-slotStartTime, 0)
			logging.PrintLog(true, logging.EvaluationLog, p1)
			p2 := fmt.Sprintf("[Performance] the transaction with (proposer %d, slot %d, height %d) "+
				"is finalized and contains %d transactions. Latency:%d ms, Throughput: %d tx/s.",
				proposer, s, block.Height, 0, etime-slotStartTime, 0)
			log.Printf(p2)
		}
	}

	// Record performance for the current block.
	stime := block.Timestamp - engine.firstBlockTime
	txnum := len(block.OPS)
	engine.totalTxNum += txnum
	throughput := (engine.totalTxNum * 1000) / int(etime-0)
	p1 := fmt.Sprintf("[Performance] the block with (proposer %d, epoch/slot %d, height %d) "+
		"proposed at time %d is finalized at time %d and contains %d transactions. Latency:%d ms, Throughput: %d tx/s.", block.Source, block.Slot, block.Height, stime, etime, txnum, etime-stime, throughput)
	logging.PrintLog(true, logging.EvaluationLog, p1)
	p2 := fmt.Sprintf("[Performance] the block with (proposer %d, slot %d, height %d) "+
		"is finalized and contains %d transactions. Latency:%d ms, Throughput: %d*1000/%d = %d tx/s.", block.Source, block.Slot, block.Height, txnum, etime-stime, engine.totalTxNum, etime, throughput)
	log.Printf(p2)

	// Update lastRecordedSlot to the latest slot that has been recorded.
	if engine.lastRecordedSlot > 0 && block.Slot > engine.lastRecordedSlot {
		engine.lastRecordedSlot = block.Slot
	}
}
