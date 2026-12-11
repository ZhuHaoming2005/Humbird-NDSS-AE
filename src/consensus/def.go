package consensus

import (
	"codebase/src/communication/sender"
	"codebase/src/config"
	"codebase/src/cryptolib"
	"codebase/src/utils"
	"log"
	"sync"
	"time"
)

type ConsensusType int

const (
	HotStuff ConsensusType = iota + 1
	Humbird1
	Sync_RR // rotating-leader BFT SMR (a upgraded version of rotating-leader sync hotstuff)
	Humbird2
	Simplex
)

type RbcType int

const (
	RBC   RbcType = 0
	ECRBC RbcType = 1
)

type TypeOfBuffer int32

const (
	BUFFER TypeOfBuffer = 0
	CACHE  TypeOfBuffer = 1
)

type ConsensusStatus int

const (
	PREPREPARED ConsensusStatus = 0
	PREPARED    ConsensusStatus = 1
	COMMITTED   ConsensusStatus = 2
	BOTHPANDC   ConsensusStatus = 3
)

func GetInstanceID(input int) int {
	return input + n*epoch.Get() //baseinstance*epoch.Get()
}

func GetIndexFromInstanceID(input int, e int) int {
	return input - n*e
}

func GetInstanceIDsOfEpoch() []int {
	var output []int
	for i := 0; i < len(members); i++ {
		output = append(output, GetInstanceID(members[i]))
	}
	return output
}

func StartHandler(rid string, mem string) {
	id, errs = utils.StringToInt64(rid)
	if errs != nil {
		log.Printf("[Error] Replica id %v is not valid. Double check the configuration file", id)
		return
	}
	iid, _ = utils.StringToInt(rid)

	config.LoadConfig()
	cryptolib.StartCrypto(id, config.CryptoOption())
	consensus = ConsensusType(config.Consensus())

	n = config.FetchNumReplicas()
	curStatus.Init()
	epoch.Init()
	midTime = make(map[int]int64)
	RequestQueue.Init()
	MsgQueue.Init()
	verbose = config.FetchVerbose()
	sleepTimerValue = config.FetchSleepTimer()

	log.Printf("sleeptimer value %v", sleepTimerValue)
	sender.StartSender(rid)

	switch consensus {

	case Humbird1:
		log.Printf("running Humbird1")
		log.Printf("Humbird1 Configuration: %v", config.HB1Config)
		for RequestQueue.IsEmpty() {
			// wait until the first client sends its first request.
			// then we start the rotating SLotTimer.
			// In other words, we view the time the first request is received
			//as the beginning of the system.
			continue
		}
		HB1Engine = NewHumbird1Engine()
		// Sync speed. Wait to the time GenesisTime + syncPeriod.
		now := utils.MakeTimestamp()
		syncTime := int64(config.HB1Config.SyncPeriod)
		rem := GenesisTime + syncTime - now
		if rem > 0 {
			log.Printf("Remaining to the start time: %d, Sleep.", rem)
			time.Sleep(time.Duration(rem) * time.Millisecond)
			now = utils.MakeTimestamp()
			rem = GenesisTime + syncTime - now
			log.Printf("After sleep, now: %d, GenesisTime + syncTime: %d", now, GenesisTime+syncTime)
		} else {
			log.Printf("[Warning] When !queue.empty(), now:%d > GenesisTime + syncTime:%d", now, GenesisTime+syncTime)
		}
		HB1Engine.StartConsensus()

	case Humbird2:
		log.Printf("running Humbird2")
		log.Printf("Humbird2 Configuration: %v", config.HB2Config)
		for RequestQueue.IsEmpty() {
			continue
		}
		HB2Engine = NewHumbird2Engine()
		now := utils.MakeTimestamp()
		syncTime := int64(config.HB2Config.SyncPeriod)
		rem := GenesisTime + syncTime - now
		if rem > 0 {
			log.Printf("Remaining to the start time: %d, Sleep.", rem)
			time.Sleep(time.Duration(rem) * time.Millisecond)
			now = utils.MakeTimestamp()
			rem = GenesisTime + syncTime - now
			log.Printf("After sleep, now: %d, GenesisTime + syncTime: %d", now, GenesisTime+syncTime)
		} else {
			log.Printf("[Warning] When !queue.empty(), now:%d > GenesisTime + syncTime:%d", now, GenesisTime+syncTime)
		}
		HB2Engine.StartConsensus()

	case Sync_RR:
		log.Printf("running Sync_RR")
		log.Printf("SyncRR Configuration: %v", config.SRRConfig)
		SRREngine = NewSyncRREngine()
		cryptolib.StartECDSA(id)
		// wait until receiving the first request.
		for RequestQueue.IsEmpty() {
			continue
		}

		// Sync speed. Wait to the time GenesisTime+syncPeriod.
		now := utils.MakeTimestamp()
		syncTime := int64(config.SRRConfig.SyncPeriod)
		rem := GenesisTime + syncTime - now
		if rem > 0 {
			log.Printf("Remaining to the start time: %d, Sleep.", rem)
			time.Sleep(time.Duration(rem) * time.Millisecond)
			now = utils.MakeTimestamp()
			rem = GenesisTime + syncTime - now
			log.Printf("After sleep, now: %d, GenesisTime + syncTime: %d", now, GenesisTime+syncTime)
		} else {
			log.Printf("[Warning] When !queue.empty(), now:%d > GenesisTime + syncTime:%d", now, GenesisTime+syncTime)
		}
		SRREngine.StartConsensus()
	case Simplex:
		log.Printf("running Simplex")
		log.Printf("Simplex Configuration: %v", config.SXConfig)
		SimplexEngine = NewSimplexEngine()
		cryptolib.StartECDSA(id)
		for RequestQueue.IsEmpty() {
			continue
		}

		now := utils.MakeTimestamp()
		syncTime := int64(config.SXConfig.SyncPeriod)
		rem := GenesisTime + syncTime - now
		if rem > 0 {
			log.Printf("Remaining to the start time: %d, Sleep.", rem)
			time.Sleep(time.Duration(rem) * time.Millisecond)
			now = utils.MakeTimestamp()
			rem = GenesisTime + syncTime - now
			log.Printf("After sleep, now: %d, GenesisTime + syncTime: %d", now, GenesisTime+syncTime)
		} else {
			log.Printf("[Warning] When !queue.empty(), now:%d > GenesisTime + syncTime:%d", now, GenesisTime+syncTime)
		}
		SimplexEngine.StartConsensus()
	default:
		log.Fatalf("Consensus type: %v not supported", consensus)
	}
}

type QueueHead struct {
	Head string
	sync.RWMutex
}

func (c *QueueHead) Set(head string) {
	c.Lock()
	defer c.Unlock()
	c.Head = head
}

func (c *QueueHead) Get() string {
	c.RLock()
	defer c.RUnlock()
	return c.Head
}

type CurStatus struct {
	enum Status
	sync.RWMutex
}

type Status int

const (
	READY      Status = 0
	PROCESSING Status = 1
	VIEWCHANGE Status = 2
	SLEEPING   Status = 3
	RECOVERING Status = 4
)

func (c *CurStatus) Set(status Status) {
	c.Lock()
	defer c.Unlock()
	c.enum = status
}

func (c *CurStatus) Init() {
	c.Lock()
	defer c.Unlock()
	c.enum = READY
}

func (c *CurStatus) Get() Status {
	c.RLock()
	defer c.RUnlock()
	return c.enum
}
