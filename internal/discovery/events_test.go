package discovery

import (
	"testing"
	"time"
)

func TestMergeEventsDeduplicatesByComputedID(t *testing.T) {
	start := time.Date(2026, 6, 22, 20, 0, 0, 0, time.FixedZone("JST", 9*60*60))
	a := Event{Artist: "aiobahn", Title: "Event", Channel: "MOGRA", StartTime: start, Confidence: 0.7}
	b := Event{Artist: "aiobahn", Title: "Event", Channel: "mogra", StartTime: start, Confidence: 0.9}

	merged := MergeEvents([]Event{a}, []Event{b})
	if len(merged) != 1 {
		t.Fatalf("len=%d, want 1", len(merged))
	}
	if merged[0].Confidence != 0.9 {
		t.Fatalf("confidence=%v, want 0.9", merged[0].Confidence)
	}
	if merged[0].Channel != "mogra" {
		t.Fatalf("channel=%q, want mogra", merged[0].Channel)
	}
}
