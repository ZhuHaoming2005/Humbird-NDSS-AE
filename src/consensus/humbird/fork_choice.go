package humbird

import (
	"codebase/src/message"
	"log"
	"sync"
)

// GenesisBlock is the shared genesis block used by both Humbird variants.
var GenesisBlock = message.HBBlock{
	Slot:   0,
	Height: 0,
	OPS:    nil,
	HashU:  "",
	HashP:  "",
	Hash:   "",
	Cflag:  1,
	Sig:    nil,
}

// ForkChoiceRule stores the latest certificate and the canonical head observed by a replica.
type ForkChoiceRule struct {
	CerC message.HBCert
	Head message.HBBlock
	sync.RWMutex
}

// initGenesisBlock initializes the shared genesis block hash exactly once per process.
func initGenesisBlock() {
	if GenesisBlock.Hash == "" {
		GenesisBlock.SetHash()
	}
}

// Init resets the fork choice state to genesis.
func (rule *ForkChoiceRule) Init() {
	initGenesisBlock()
	rule.Lock()
	defer rule.Unlock()
	rule.CerC.Init()
	rule.CerC.BlockHash = GenesisBlock.Hash
	rule.Head = message.HBBlock{}
	rule.Head.Copy(&GenesisBlock)
}

// UpdateCerC updates cer_c with a valid certificate that has already been verified.
func (rule *ForkChoiceRule) UpdateCerC(cert *message.HBCert) {
	rule.Lock()
	defer rule.Unlock()
	if cert.Slot > rule.CerC.Slot {
		rule.CerC.Copy(cert)
		log.Printf("[Fork Choice Rule] The cer_c is set as a certificate of slot %d", rule.CerC.Slot)
	}
}

// updateHeadWithSlot updates the canonical head only when the block is still vote-eligible
// for the previous slot under the local slot clock.
func (rule *ForkChoiceRule) updateHeadWithSlot(block *message.HBBlock, currentSlot *Slot) {
	rule.Lock()
	defer rule.Unlock()
	if block.Slot <= rule.Head.Slot {
		return
	}

	t := Slot{}
	t.Copy(currentSlot)
	st, err := t.GetStartTime()
	if err != nil {
		log.Printf("[Error] GetStartTime err: %v", err)
	}
	if block.Slot != t.Load()-1 || block.Cflag == 0 || RemainingToTime(st+int64(t.Delta1Value())) == 0 {
		return
	}
	rule.Head.Copy(block)
	log.Printf("[Fork Choice Rule] The head is set as a block of slot %d", rule.Head.Slot)
}

// ConsistentWithCanonical checks whether a certificate can extend the current canonical head.
func (rule *ForkChoiceRule) ConsistentWithCanonical(cer *message.HBCert) bool {
	rule.RLock()
	defer rule.RUnlock()
	return cer.Slot >= rule.Head.Slot
}

// Copy makes a snapshot copy of the fork choice state.
func (rule *ForkChoiceRule) Copy(input *ForkChoiceRule) {
	rule.Lock()
	defer rule.Unlock()
	rule.Head.Copy(&input.Head)
	rule.CerC.Copy(&input.CerC)
}
