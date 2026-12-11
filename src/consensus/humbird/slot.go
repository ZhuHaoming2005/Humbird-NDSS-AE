package humbird

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

// Slot tracks the local view of the current slot and its timing parameters.
type Slot struct {
	inner         int64
	startTime     int64
	endTime       int64
	delta1        int
	delta2        int
	duration      int
	slotDurations []SlotDurationInfo
	sync.RWMutex
}

// SlotDurationInfo describes a continuous period where slot timing stays fixed.
type SlotDurationInfo struct {
	TransitionSlot      int64
	TransitionTimestamp int64
	SlotDuration        int
	SlotDelta1          int
	SlotDelta2          int
}

// Init validates the timing schedule and resets the slot state.
func (slot *Slot) Init(slotDurations []SlotDurationInfo) {
	slot.Lock()
	defer slot.Unlock()
	if valid, err := slot.checkSlotDurations(slotDurations); !valid {
		log.Fatalf("[Error] %v", err)
	}
	slot.slotDurations = slotDurations
	slot.inner = 0
	slot.startTime = 0
	slot.endTime = 0
}

// Load returns the current slot number.
func (slot *Slot) Load() int64 {
	slot.RLock()
	defer slot.RUnlock()
	return slot.inner
}

// GetStartTime returns the start time of the current slot.
func (slot *Slot) GetStartTime() (int64, error) {
	slot.RLock()
	defer slot.RUnlock()
	if slot.startTime != 0 {
		return slot.startTime, nil
	}
	return 0, errors.New("the start time is 0")
}

// GetEndTime returns the end time of the current slot.
func (slot *Slot) GetEndTime() (int64, error) {
	slot.RLock()
	defer slot.RUnlock()
	if slot.endTime != 0 {
		return slot.endTime, nil
	}
	return 0, errors.New("the end time is 0")
}

// GetSlotStartTime computes the start time of an arbitrary slot based on the timing schedule.
func (slot *Slot) GetSlotStartTime(slotNum int64) int64 {
	slot.RLock()
	defer slot.RUnlock()
	index := 0
	for i := 0; i < len(slot.slotDurations); i++ {
		if slotNum >= slot.slotDurations[i].TransitionSlot {
			index = i
		} else {
			break
		}
	}
	info := slot.slotDurations[index]
	return info.TransitionTimestamp + (slotNum-info.TransitionSlot)*int64(info.SlotDuration)
}

// GetDuration returns the current slot duration.
func (slot *Slot) GetDuration() int {
	return slot.duration
}

// GetDelta1 returns the current first-phase duration.
func (slot *Slot) GetDelta1() int {
	return slot.delta1
}

// GetDelta2 returns the current second-phase duration.
func (slot *Slot) GetDelta2() int {
	return slot.delta2
}

// Delta1Value returns delta1 under lock for callers that need a synchronized read.
func (slot *Slot) Delta1Value() int {
	slot.RLock()
	defer slot.RUnlock()
	return slot.delta1
}

// Calibrate aligns the local slot view with the current wall clock.
func (slot *Slot) Calibrate() {
	slot.Lock()
	defer slot.Unlock()
	now := time.Now().UnixMilli()
	nowSlot := int64(0)
	index := 0
	for ; index < len(slot.slotDurations)-1; index++ {
		if now >= slot.slotDurations[index].TransitionTimestamp && now < slot.slotDurations[index+1].TransitionTimestamp {
			break
		}
	}
	currentDuration := slot.slotDurations[index]
	nowSlot = currentDuration.TransitionSlot + (now-currentDuration.TransitionTimestamp)/int64(currentDuration.SlotDuration)
	slot.inner = nowSlot
	slot.duration = currentDuration.SlotDuration
	slot.delta1 = currentDuration.SlotDelta1
	slot.delta2 = currentDuration.SlotDelta2
	slot.startTime = currentDuration.TransitionTimestamp + (nowSlot-currentDuration.TransitionSlot)*int64(currentDuration.SlotDuration)
	slot.endTime = slot.startTime + int64(slot.duration)
}

// Increment moves to the next slot and applies any scheduled timing transition.
func (slot *Slot) Increment() {
	slot.Lock()
	defer slot.Unlock()
	slot.inner++
	slot.startTime = slot.endTime
	for i := 0; i < len(slot.slotDurations); i++ {
		if slot.inner < slot.slotDurations[i].TransitionSlot {
			break
		}
		if slot.inner == slot.slotDurations[i].TransitionSlot {
			slot.duration = slot.slotDurations[i].SlotDuration
			slot.delta1 = slot.slotDurations[i].SlotDelta1
			slot.delta2 = slot.slotDurations[i].SlotDelta2
			log.Printf("Change slot duration to %d ms, delta1 to %d ms, delta2 to %d ms", slot.duration, slot.delta1, slot.delta2)
			break
		}
	}
	slot.endTime = slot.startTime + int64(slot.duration)
}

// RemainingToNext returns the remaining time until the next slot boundary.
func (slot *Slot) RemainingToNext() int64 {
	slot.RLock()
	defer slot.RUnlock()
	delta := slot.endTime - time.Now().UnixMilli()
	if delta < 0 {
		delta = 0
	}
	return delta
}

// CheckFuture checks whether the given slot is a small, acceptable future drift.
func (slot *Slot) CheckFuture(given int64) (bool, error) {
	const rejectedSlotDrift int = 2
	slot.RLock()
	defer slot.RUnlock()
	if given <= slot.inner {
		return false, nil
	}
	if given == slot.inner+1 {
		return true, nil
	}
	err := fmt.Errorf("[Error] current slot: %d, given message from slot: %d, Too large slot drift: %d, REJECTED_SLOT_DRIFT: %d", slot.inner, given, given-slot.inner, rejectedSlotDrift)
	return false, err
}

// Copy copies the full slot state, including the timing schedule.
func (slot *Slot) Copy(input *Slot) {
	slot.Lock()
	defer slot.Unlock()
	slot.inner = input.inner
	slot.duration = input.duration
	slot.delta1 = input.delta1
	slot.delta2 = input.delta2
	slot.startTime = input.startTime
	slot.endTime = input.endTime
	if input.slotDurations != nil {
		slot.slotDurations = make([]SlotDurationInfo, len(input.slotDurations))
		copy(slot.slotDurations, input.slotDurations)
	} else {
		slot.slotDurations = nil
	}
}

// checkSlotDurations validates the slot timing schedule before it is installed.
func (slot *Slot) checkSlotDurations(slotDurations []SlotDurationInfo) (bool, error) {
	if len(slotDurations) == 0 {
		return false, errors.New("len(slot_durations) == 0")
	}
	firstDuration := slotDurations[0]
	if firstDuration.TransitionSlot != 0 || firstDuration.TransitionTimestamp != 0 {
		return false, errors.New("first_duration.transition_slot != 0 || first_duration.transition_timestamp != 0")
	}
	for i := range slotDurations {
		du := slotDurations[i].SlotDuration
		d1 := slotDurations[i].SlotDelta1
		d2 := slotDurations[i].SlotDelta2
		if du != d1+d2 {
			return false, errors.New("duration != delta1+delta2")
		}
	}
	lastDuration := firstDuration
	for i := 1; i < len(slotDurations); i++ {
		if lastDuration.TransitionTimestamp >= slotDurations[i].TransitionTimestamp {
			return false, errors.New("last_duration.transition_timestamp >= slot_durations[i].transition_timestamp")
		}
		if lastDuration.TransitionSlot >= slotDurations[i].TransitionSlot {
			return false, errors.New("last_duration.transition_slot >= slot_durations[i].transition_slot")
		}
		slotDiff := slotDurations[i].TransitionSlot - lastDuration.TransitionSlot
		timestampDiff := slotDurations[i].TransitionTimestamp - lastDuration.TransitionTimestamp
		if slotDiff*int64(lastDuration.SlotDuration) != timestampDiff {
			return false, errors.New("slot_diff * last_duration.slot_duration != timestamp_diff")
		}
		lastDuration = slotDurations[i]
	}
	return true, nil
}

// RemainingToTime returns the remaining time before a target timestamp.
func RemainingToTime(timepoint int64) int64 {
	delta := timepoint - time.Now().UnixMilli()
	if delta < 0 {
		delta = 0
	}
	return delta
}
