package message

import (
	"codebase/src/cryptolib"
	"codebase/src/logging"
	pb "codebase/src/proto/communication"
	"codebase/src/utils"
	"fmt"
	"log"
	"sync"

	"github.com/vmihailenco/msgpack/v5"
)

type HBMessageType int

const (
	HBMessage_PROPOSAL HBMessageType = iota + 1
	HBMessage_VOTE
	HBMessage_CERC
	HBMessage_COMMIT
)

type HumbirdMessage struct {
	Block        HBBlock
	Mtype        HBMessageType
	Slot         int64
	Source       int64
	CertC        HBCert
	TS           int64
	Sig          []byte
	SlotBlockSig []byte
	Hash         string
	sync.RWMutex
}

func (self *HumbirdMessage) Serialize() ([]byte, error) {
	self.RLock()
	defer self.RUnlock()
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *HumbirdMessage) Deserialize(input []byte) error {
	self.Lock()
	defer self.Unlock()
	return msgpack.Unmarshal(input, self)
}

func (self *HumbirdMessage) Copy(msg *HumbirdMessage) {
	self.Lock()
	defer self.Unlock()
	self.Mtype = msg.Mtype
	self.Block.Copy(&msg.Block)
	self.Slot = msg.Slot
	self.Source = msg.Source
	self.CertC.Copy(&msg.CertC)
	self.TS = msg.TS
	if msg.Sig != nil {
		self.Sig = make([]byte, len(msg.Sig))
		copy(self.Sig, msg.Sig)
	} else {
		self.Sig = nil
	}
	self.Hash = msg.Hash
	if msg.SlotBlockSig != nil {
		self.SlotBlockSig = make([]byte, len(msg.SlotBlockSig))
		copy(self.SlotBlockSig, msg.SlotBlockSig)
	} else {
		self.SlotBlockSig = nil
	}

}

type HBCert struct {
	Slot      int64
	BlockHash string
	IDs       []int64
	Sigs      [][]byte
	Height    int
	sync.RWMutex
}

func (hc *HBCert) Init() {
	hc.Lock()
	defer hc.Unlock()
	hc.Slot = 0
	hc.BlockHash = ""
	hc.Sigs = make([][]byte, 0)
	hc.IDs = make([]int64, 0)
	hc.Height = 0
}

// Verify the votes (i.e., Sigs)
func (self *HBCert) VerifyVotes(size int) bool {
	self.RLock()
	defer self.RUnlock()
	if len(self.IDs) != len(self.Sigs) || len(self.IDs) < size {
		return false
	}

	for i := 0; i < len(self.Sigs); i++ {
		if !cryptolib.VerifySig(self.IDs[i], utils.StringToBytes(self.BlockHash), self.Sigs[i]) {
			p := fmt.Sprintf("a signature in the certificate from slot %v is not verified", self.Slot)
			logging.PrintLog(true, logging.ErrorLog, p)
			log.Fatalf(p)
			return false
		}
	}
	return true
}

func (self *HBCert) Serialize() ([]byte, error) {
	self.RLock()
	defer self.RUnlock()
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *HBCert) Deserialize(input []byte) error {
	self.Lock()
	defer self.Unlock()
	return msgpack.Unmarshal(input, self)
}

func (self *HBCert) Copy(msg *HBCert) {
	self.Lock()
	defer self.Unlock()
	self.Slot = msg.Slot
	self.BlockHash = msg.BlockHash
	if msg.IDs != nil {
		self.IDs = make([]int64, len(msg.IDs))
		copy(self.IDs, msg.IDs)
	} else {
		self.IDs = nil
	}
	if msg.Sigs != nil {
		self.Sigs = make([][]byte, len(msg.Sigs))
		for i := range self.Sigs {
			self.Sigs[i] = make([]byte, len(msg.Sigs[i]))
			copy(self.Sigs[i], msg.Sigs[i])
		}
		copy(self.Sigs, msg.Sigs)
	} else {
		self.Sigs = nil
	}
	self.Height = msg.Height
}

type HBBlock struct {
	Slot      int64
	Height    int
	Source    int64
	OPS       []pb.RawMessage
	HashP     string // hash of the parent block
	HashU     string // hash of the uncle block
	Hash      string // hash of the block itself
	Cflag     int
	Sig       []byte
	Timestamp int64
	sync.RWMutex
}

func (hb *HBBlock) Init() error {
	hb.Lock()
	defer hb.Unlock()
	hb.Slot = 0
	hb.Hash = ""
	hb.Height = 0
	return nil
}

func (self *HBBlock) SetHash() {
	self.RLock()
	if self.Hash != "" {
		log.Printf("[Warning] Try to set the Hash of HBBlock while the Hash is not nil")
		return
	}
	selfbytes, _ := self.Serialize()
	self.RUnlock()
	self.Lock()
	self.Hash = string(cryptolib.GenHash(selfbytes))
	self.Unlock()
}

func (self *HBBlock) Serialize() ([]byte, error) {
	self.RLock()
	defer self.RUnlock()
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *HBBlock) Deserialize(input []byte) error {
	self.Lock()
	defer self.Unlock()
	return msgpack.Unmarshal(input, self)
}

func (self *HBBlock) Copy(msg *HBBlock) {
	self.Lock()
	defer self.Unlock()
	self.Slot = msg.Slot
	self.Height = msg.Height
	self.Source = msg.Source
	if msg.OPS != nil {
		self.OPS = make([]pb.RawMessage, len(msg.OPS))
		copy(self.OPS, msg.OPS)
	} else {
		self.OPS = nil
	}
	self.HashP = msg.HashP
	self.HashU = msg.HashU
	self.Hash = msg.Hash
	self.Cflag = msg.Cflag
	if msg.Sig != nil {
		self.Sig = make([]byte, len(msg.Sig))
		copy(self.Sig, msg.Sig)
	} else {
		self.Sig = nil
	}
	self.Timestamp = msg.Timestamp

}

type StringHBMsgsMap struct {
	m map[string][]HumbirdMessage
	sync.RWMutex
}

func (s *StringHBMsgsMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[string][]HumbirdMessage)
}

func (s *StringHBMsgsMap) InsertItem(key string, value HumbirdMessage) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if !exist {
		s.m[key] = make([]HumbirdMessage, 0)
	}
	s.m[key] = append(s.m[key], value)
}

func (s *StringHBMsgsMap) Get(key string) ([]HumbirdMessage, bool) {
	s.RLock()
	defer s.RUnlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *StringHBMsgsMap) GetLen(key string) int {
	s.RLock()
	defer s.RUnlock()
	_, exist := s.m[key]
	if exist {
		return len(s.m[key])
	}
	return 0
}

type StringHBBlockMap struct {
	m map[string]HBBlock
	sync.RWMutex
}

func (s *StringHBBlockMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[string]HBBlock)
}

func (s *StringHBBlockMap) Insert(key string, value HBBlock) {
	s.Lock()
	defer s.Unlock()
	v := HBBlock{}
	v.Copy(&value)
	s.m[key] = v
}

func (s *StringHBBlockMap) Get(key string) (HBBlock, bool) {
	s.RLock()
	defer s.RUnlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *StringHBBlockMap) Delete(key string) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if exist {
		delete(s.m, key)
	}
}

type IntHBBlockMap struct {
	m map[int]HBBlock
	sync.RWMutex
}

func (s *IntHBBlockMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[int]HBBlock)
}

func (s *IntHBBlockMap) Get(key int) (HBBlock, bool) {
	s.Lock()
	defer s.Unlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *IntHBBlockMap) Insert(key int, value HBBlock) {
	s.Lock()
	defer s.Unlock()
	v := HBBlock{}
	v.Copy(&value)
	s.m[key] = v
}

func (s *IntHBBlockMap) GetLen() int {
	s.RLock()
	defer s.RUnlock()
	return len(s.m)
}

func (s *IntHBBlockMap) Delete(key int) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if exist {
		delete(s.m, key)
	}
}

type Int64HBBlockMap struct {
	m map[int64]HBBlock
	sync.RWMutex
}

func (s *Int64HBBlockMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[int64]HBBlock)
}

func (s *Int64HBBlockMap) Get(key int64) (HBBlock, bool) {
	s.Lock()
	defer s.Unlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *Int64HBBlockMap) Insert(key int64, value HBBlock) {
	s.Lock()
	defer s.Unlock()
	v := HBBlock{}
	v.Copy(&value)
	s.m[key] = v
}

func (s *Int64HBBlockMap) GetLen() int {
	s.RLock()
	defer s.RUnlock()
	return len(s.m)
}

func (s *Int64HBBlockMap) Delete(key int64) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if exist {
		delete(s.m, key)
	}
}
