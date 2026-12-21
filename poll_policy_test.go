package main

import "testing"

func TestNextPollIntervalMs(t *testing.T) {
	cases := []struct {
		name            string
		online          bool
		offlineFailures int
		slotCount       int
		want            uint32
	}{
		{name: "offline initial", online: false, offlineFailures: 0, slotCount: 1, want: 2000},
		{name: "offline failure 1", online: false, offlineFailures: 1, slotCount: 1, want: 2000},
		{name: "offline failure 2", online: false, offlineFailures: 2, slotCount: 1, want: 5000},
		{name: "offline failure 3", online: false, offlineFailures: 3, slotCount: 1, want: 10000},
		{name: "offline failure 4", online: false, offlineFailures: 4, slotCount: 1, want: 15000},
		{name: "offline failure capped", online: false, offlineFailures: 25, slotCount: 0, want: 15000},
		{name: "online active", online: true, offlineFailures: 0, slotCount: 1, want: pollIntervalActiveMs},
		{name: "online idle no slots", online: true, offlineFailures: 0, slotCount: 0, want: pollIntervalIdleMs},
	}

	for _, tc := range cases {
		if got := nextPollIntervalMs(tc.online, tc.offlineFailures, tc.slotCount); got != tc.want {
			t.Errorf("%s: nextPollIntervalMs(%v, %d, %d) = %d, want %d", tc.name, tc.online, tc.offlineFailures, tc.slotCount, got, tc.want)
		}
	}
}

func TestShouldPollActions(t *testing.T) {
	if shouldPollActions(false, true, 0, false) {
		t.Error("expected false when offline")
	}
	if !shouldPollActions(true, false, 1, false) {
		t.Error("expected true before initial catalog sync")
	}
	if !shouldPollActions(true, true, 3, true) {
		t.Error("expected true every tick when dynamic slots are mounted")
	}
	if shouldPollActions(true, false, 1, true) {
		t.Error("expected false on non-boundary tick without dynamic slots")
	}
	if !shouldPollActions(true, false, actionsPollEveryTicks, true) {
		t.Error("expected true on boundary tick without dynamic slots")
	}
}
