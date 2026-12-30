//go:build windows

package proc

import (
	"strings"
	"testing"
)

func TestComputeInstallGroup_MuseAndStandardDirs(t *testing.T) {
	k1, l1 := ComputeInstallGroup(`C:\Program Files\WindowsApps\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\Muse.Root.exe`)
	k2, l2 := ComputeInstallGroup(`C:\Program Files\WindowsApps\Facebook.Muse_7.19.0.0_x64__8xx8rvfyw5nnt\Muse.ChromeHost.exe`)
	if k1 == "" || k1 != k2 {
		t.Fatalf("expected Muse.Root and Muse.ChromeHost to share groupKey, got %q vs %q", k1, k2)
	}
	if l1 != "Facebook.Muse" || l2 != "Facebook.Muse" {
		t.Fatalf("expected friendly group label Facebook.Muse, got %q / %q", l1, l2)
	}
}

func TestListRunningAppsAndRealIcons(t *testing.T) {
	r := NewResolver(t.TempDir())
	apps := r.ListRunningApps(false)
	if len(apps) == 0 {
		t.Fatal("expected non-empty running apps list on Windows")
	}

	withIcons := 0
	museCount := 0
	for _, a := range apps {
		if strings.HasPrefix(a.IconDataURL, "data:image/png;base64,") {
			withIcons++
		}
		if strings.HasPrefix(strings.ToLower(a.Name), "muse.") {
			museCount++
			t.Logf("Muse process detected: name=%s group=%s parent=%s iconLen=%d path=%s",
				a.Name, a.GroupLabel, a.ParentName, len(a.IconDataURL), a.ExePath)
		}
	}
	t.Logf("Total user apps=%d, apps with extracted PNG icons=%d, muse processes=%d", len(apps), withIcons, museCount)
	if withIcons == 0 {
		t.Fatal("expected real PNG icons extracted from running Windows processes")
	}

	// Verify includeSystem toggle reveals msedgewebview2 or system processes
	allApps := r.ListRunningApps(true)
	if len(allApps) <= len(apps) {
		t.Fatalf("expected includeSystem=true (%d) to return more processes than filtered (%d)", len(allApps), len(apps))
	}
}

func TestBoundaryAncestorTruncation(t *testing.T) {
	if !IsBoundaryAncestor("explorer.exe") || !IsBoundaryAncestor("Explorer.EXE") || !IsBoundaryAncestor("svchost.exe") {
		t.Fatal("expected explorer.exe and svchost.exe to be boundary ancestors")
	}
	if IsBoundaryAncestor("Antigravity.exe") {
		t.Fatal("Antigravity.exe must not be a boundary ancestor")
	}
}
