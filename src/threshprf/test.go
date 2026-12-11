// test
package threshprf

import (
	"fmt"
)

// Test with 5 participants and threshold 3.
func Test_course() {
	// The dealer generates and stores keys and public parameter C.
	n := 5
	k := 3
	Init_key_dealer(int64(n), int64(k))
	C := []byte("0123456789abcdef")

	//==========   Interaction with participant 1   =======================
	// Participant 1 publishes a share.
	id_1 := 1
	skb, vkx, vky := LoadkeyFromFiles(int64(id_1))
	share := Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 1's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_1))
	} else {
		fmt.Printf("\n share for party 1 is false")
	}
	//====================================================

	//==========   Interaction with participant 2   =======================
	// Participant 2 publishes a share.
	id_2 := 2
	skb, vkx, vky = LoadkeyFromFiles(int64(id_2))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 2's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_2))
	} else {
		fmt.Printf("\n share for party 2 is false")
	}
	//====================================================

	//==========   Interaction with participant 3   =======================
	// Participant 3 publishes a share.
	id_3 := 3
	skb, vkx, vky = LoadkeyFromFiles(int64(id_3))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 3's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_3))
	} else {
		fmt.Printf("\n share for party 3 is false")
	}
	//====================================================

	//=============  The user generates a random value. ========================
	idarr := []int64{int64(id_3), int64(id_2), int64(id_1)}
	prf := Compute_prf(idarr, int64(k))
	fmt.Printf("\n prf is %x", prf)
	//===================================================

	//============== Correctness check; this step only validates the algorithm. ======
	id_0 := 0
	skb, vkx, vky = LoadkeyFromFiles(int64(id_0))
	share = Compute_share(C, skb, vkx, vky)
	fmt.Printf("\n share_0 is %x", share[0:64])
	//====================================================

}

// Test with 10 participants and threshold 6.
func Test_course_10() {
	// The dealer generates and stores keys and public parameter C.
	n := 10
	k := 6
	Init_key_dealer(int64(n), int64(k))
	C := []byte("0123456789abcdef")

	//==========   Interaction with participant 1   =======================
	// Participant 1 publishes a share.
	id_1 := 1
	skb, vkx, vky := LoadkeyFromFiles(int64(id_1))
	share := Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 1's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_1))
	} else {
		fmt.Printf("\n share for party 1 is false")
	}
	//====================================================

	//==========   Interaction with participant 2   =======================
	// Participant 2 publishes a share.
	id_2 := 2
	skb, vkx, vky = LoadkeyFromFiles(int64(id_2))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 2's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_2))
	} else {
		fmt.Printf("\n share for party 2 is false")
	}
	//====================================================

	//==========   Interaction with participant 3   =======================
	// Participant 3 publishes a share.
	id_3 := 3
	skb, vkx, vky = LoadkeyFromFiles(int64(id_3))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 3's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_3))
	} else {
		fmt.Printf("\n share for party 3 is false")
	}
	//====================================================

	//==========   Interaction with participant 4   =======================
	// Participant 4 publishes a share.
	id_4 := 4
	skb, vkx, vky = LoadkeyFromFiles(int64(id_4))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 4's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_4))
	} else {
		fmt.Printf("\n share for party 4 is false")
	}
	//====================================================

	//==========   Interaction with participant 5   =======================
	// Participant 5 publishes a share.
	id_5 := 6
	skb, vkx, vky = LoadkeyFromFiles(int64(id_5))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 5's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_5))
	} else {
		fmt.Printf("\n share for party 5 is false")
	}
	//====================================================

	//==========   Interaction with participant 6   =======================
	// Participant 6 publishes a share.
	id_6 := 7
	skb, vkx, vky = LoadkeyFromFiles(int64(id_6))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 6's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_6))
	} else {
		fmt.Printf("\n share for party 6 is false")
	}

	id_7 := 8
	skb, vkx, vky = LoadkeyFromFiles(int64(id_7))
	share = Compute_share(C, skb, vkx, vky)

	// The user checks whether participant 7's share is valid, storing it if valid and discarding it otherwise.
	if Verify_share(C, vkx, vky, share) == true {
		Store_share(share, int64(id_7))
	} else {
		fmt.Printf("\n share for party 6 is false")
	}
	//====================================================

	//=============  The user generates a random value. ========================
	idarr := []int64{int64(id_1), int64(id_2), int64(id_3), int64(id_4), int64(id_5), int64(id_6)}
	prf := Compute_prf(idarr, int64(k))
	fmt.Printf("\n prf is %x", prf)
	//===================================================

	idarr = []int64{int64(id_2), int64(id_7), int64(id_1), int64(id_4), int64(id_5), int64(id_6)}
	prf1 := Compute_prf(idarr, int64(k))
	fmt.Printf("\n prf1 is %x", prf1)

	//============== Correctness check; this step only validates the algorithm. ======
	id_0 := 0
	skb, vkx, vky = LoadkeyFromFiles(int64(id_0))
	share = Compute_share(C, skb, vkx, vky)
	fmt.Printf("\n share_0 is %x", share[0:64])
	//====================================================

}
