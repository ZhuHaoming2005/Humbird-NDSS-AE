/*
Loading configuration parameters from configuration file.
The file path is hard-coded to ../etc/conf.json.
TODO:
1) The file path can be tailored to different paths according to the deployment environments.
2) Need to validate the format of the configuration parameters
*/

package config

import (
	logging "codebase/src/logging"
	"codebase/src/utils"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"path"
	"strings"
)

var nodeIDs []string
var nodes map[string]string
var portMap map[string]string
var nodesReverse map[string]string
var verbose bool
var maxBatchSize int
var maxTxSize int
var sleepTimer int
var clientTimer int
var broadcastTimer int
var evalMode int
var recordVirtualTxInfo bool
var evalInterval int
var local bool
var maliciousNode bool
var maliciousMode int
var maliciousNID []int64

var tParameter int

var thresholdMode int

var cryptoOpt int
var splitPorts bool
var logOpt int
var consensus int
var persistLevel int
var rbc int
var batchSize int

var numOfMal int
var numOfSleepy int
var viewChange bool
var gat bool
var rotatingTime int
var randomLeaderElection bool
var leaderRandSeed int64

var HB1Config Humbird1Config = Humbird1Config{
	LargeSlotCount: 0,
}

var HB2Config Humbird2Config = Humbird2Config{
	LargeSlotCount: 0,
}

var SRRConfig SyncRRConfig = SyncRRConfig{
	LargeEpochCount: 0,
}

var SXConfig SimplexConfig = SimplexConfig{
	LargeViewCount: 0,
}

var K1Config Koala1Config = Koala1Config{}

var MmrConfig MMRConfig = MMRConfig{}

// var numOfActualSleep int
// var partChurn bool
// var sleepTime int
// var sleepSeq int
var test Test

type TestType int

const (
	Test_off                            TestType = 0
	Test_SleepyHotStuff_PartChurn       TestType = 1
	Test_HotStuff_NoPersist_DoubleSpend TestType = 2
	Test_HotStuff_Persist_DoubleSpend   TestType = 3
	Test_Koala2_DoubleSpend             TestType = 4
)

type RecModeType int

const (
	NoRec       RecModeType = 0
	RecFromDisk RecModeType = 1
	RecKoala2   RecModeType = 2 // recovering without disk
)

type System struct {
	MaxBatchSize         int            `json:"maxBatchSize"`        // Max batch size for consensus
	MaxTxSize            int            `json:"maxTxSize"`           // Max Tx size for consensus
	SleepTimer           int            `json:"sleepTimer"`          // Timer for the while loops to monitor the status of requests. Should be a small value
	ClientTimer          int            `json:"clientTimer"`         // Timer for clients to monitor the responses and see whether the requests should be re-transmitted.
	BroadcastTimer       int            `json:"broadcastTimer"`      // Timer used for replicas to send gRPC messages to each other. Should be set to a value that is close to RTT
	TParameter           int            `json:"tParameter"`          // coin set 1 when round less than TParameter
	Verbose              bool           `json:"verbose"`             // Whether log messages should be printed.
	EvalMode             int            `json:"evalMode"`            // Evaluation mode.
	RecordVirtualTxInfo  bool           `json:"recordVirtualTxInfo"` // Whether protocols should emit virtual transaction performance records.
	ThresholdMode        int            `json:"thresholdMode"`
	EvalInterval         int            `json:"evalInterval"` // Interval for assessing throughput
	CryptoOpt            int            `json:"cryptoOpt"`    // Crypto library option
	LogOpt               int            `json:"logOpt"`
	Local                bool           `json:"local"`         // Local or not
	MaliciousNode        bool           `json:"maliciousNode"` // Simulate a simple malicious node
	MaliciousMode        int            `json:"maliciousMode"` //
	MaliciousNID         string         `json:"maliciousNID"`  // Malicious node id
	SplitPorts           bool           `json:"splitPorts"`    // Split ports for request handler and server
	Consensus            int            `json:"consensus"`     // Protocol
	PersistLevel         int            `json:"PersistLevel"`
	RBCType              int            `json:"RBCType"`     //RBC
	Replicas             []Replica      `json:"replicas"`    // Replica information
	BatchSize            int            `json:"batchSize"`   // batch size in each epoch
	GAT                  bool           `json:"GAT"`         // assume GAT or not
	NumOfMal             int            `json:"numOfMal"`    // tolerance of byzantine replicas
	NumOfSleepy          int            `json:"numOfSleepy"` // tolerance of sleepy replicas
	ViewChange           bool           `json:"viewChange"`
	RotatingTime         int            `json:"rotatingTime"`
	RandomLeaderElection bool           `json:"randomLeaderElection"`
	LeaderRandSeed       int64          `json:"leaderRandSeed"`
	Test                 Test           `json:"test"`
	Humbird1             Humbird1Config `json:"humbird1"`
	Humbird2             Humbird2Config `json:"humbird2"`
	SyncRR               SyncRRConfig   `json:"syncRR"`
	Simplex              SimplexConfig  `json:"simplex"`
	Koala1               Koala1Config   `json:"koala1"`
	MMR                  MMRConfig      `json:"mmr"`
	// HotStuff	   HotStuffConfig `json:"hotStuff"`
}

type Humbird1Config struct {
	Delta1         int  `json:"Delta1"` // millisecond
	Delta2         int  `json:"Delta2"` // millisecond
	LargeDelta1    int  `json:"largeDelta1"`
	LargeDelta2    int  `json:"largeDelta2"`
	LargeSlotCount int  `json:"largeSlotCount"`
	VoteAtDelta    bool `json:"voteAtDelta"` // whether the replica must vote at tau_t+Delta or after tau_t+Delta.
	SyncPeriod     int  `json:"syncPeriod"`  // The needed time to sync speed after receiving the first request from clients

	NumOfMal      int    `json:"numOfMal"`
	Test          string `json:"test"`
	FaultRandSeed int64  `json:"faultRandSeed"`

	OptimizeFor1h1m bool `json:"optimizeFor1h1m"`
}

type Humbird2Config struct {
	Delta              int  `json:"Delta"`      // millisecond per phase; slot duration = 2 * Delta
	LargeDelta         int  `json:"largeDelta"` // millisecond per phase for large slots; slot duration = 2 * LargeDelta
	LargeSlotCount     int  `json:"largeSlotCount"`
	SyncPeriod         int  `json:"syncPeriod"` // The needed time to sync speed after receiving the first request from clients
	AllowEarlyProposal bool `json:"allowEarlyProposal"`

	NumOfMal      int    `json:"numOfMal"`
	Test          string `json:"test"`
	FaultRandSeed int64  `json:"faultRandSeed"`

	OptimizeFor1h1m bool `json:"optimizeFor1h1m"`
}

type SyncRRConfig struct {
	Delta           int  `json:"Delta"`
	FwdProposal     bool `json:"fwdProposal"` // whether to forward received proposal.
	ImmediateCommit bool `json:"immediateCommit"`
	LargeDelta      int  `json:"largeDelta"`
	LargeEpochCount int  `json:"largeEpochCount"`
	SyncPeriod      int  `json:"syncPeriod"`

	NumofMal      int    `json:"numOfMal"`
	Test          string `json:"test"`
	FaultRandSeed int64  `json:"faultRandSeed"`
}

type SimplexConfig struct {
	Delta          int  `json:"Delta"`
	LargeDelta     int  `json:"largeDelta"`
	LargeViewCount int  `json:"largeViewCount"`
	SyncPeriod     int  `json:"syncPeriod"`
	FwdNoCert      bool `json:"FwdNoCert"` // When true, skip forwarding certificate in advanceView (test only, keeps n^2 complexity).

	NumofMal      int    `json:"numOfMal"`
	Test          string `json:"test"`
	FaultRandSeed int64  `json:"faultRandSeed"`
}

type Koala1Config struct {
	Delta         int    `json:"Delta"`
	SyncPeriod    int    `json:"syncPeriod"`
	NumofMal      int    `json:"numOfMal"`
	LeadElect     string `json:"leadElect"`
	Test          string `json:"test"`
	FaultRandSeed int64  `json:"faultRandSeed"`
}

type MMRConfig struct {
	Delta         int    `json:"Delta"`
	SyncPeriod    int    `json:"syncPeriod"`
	NumofMal      int    `json:"numOfMal"`
	LeadElect     string `json:"leadElect"`
	Test          string `json:"test"`
	FaultRandSeed int64  `json:"faultRandSeed"`
}

type HotStuffConfig struct {
}

type Replica struct {
	ID   string `json:"id"`   // ID of the node
	Host string `json:"host"` // IP address
	Port string `json:"port"` // Port number
}

type Test struct {
	TestId TestType  `json:"testId"`
	Param  TestParam `json:"param"`
}

type TestParam struct {
	Replicas         []SleepyReplica `json:"replicas"`
	NumOfActualSleep int             `json:"NumOfActualSleep"`
	SleepTime        int             `json:"sleepTime"`
	SleepSeq         int             `json:"sleepSeq"`
}

type SleepyReplica struct {
	Id        string      `json:"id"`
	SleepTime int         `json:"sleepTime"`
	SleepSeq  int         `json:"sleepSeq"`
	RecMode   RecModeType `json:"recMode"`
}

func LoadConfig() bool {

	nodes = make(map[string]string)
	nodesReverse = make(map[string]string)
	portMap = make(map[string]string)
	nodeIDs = make([]string, 0)

	exepath, err := os.Executable()
	if err != nil {
		p := "[Configuration Error]  Failed to get path for the executable"
		logging.PrintLog(true, logging.ErrorLog, p)
		os.Exit(1)
		return false
	}

	// p1 := path.Dir(exepath)
	//fmt.Println("exepath %s", exepath)
	// homepath := path.Dir(p1)
	homepath := path.Dir(exepath)
	fmt.Printf("homepath %s\n", homepath)

	defaultFileName := homepath + "/etc/conf.json"
	f, err := os.Open(defaultFileName)
	if err != nil {
		p := fmt.Sprintf("[Configuration Error] Failed to open config file: %v", err)
		logging.PrintLog(true, logging.ErrorLog, p)
		os.Exit(1)
		return false
	}
	defer f.Close()
	var system System
	byteValue, _ := ioutil.ReadAll(f)

	json.Unmarshal(byteValue, &system)
	for i := 0; i < len(system.Replicas); i++ {
		nodeIDs = append(nodeIDs, system.Replicas[i].ID)
		addr := system.Replicas[i].Host + ":" + system.Replicas[i].Port
		nodes[system.Replicas[i].ID] = addr
		nodesReverse[addr] = system.Replicas[i].ID
		portMap[system.Replicas[i].ID] = ":" + system.Replicas[i].Port
	}

	maxBatchSize = system.MaxBatchSize
	maxTxSize = system.MaxTxSize

	sleepTimer = system.SleepTimer
	clientTimer = system.ClientTimer
	broadcastTimer = system.BroadcastTimer
	batchSize = system.BatchSize

	tParameter = system.TParameter
	if tParameter > 0 {
		log.Printf("********************************************************************************\n")
		log.Printf("** Note coin in RABA will be always 1 when round is equal or lesser than %d.\n", tParameter)
		log.Printf("********************************************************************************\n")
	}

	verbose = system.Verbose
	evalMode = system.EvalMode
	recordVirtualTxInfo = system.RecordVirtualTxInfo
	thresholdMode = system.ThresholdMode
	evalInterval = system.EvalInterval
	local = system.Local
	cryptoOpt = system.CryptoOpt
	maliciousNode = system.MaliciousNode
	maliciousMode = system.MaliciousMode
	splitPorts = system.SplitPorts
	logOpt = system.LogOpt

	//get malicious node id
	mnidList := system.MaliciousNID
	mlist := strings.Split(mnidList, ",")
	consensus = system.Consensus
	rbc = system.RBCType

	persistLevel = system.PersistLevel
	numOfMal = system.NumOfMal
	numOfSleepy = system.NumOfSleepy

	viewChange = system.ViewChange
	gat = system.GAT
	rotatingTime = system.RotatingTime
	randomLeaderElection = system.RandomLeaderElection
	leaderRandSeed = system.LeaderRandSeed
	// numOfActualSleep = system.NumOfActualSleep
	// partChurn = system.PartChurn
	// sleepTime = system.SleepTime
	// sleepSeq = system.SleepSeq
	test = system.Test

	for i := 0; i < len(mlist); i++ {
		tmp, err := utils.StringToInt64(mlist[i])
		if err != nil {
			fmt.Printf("Incorrect list of malicious node. Please double check conf.json, %v, mlist %v", mlist[i], mlist)
			continue
		}
		maliciousNID = append(maliciousNID, tmp)
	}

	HB1Config = system.Humbird1
	HB2Config = system.Humbird2
	// log.Printf("hb1config:%v", HB1Config)
	SRRConfig = system.SyncRR
	SXConfig = system.Simplex
	// log.Printf("syncRR:%v", SRRConfig)
	K1Config = system.Koala1
	MmrConfig = system.MMR

	return true
}

func FetchLogOpt() int {
	return logOpt
}

func TParameter() int {
	return tParameter
}

func MaxBatchSize() int {
	return maxBatchSize
}

func MaxTxSize() int { return maxTxSize }

// IP address of a node
func FetchAddress(id string) string {
	return nodes[id]
}

func FetchPort(id string) string {
	return portMap[id]
}

// Get list of nodes
func FetchNodes() []string {
	return nodeIDs
}

// Total number of replicas
func FetchNumReplicas() int {
	return len(nodes)
}

// Get the id (string format) of a node given the address (ip and port number)
func FetchReplicaID(addr string) string {
	return nodesReverse[addr]
}

func FetchSleepTimer() int {
	return sleepTimer
}

func FetchClientTimer() int {
	return clientTimer
}

func FetchBroadcastTimer() int {
	return broadcastTimer
}

func FetchBatchSize() int {
	return batchSize
}

func FetchVerbose() bool {
	return verbose
}

func EvalMode() int {
	return evalMode
}

func RecordVirtualTxInfo() bool {
	return recordVirtualTxInfo
}

func ThresholdMode() int {
	return thresholdMode
}

func CryptoOption() int {
	return cryptoOpt
}

func EvalInterval() int {
	return evalInterval
}

func Local() bool {
	return local
}

func MaliciousNode() bool {
	return maliciousNode
}

func MaliciousMode() int {
	return maliciousMode
}

func MaliciousNID(nid int64) bool {
	for i := 0; i < len(maliciousNID); i++ {
		if nid == maliciousNID[i] {
			return true
		}
	}
	return false
}

func SplitPorts() bool {
	return splitPorts
}

func Consensus() int {
	return consensus
}

func PersistLevel() int {
	return persistLevel
}

func RBCType() int {
	return rbc
}

func FetchNumOfMal() int {
	return numOfMal
}

func FetchNumOfSleepy() int {
	return numOfSleepy
}

func IsViewChangeMode() bool {
	return viewChange
}

func GAT() bool {
	return gat
}

func FetchRotatingTime() int { return rotatingTime }

func FetchRandomLeaderElection() bool { return randomLeaderElection }

func FetchLeaderRandSeed() int64 { return leaderRandSeed }

func FetchTestTypeAndParam() (TestType, TestParam) {
	return test.TestId, test.Param
}
