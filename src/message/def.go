package message

type TypeOfMessage int

const (
	ABA_ALL TypeOfMessage = iota + 1
	ABA_BVAL
	ABA_AUX
	ABA_CONF
	ABA_FINAL
	HACSS_ALL
	HACSS_SEND
	HACSS_ECHO
	HACSS_READY
	HACSS_RECONSTRUCT
	HotStuff_Msg
	Rondo_Msg
	Humbird1_Msg
	Humbird2_Msg
	SyncRR_Msg
	Simplex_Msg
	Koala1_Msg
	MMR_Msg
)

type ProtocolType int

const (
	RBC      ProtocolType = 1
	ABA      ProtocolType = 2
	ECRBC    ProtocolType = 3
	CBC      ProtocolType = 4
	EVCBC    ProtocolType = 5
	MVBA     ProtocolType = 6
	HACSS    ProtocolType = 7
	HotStuff ProtocolType = 8
	Rondo    ProtocolType = 9
	Humbird1 ProtocolType = 10
	Humbird2 ProtocolType = 11
	SyncRR   ProtocolType = 12
	Simplex  ProtocolType = 13
	Koala1   ProtocolType = 14
	MMR      ProtocolType = 15
)

type VCBCType int

const (
	DEFAULT_HASH VCBCType = 0
	MERKLE       VCBCType = 1
)
