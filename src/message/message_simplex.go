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

type SimplexMessageType int

const (
	SIMPLEXMessage_PROPOSAL SimplexMessageType = iota + 1
	SIMPLEXMessage_VOTE
	SIMPLEXMessage_FINALIZE
	SIMPLEXMessage_VIEWCHANGE
	SIMPLEXMessage_CLOCK
)

type SimplexCertificateType int

const (
	SIMPLEXBLOCKCERT SimplexCertificateType = iota + 1
	SIMPLEXCLOCKCERT
)

// SimplexMessage is a value carrier.
//
// It is created, copied, serialized and stored by value across the protocol,
// so concurrency control must live in the owning engine/container rather than
// inside the message object itself.
type SimplexMessage struct {
	// Nested payloads are also value objects and are copied when the message is copied.
	Block  SimplexBlock
	Mtype  SimplexMessageType
	View   int
	Source int64
	CertP  SimplexCert
	CertV  SimplexCert
	// The remaining fields are per-message metadata or signatures.
	TS           int64
	Sig          []byte
	Hash         string
	ViewBlockSig []byte
}

func cloneSimplexBytes(data []byte) []byte {
	if data == nil {
		return nil
	}
	out := make([]byte, len(data))
	copy(out, data)
	return out
}

func cloneSimplexRawMessages(items []pb.RawMessage) []pb.RawMessage {
	if items == nil {
		return nil
	}
	out := make([]pb.RawMessage, len(items))
	for i := range items {
		out[i] = pb.RawMessage{
			Msg:    cloneSimplexBytes(items[i].Msg),
			Result: items[i].Result,
		}
	}
	return out
}

func (self *SimplexMessage) Serialize() ([]byte, error) {
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *SimplexMessage) Deserialize(input []byte) error {
	return msgpack.Unmarshal(input, self)
}

func (self *SimplexMessage) Copy(msg *SimplexMessage) {
	// Copy keeps message values detached so later mutations do not alias slices.
	self.Mtype = msg.Mtype
	self.Block.Copy(&msg.Block)
	self.View = msg.View
	self.Source = msg.Source
	self.CertP.Copy(&msg.CertP)
	self.CertV.Copy(&msg.CertV)
	self.TS = msg.TS
	self.Sig = cloneSimplexBytes(msg.Sig)
	self.Hash = msg.Hash
	self.ViewBlockSig = cloneSimplexBytes(msg.ViewBlockSig)
}

// SimplexCert is also a value object.
//
// Certificates are assembled under engine/container locks and then propagated
// by value, so the certificate itself does not own synchronization.
type SimplexCert struct {
	View      int
	CType     SimplexCertificateType
	BlockHash string
	// These slices are copied on write/copy to avoid sharing backing arrays.
	IDs    []int64
	Sigs   [][]byte
	Height int
}

func (self *SimplexCert) Init(ctype SimplexCertificateType) {
	self.View = -1
	self.CType = ctype
	self.BlockHash = ""
	self.IDs = make([]int64, 0)
	self.Sigs = make([][]byte, 0)
	self.Height = 0
}

func (self *SimplexCert) VerifyVotes(size int) bool {
	if len(self.IDs) != len(self.Sigs) || len(self.IDs) < size {
		return false
	}
	payload := []byte{}
	if self.CType == SIMPLEXBLOCKCERT {
		payload = utils.StringToBytes(self.BlockHash)
	} else if self.CType == SIMPLEXCLOCKCERT {
		payload = utils.IntToBytes(self.View)
	} else {
		log.Fatalf("[Error] invalid Simplex certificate type")
	}
	for i := 0; i < len(self.Sigs); i++ {
		if !cryptolib.VerifySig(self.IDs[i], payload, self.Sigs[i]) {
			p := fmt.Sprintf("a signature in the certificate from view %v is not verified", self.View)
			logging.PrintLog(true, logging.ErrorLog, p)
			log.Fatalf(p)
			return false
		}
	}
	return true
}

func (self *SimplexCert) Serialize() ([]byte, error) {
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *SimplexCert) Deserialize(input []byte) error {
	return msgpack.Unmarshal(input, self)
}

func (self *SimplexCert) Copy(msg *SimplexCert) {
	// Copy deep-copies slice fields so the certificate remains an isolated value.
	self.View = msg.View
	self.CType = msg.CType
	self.BlockHash = msg.BlockHash
	if msg.IDs == nil {
		self.IDs = nil
	} else {
		self.IDs = make([]int64, len(msg.IDs))
		copy(self.IDs, msg.IDs)
	}
	if msg.Sigs == nil {
		self.Sigs = nil
	} else {
		self.Sigs = make([][]byte, len(msg.Sigs))
		for i := range self.Sigs {
			self.Sigs[i] = cloneSimplexBytes(msg.Sigs[i])
		}
	}
	self.Height = msg.Height
}

// SimplexBlock is a plain block payload carried through messages and caches.
//
// It is not treated as a shared mutable object; shared access is guarded by
// the engine lock or the map wrapper that stores block values.
type SimplexBlock struct {
	View   int
	Height int
	Source int64
	// OPS is copied when the block is copied so proposals/finalization do not alias.
	OPS       []pb.RawMessage
	HashP     string
	Hash      string
	Sig       []byte
	Timestamp int64
}

func (sb *SimplexBlock) Init() error {
	sb.View = 0
	sb.Hash = ""
	sb.Height = 0
	return nil
}

func (self *SimplexBlock) SetHash() {
	if self.Hash != "" {
		log.Printf("[Warning] Try to set the Hash of SimplexBlock while the Hash is not nil")
		return
	}
	selfbytes, _ := self.Serialize()
	self.Hash = string(cryptolib.GenHash(selfbytes))
}

func (self *SimplexBlock) Serialize() ([]byte, error) {
	msgser, err := msgpack.Marshal(self)
	if err != nil {
		return []byte(""), err
	}
	return msgser, nil
}

func (self *SimplexBlock) Deserialize(input []byte) error {
	return msgpack.Unmarshal(input, self)
}

func (self *SimplexBlock) Copy(msg *SimplexBlock) {
	// Copy deep-copies slice/signature fields to preserve value semantics.
	self.View = msg.View
	self.Height = msg.Height
	self.Source = msg.Source
	self.OPS = cloneSimplexRawMessages(msg.OPS)
	self.HashP = msg.HashP
	self.Hash = msg.Hash
	self.Timestamp = msg.Timestamp
	self.Sig = cloneSimplexBytes(msg.Sig)
}

func cloneSimplexMessages(items []SimplexMessage) []SimplexMessage {
	if items == nil {
		return nil
	}
	cloned := make([]SimplexMessage, len(items))
	for i := range items {
		cloned[i].Copy(&items[i])
	}
	return cloned
}

// StringSimplexBlockMap is used as a shared container.
//
// The mutex here protects concurrent access to the map itself; the stored block
// values remain lock-free value objects.
type StringSimplexBlockMap struct {
	m  map[string]SimplexBlock
	mu sync.RWMutex
}

func (s *StringSimplexBlockMap) Init() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m = make(map[string]SimplexBlock)
}

func (s *StringSimplexBlockMap) Insert(key string, value SimplexBlock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Store a detached copy so the map owns its own block value.
	v := SimplexBlock{}
	v.Copy(&value)
	s.m[key] = v
}

func (s *StringSimplexBlockMap) Get(key string) (SimplexBlock, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, exist := s.m[key]
	if !exist {
		return SimplexBlock{}, false
	}
	// Return a detached copy so callers never share the map-owned slice backing arrays.
	out := SimplexBlock{}
	out.Copy(&v)
	return out, true
}

// StringSimplexMsgsMap is a shared quorum-cache container keyed by block hash.
// The mutex protects the slice map; messages inside the slices are value copies.
type StringSimplexMsgsMap struct {
	m  map[string][]SimplexMessage
	mu sync.RWMutex
}

func (s *StringSimplexMsgsMap) Init() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m = make(map[string][]SimplexMessage)
}

func (s *StringSimplexMsgsMap) InsertItem(key string, value SimplexMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exist := s.m[key]
	if !exist {
		s.m[key] = make([]SimplexMessage, 0)
	}
	// Append a deep-copied message snapshot instead of sharing nested slices.
	v := SimplexMessage{}
	v.Copy(&value)
	s.m[key] = append(s.m[key], v)
}

func (s *StringSimplexMsgsMap) Get(key string) ([]SimplexMessage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, exist := s.m[key]
	if !exist {
		return nil, false
	}
	// Return detached copies so callers cannot mutate cached quorum evidence in place.
	return cloneSimplexMessages(v), true
}

func (s *StringSimplexMsgsMap) GetLen(key string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, exist := s.m[key]
	if exist {
		return len(s.m[key])
	}
	return 0
}

// IntSimplexMsgsMap is the shared quorum-cache container keyed by view number.
type IntSimplexMsgsMap struct {
	m  map[int][]SimplexMessage
	mu sync.RWMutex
}

func (s *IntSimplexMsgsMap) Init() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m = make(map[int][]SimplexMessage)
}

func (s *IntSimplexMsgsMap) InsertItem(key int, value SimplexMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exist := s.m[key]
	if !exist {
		s.m[key] = make([]SimplexMessage, 0)
	}
	v := SimplexMessage{}
	v.Copy(&value)
	s.m[key] = append(s.m[key], v)
}

func (s *IntSimplexMsgsMap) Get(key int) ([]SimplexMessage, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, exist := s.m[key]
	if !exist {
		return nil, false
	}
	return cloneSimplexMessages(v), true
}

func (s *IntSimplexMsgsMap) GetLen(key int) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, exist := s.m[key]
	if exist {
		return len(s.m[key])
	}
	return 0
}
