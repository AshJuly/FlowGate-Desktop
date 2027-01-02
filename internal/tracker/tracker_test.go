package tracker

import (
	"testing"
	"time"
)

func TestTracker_SessionHitCountsPersistAfterCloseAndDetectZeroHits(t *testing.T) {
	tr := New()

	for i := 0; i < 3; i++ {
		h := tr.Track(ConnRecord{
			AppID:      "chrome",
			AppName:    "Google Chrome",
			Process:    "Chrome.exe",
			TargetHost: "github.com",
			TargetPort: "443",
			Action:     "proxy",
		}, nil)
		h.AddDown(1024)
		h.Close()
	}

	// Simulate closed connection older than 45s recent-connection cutoff
	tr.mu.Lock()
	for _, e := range tr.recent {
		e.closedAt = time.Now().Add(-2 * time.Minute)
	}
	tr.mu.Unlock()

	snap := tr.Snapshot()
	if len(snap.RecentConns) != 0 {
		t.Fatalf("expected recentConns pruned after 45s, got %d", len(snap.RecentConns))
	}
	if snap.AppHits["chrome"].HitCount != 3 || snap.AppHits["chrome"].LastHitAt == 0 {
		t.Fatalf("expected session AppHits[chrome]=3 to persist after recent pruning, got %+v", snap.AppHits["chrome"])
	}
	if snap.ProcHits["chrome.exe"].HitCount != 3 {
		t.Fatalf("expected lowercase ProcHits[chrome.exe]=3, got %+v", snap.ProcHits["chrome.exe"])
	}
	if snap.ProcHits["muse.chromehost.exe"].HitCount != 0 {
		t.Fatalf("expected unlisted/unhit process to report 0 hits, got %+v", snap.ProcHits["muse.chromehost.exe"])
	}
}
