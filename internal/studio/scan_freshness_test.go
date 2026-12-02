package studio

import (
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestScanFreshnessPreservesLastSuccessForUnavailableSources(t *testing.T) {
	previousTime := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	nextTime := previousTime.Add(time.Minute)
	last := previousTime.Format(time.RFC3339Nano)
	previous := sessions.ScanReport{
		LastSuccessfulScan: last,
		Environments: []sessions.Environment{
			{Platform: "windows", State: "scanned", LastSuccessfulScan: last},
			{Platform: "wsl", WSL: "Ubuntu", State: "scanned", LastSuccessfulScan: last},
		},
	}
	current := sessions.ScanReport{
		Environments: []sessions.Environment{
			{Platform: "windows", State: "scanned"},
			{Platform: "wsl", WSL: "Ubuntu", State: "stopped"},
		},
		Roots: []sessions.ScanRoot{{Platform: "windows", State: "missing"}},
	}
	updateScanFreshness(&current, previous, nextTime)
	if current.LastSuccessfulScan != nextTime.Format(time.RFC3339Nano) ||
		current.Environments[0].LastSuccessfulScan != current.LastSuccessfulScan ||
		current.Environments[1].LastSuccessfulScan != last {
		t.Fatalf("optional directories or WSL status changed the wrong timestamp: %+v", current)
	}
	failed := sessions.ScanReport{
		Environments: []sessions.Environment{{Platform: "windows", State: "scanned"}},
		Roots:        []sessions.ScanRoot{{Platform: "windows", State: "missing", Configured: true}},
	}
	updateScanFreshness(&failed, current, nextTime.Add(time.Minute))
	if failed.LastSuccessfulScan != current.LastSuccessfulScan ||
		failed.Environments[0].LastSuccessfulScan != current.Environments[0].LastSuccessfulScan {
		t.Fatalf("failed configured source was marked as current: %+v", failed)
	}
}
