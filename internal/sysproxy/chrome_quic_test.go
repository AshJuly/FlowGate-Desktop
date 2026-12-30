package sysproxy

import "testing"

type memChromeReg struct {
	hklmExists bool
	hklmVal    uint32
	hkcuExists bool
	hkcuVal    uint32
	delCalls   int
	writeCalls int
}

func (m *memChromeReg) io() chromeQuicRegIO {
	return chromeQuicRegIO{
		readHKLM: func() (uint32, bool) { return m.hklmVal, m.hklmExists },
		readHKCU: func() (uint32, bool) { return m.hkcuVal, m.hkcuExists },
		writeHKCU: func(val uint32) error {
			m.writeCalls++
			m.hkcuExists = true
			m.hkcuVal = val
			return nil
		},
		delHKCU: func() error {
			m.delCalls++
			m.hkcuExists = false
			m.hkcuVal = 0
			return nil
		},
	}
}

func TestChromeQUIC_SnapshotOwnershipAndExactRestore(t *testing.T) {
	// Case 1: Pre-existing user/admin HKCU=0 WITHOUT FlowGate snapshot -> ManagedByUs=false & restore MUST NOT delete!
	dir1 := t.TempDir()
	reg1 := &memChromeReg{hkcuExists: true, hkcuVal: 0}
	st1 := computeChromeQUICStatus(dir1, true, reg1.io())
	if !st1.PolicyDisabled || st1.ManagedByUs {
		t.Fatalf("pre-existing HKCU=0 without snapshot must have PolicyDisabled=true, ManagedByUs=false; got %+v", st1)
	}
	if restored, err := restoreChromeQUICWithIO(dir1, reg1.io()); err != nil || restored || !reg1.hkcuExists || reg1.delCalls != 0 {
		t.Fatalf("restore must NEVER delete non-FlowGate HKCU=0, got restored=%v err=%v exists=%v del=%d", restored, err, reg1.hkcuExists, reg1.delCalls)
	}

	// Case 2: Pre-existing HKCU=1 -> enable writes 0 + snapshot -> restore MUST write back 1 (NOT delete!)
	dir2 := t.TempDir()
	reg2 := &memChromeReg{hkcuExists: true, hkcuVal: 1}
	if err := enableChromeQUICDisableWithIO(dir2, reg2.io()); err != nil {
		t.Fatal(err)
	}
	if !reg2.hkcuExists || reg2.hkcuVal != 0 {
		t.Fatalf("expected HKCU=0 after enable, got exists=%v val=%d", reg2.hkcuExists, reg2.hkcuVal)
	}
	st2 := computeChromeQUICStatus(dir2, true, reg2.io())
	if !st2.PolicyDisabled || !st2.ManagedByUs {
		t.Fatalf("expected PolicyDisabled=true and ManagedByUs=true after FlowGate enable, got %+v", st2)
	}
	restored, err := restoreChromeQUICWithIO(dir2, reg2.io())
	if err != nil || !restored || !reg2.hkcuExists || reg2.hkcuVal != 1 || reg2.delCalls != 0 {
		t.Fatalf("expected restore to write back original HKCU=1 without deleting, got restored=%v err=%v exists=%v val=%d del=%d",
			restored, err, reg2.hkcuExists, reg2.hkcuVal, reg2.delCalls)
	}

	// Case 3: No prior HKCU value -> enable writes 0 -> restore deletes QuicAllowed cleanly
	dir3 := t.TempDir()
	reg3 := &memChromeReg{}
	if err := enableChromeQUICDisableWithIO(dir3, reg3.io()); err != nil {
		t.Fatal(err)
	}
	restored3, err := restoreChromeQUICWithIO(dir3, reg3.io())
	if err != nil || !restored3 || reg3.hkcuExists || reg3.delCalls != 1 {
		t.Fatalf("expected restore to delete newly created QuicAllowed, got restored=%v err=%v exists=%v del=%d",
			restored3, err, reg3.hkcuExists, reg3.delCalls)
	}

	// Case 4: User externally changes HKCU from 0 to 1 -> restore leaves 1 untouched and cleans snapshot
	dir4 := t.TempDir()
	reg4 := &memChromeReg{}
	if err := enableChromeQUICDisableWithIO(dir4, reg4.io()); err != nil {
		t.Fatal(err)
	}
	reg4.hkcuVal = 1
	restored4, err := restoreChromeQUICWithIO(dir4, reg4.io())
	if err != nil || restored4 || !reg4.hkcuExists || reg4.hkcuVal != 1 {
		t.Fatalf("external override to 1 must not be clobbered, got restored=%v err=%v exists=%v val=%d",
			restored4, err, reg4.hkcuExists, reg4.hkcuVal)
	}
}

func TestChromeQUIC_HKLM1OverridesHKCU0(t *testing.T) {
	// P2-10: HKLM QuicAllowed=1 ALWAYS overrides HKCU QuicAllowed=0 in Chrome on Windows!
	dir := t.TempDir()
	reg := &memChromeReg{hklmExists: true, hklmVal: 1, hkcuExists: true, hkcuVal: 0}
	st := computeChromeQUICStatus(dir, true, reg.io())
	if st.PolicyDisabled {
		t.Fatalf("HKLM=1 with HKCU=0 MUST report PolicyDisabled=false, got %+v", st)
	}
	if st.PolicyScope != "hklm" {
		t.Fatalf("expected PolicyScope=hklm, got %q", st.PolicyScope)
	}
}
