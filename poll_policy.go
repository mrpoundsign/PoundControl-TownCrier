package main

const (
	pollIntervalActiveMs  uint32 = 1000
	pollIntervalIdleMs    uint32 = 5000
	actionsPollEveryTicks uint64 = 10
)

var pollOfflineBackoffsMs = []uint32{2000, 5000, 10000, 15000}

func nextPollIntervalMs(online bool, offlineFailures, slotCount int) uint32 {
	if !online {
		if offlineFailures <= 0 {
			return pollOfflineBackoffsMs[0]
		}
		idx := offlineFailures - 1
		if idx >= len(pollOfflineBackoffsMs) {
			idx = len(pollOfflineBackoffsMs) - 1
		}
		return pollOfflineBackoffsMs[idx]
	}
	if slotCount <= 0 {
		return pollIntervalIdleMs
	}
	return pollIntervalActiveMs
}

func shouldPollActions(online, hasDynamicSlots bool, onlineTick uint64, catalogSynced bool) bool {
	if !online {
		return false
	}
	if !catalogSynced || hasDynamicSlots {
		return true
	}
	return onlineTick%actionsPollEveryTicks == 0
}
