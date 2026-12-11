package vrf

import (
	"codebase/src/config"
	"codebase/src/cryptolib"
	"codebase/src/utils"
	"errors"
	"log"
)

func Prove(pk []byte, sk []byte, m []byte, id int64) (string, []byte, error) {
	if config.K1Config.LeadElect == "rotating-leader" {
		nn := config.FetchNumReplicas()
		v, _ := utils.StringToInt64(utils.BytesToString(m))
		eval := 0
		if v%int64(nn) == id {
			eval = 10000
		} else {
			// eval = id - v%int64(nn) + int64(nn)
		}
		return utils.IntToString(eval), nil, nil

	} else if config.K1Config.LeadElect == "predictable-vrf-randseed" {
		nn := config.FetchNumReplicas()
		v, _ := utils.StringToInt64(utils.BytesToString(m))
		randseq, _ := utils.GenerateNonRepeatingRand(0, nn-1, v)
		leader := randseq[0]
		// log.Printf("[VRF] leader = %d in view %v", leader, v)
		eval := "0"
		if int64(leader) == id {
			eval = "ZZZZZZZ"
		} else {
			eval = utils.Int64ToString(id)
		}
		return eval, nil, nil
	} else if config.K1Config.LeadElect == "predictable-vrf-hash" {
		// temporarily realize a simple predictable verifiable random function
		str := utils.BytesToString(m) + utils.Int64ToString(id)
		if str == "" {
			log.Fatalf("[Predictable-vrf Error] string is nil")
			return "", nil, nil
		}
		evalb := cryptolib.GenHash(utils.StringToBytes(str))
		eval := utils.BytesToString(evalb)
		return eval, nil, nil
	} else if config.K1Config.LeadElect == "unpredictable-vrf" {
		// TODO: to be implemented
		return "", nil, nil
	} else {
		log.Fatalf("[Error] undefined leader election mode in the conf.json.")
		return "", nil, nil
	}
}

func Verify(pk []byte, eval string, pi []byte, m []byte, id int64) (bool, error) {
	if config.K1Config.LeadElect == "rotating-leader" {
		eval2, _, _ := Prove(nil, nil, m, id)
		if eval2 == eval {
			return true, nil
		} else {
			return false, errors.New("[VRF Error] Verifying the proof of rotating-leader vrf failed.")
		}

	} else if config.K1Config.LeadElect == "predictable-vrf-randseed" {
		// temporarily realize a simple predictable verifiable random function
		eval2, _, _ := Prove(nil, nil, m, id)
		if eval2 == eval {
			return true, nil
		} else {
			return false, errors.New("[VRF Error] Verifying the proof of " +
				"predictable-VRF-randseed failed.")
		}
	} else if config.K1Config.LeadElect == "predictable-vrf-hash" {
		// temporarily realize a simple predictable verifiable random function
		eval2, _, _ := Prove(nil, nil, m, id)
		if eval2 == eval {
			return true, nil
		} else {
			return false, errors.New("[VRF Error] Verifying the proof of " +
				"predictable-VRF-hash failed.")
		}
	} else if config.K1Config.LeadElect == "unpredictable-vrf" {
		// TODO: to be implemented
		return false, nil
	} else {
		log.Fatalf("[Error] undefined leader election mode in the conf.json.")
		return false, nil
	}
}
