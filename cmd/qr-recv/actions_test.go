package main

import (
	"qr-clip/internal/collector"
	"qr-clip/internal/wire"
	"testing"
)

func TestReceivingActionsAllowStopAndCopyBeforeFirstCycle(t *testing.T) {
	c := collector.New()
	c.Offer(wire.Frame{H: &wire.Header{StreamID: 42, TotalChunks: 2}})
	keys := map[string]bool{}
	for _, action := range receivingActions(c) {
		keys[action.Key] = true
	}
	if !keys["stop"] || !keys["copy"] {
		t.Fatalf("missing stop or copy action: %v", keys)
	}
}
