package message

import (
	"codebase/src/cryptolib"
	"codebase/src/logging"
	pb "codebase/src/proto/communication"
	"codebase/src/utils"
	"fmt"
	"github.com/vmihailenco/msgpack/v5"
	"log"
	"sync"
)

type SRRMessageType int

const (
	SRRMessage_PROPOSAL SRRMessageType = iota + 1
	SRRMessage_VOTE
	SRRMessage_EPOCHANGE
	SRRMessage_CLOCK
	SRRMessage_BLOCKSIG
)

type SRRCertificateType int

const (
	SRRBLOCKCERT SRRCertificateType = iota + 1
	SRRCLOCKCERT
)

type SyncRRMessage struct {
	Block         SRRBlock
	Mtype         SRRMessageType
	Epoch         int
	Source        int64
	CertP         SRRCert
	CertE         SRRCert
	TS            int64
	Sig           []byte
	Hash          string
	EpochBLockSig []byte //TODO: I think this can replace the Sig. A Sig should sign on the Epoch + block.
	sync.RWMutex
}

func (self *SyncRRMessage) Serialize() ([]byte, error) {
	self.RLock()
	defer self.RUnlock()
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *SyncRRMessage) Deserialize(input []byte) error {
	self.Lock()
	defer self.Unlock()
	return msgpack.Unmarshal(input, self)
}

func (self *SyncRRMessage) Copy(msg *SyncRRMessage) {
	self.Lock()
	defer self.Unlock()
	self.Mtype = msg.Mtype
	self.Block.Copy(&msg.Block)
	self.Epoch = msg.Epoch
	self.Source = msg.Source
	self.CertP.Copy(&msg.CertP)
	self.CertE.Copy(&msg.CertE)
	self.TS = msg.TS
	if msg.Sig == nil {
		self.Sig = msg.Sig
	} else {
		self.Sig = make([]byte, len(msg.Sig))
		copy(self.Sig, msg.Sig)
	}
	self.Hash = msg.Hash
	if msg.EpochBLockSig == nil {
		self.EpochBLockSig = msg.EpochBLockSig
	} else {
		self.EpochBLockSig = make([]byte, len(msg.EpochBLockSig))
		copy(self.EpochBLockSig, msg.EpochBLockSig)
	}
}

func (self *SyncRRMessage) CopyWithSerialize(msg *SyncRRMessage) error {
	msgser, err := msg.Serialize()
	if err != nil {
		return err
	}
	err = self.Deserialize(msgser)
	if err != nil {
		return err
	}
	return nil
}

type SRRCert struct {
	Epoch     int
	CType     SRRCertificateType
	BlockHash string
	IDs       []int64
	Sigs      [][]byte
	Height    int
	sync.RWMutex
}

func (self *SRRCert) Init(ctype SRRCertificateType) error {
	self.Lock()
	defer self.Unlock()
	self.Epoch = -1
	self.CType = ctype
	self.BlockHash = ""
	self.IDs = make([]int64, 0)
	self.Sigs = make([][]byte, 0)
	return nil
}

// Verify the votes (i.e., Sigs)
func (self *SRRCert) VerifyVotes(size int) bool {
	self.RLock()
	defer self.RUnlock()
	if len(self.IDs) != len(self.Sigs) || len(self.IDs) < size {
		return false
	}
	payload := []byte{}
	if self.CType == SRRBLOCKCERT {
		payload = utils.StringToBytes(self.BlockHash)
	} else if self.CType == SRRCLOCKCERT {
		payload = utils.IntToBytes(self.Epoch)
	} else {
		log.Fatalf("[Error] invalid CType. Check code.")
	}
	for i := 0; i < len(self.Sigs); i++ {
		if !cryptolib.VerifySig(self.IDs[i], payload, self.Sigs[i]) {
			p := fmt.Sprintf("a signature in the certificate from epoch %v is not verified", self.Epoch)
			logging.PrintLog(true, logging.ErrorLog, p)
			log.Fatalf(p)
			return false
		}
	}
	return true
}

func (self *SRRCert) Serialize() ([]byte, error) {
	self.RLock()
	defer self.RUnlock()
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *SRRCert) Deserialize(input []byte) error {
	self.Lock()
	defer self.Unlock()
	return msgpack.Unmarshal(input, self)
}

func (self *SRRCert) Copy(msg *SRRCert) {
	self.Lock()
	defer self.Unlock()
	self.Epoch = msg.Epoch
	self.CType = msg.CType
	self.BlockHash = msg.BlockHash
	if msg.IDs == nil {
		self.IDs = msg.IDs
	} else {
		self.IDs = make([]int64, len(msg.IDs))
		copy(self.IDs, msg.IDs)
	}
	if msg.Sigs == nil {
		self.Sigs = msg.Sigs
	} else {
		self.Sigs = make([][]byte, len(msg.Sigs))
		for i := range self.Sigs {
			self.Sigs[i] = make([]byte, len(msg.Sigs[i]))
			copy(self.Sigs[i], msg.Sigs[i])
		}
	}
	self.Height = msg.Height
}

func (self *SRRCert) CopyWithSerialize(msg *SRRCert) error {
	msgser, err := msg.Serialize()
	if err != nil {
		return err
	}
	err = self.Deserialize(msgser)
	if err != nil {
		return err
	}
	return nil
}

type SRRBlock struct {
	Epoch     int
	Height    int
	Source    int64
	OPS       []pb.RawMessage
	HashP     string // hash of the parent block
	Hash      string // hash of the block itself
	Sig       []byte
	Timestamp int64
	sync.RWMutex
}

func (hb *SRRBlock) Init() error {
	hb.Lock()
	defer hb.Unlock()
	hb.Epoch = 0
	hb.Hash = ""
	hb.Height = 0
	return nil
}

func (self *SRRBlock) SetHash() {
	self.RLock()
	if self.Hash != "" {
		log.Printf("[Warning] Try to set the Hash of SRRBlock while the Hash is not nil")
		return
	}
	selfbytes, _ := self.Serialize()
	self.RUnlock()
	self.Lock()
	self.Hash = string(cryptolib.GenHash(selfbytes))
	self.Unlock()
}

func (self *SRRBlock) Serialize() ([]byte, error) {
	self.RLock()
	defer self.RUnlock()
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *SRRBlock) Deserialize(input []byte) error {
	self.Lock()
	defer self.Unlock()
	return msgpack.Unmarshal(input, self)
}

func (self *SRRBlock) Copy(msg *SRRBlock) {
	self.Lock()
	defer self.Unlock()
	self.Epoch = msg.Epoch
	self.Height = msg.Height
	self.Source = msg.Source
	if msg.OPS == nil {
		self.OPS = msg.OPS
	} else {
		self.OPS = make([]pb.RawMessage, len(msg.OPS))
		copy(self.OPS, msg.OPS)
	}
	self.HashP = msg.HashP
	self.Hash = msg.Hash
	self.Timestamp = msg.Timestamp
	if msg.Sig == nil {
		self.Sig = msg.Sig
	} else {
		self.Sig = make([]byte, len(msg.Sig))
		copy(self.Sig, msg.Sig)
	}
}

func (self *SRRBlock) CopyWithSerialize(msg *SRRBlock) error {
	msgser, err := msg.Serialize()
	if err != nil {
		return err
	}
	err = self.Deserialize(msgser)
	if err != nil {
		return err
	}
	return nil
}

type StringSRRBlockMap struct {
	m map[string]SRRBlock
	sync.RWMutex
}

func (s *StringSRRBlockMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[string]SRRBlock)
}

func (s *StringSRRBlockMap) Insert(key string, value SRRBlock) {
	s.Lock()
	defer s.Unlock()
	v := SRRBlock{}
	v.Copy(&value)
	s.m[key] = v
}

func (s *StringSRRBlockMap) Get(key string) (SRRBlock, bool) {
	s.RLock()
	defer s.RUnlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *StringSRRBlockMap) Delete(key string) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if exist {
		delete(s.m, key)
	}
}

type IntSRRBlockMap struct {
	m map[int]SRRBlock
	sync.RWMutex
}

func (s *IntSRRBlockMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[int]SRRBlock)
}

func (s *IntSRRBlockMap) Get(key int) (SRRBlock, bool) {
	s.Lock()
	defer s.Unlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *IntSRRBlockMap) Insert(key int, value SRRBlock) {
	s.Lock()
	defer s.Unlock()
	v := SRRBlock{}
	v.Copy(&value)
	s.m[key] = v
}

func (s *IntSRRBlockMap) GetLen() int {
	s.RLock()
	defer s.RUnlock()
	return len(s.m)
}

func (s *IntSRRBlockMap) Delete(key int) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if exist {
		delete(s.m, key)
	}
}

type StringSRRMsgsMap struct {
	m map[string][]SyncRRMessage
	sync.RWMutex
}

func (s *StringSRRMsgsMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[string][]SyncRRMessage)
}

func (s *StringSRRMsgsMap) InsertItem(key string, value SyncRRMessage) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if !exist {
		s.m[key] = make([]SyncRRMessage, 0)
	}
	s.m[key] = append(s.m[key], value)
}

func (s *StringSRRMsgsMap) Get(key string) ([]SyncRRMessage, bool) {
	s.RLock()
	defer s.RUnlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *StringSRRMsgsMap) GetLen(key string) int {
	s.RLock()
	defer s.RUnlock()
	_, exist := s.m[key]
	if exist {
		return len(s.m[key])
	}
	return 0
}

type IntSRRMsgsMap struct {
	m map[int][]SyncRRMessage
	sync.RWMutex
}

func (s *IntSRRMsgsMap) Init() {
	s.Lock()
	defer s.Unlock()
	s.m = make(map[int][]SyncRRMessage)
}

func (s *IntSRRMsgsMap) InsertItem(key int, value SyncRRMessage) {
	s.Lock()
	defer s.Unlock()
	_, exist := s.m[key]
	if !exist {
		s.m[key] = make([]SyncRRMessage, 0)
	}
	s.m[key] = append(s.m[key], value)
}

func (s *IntSRRMsgsMap) Get(key int) ([]SyncRRMessage, bool) {
	s.RLock()
	defer s.RUnlock()
	v, exist := s.m[key]
	return v, exist
}

func (s *IntSRRMsgsMap) GetLen(key int) int {
	s.RLock()
	defer s.RUnlock()
	_, exist := s.m[key]
	if exist {
		return len(s.m[key])
	}
	return 0
}
