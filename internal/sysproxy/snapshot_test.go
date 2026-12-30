package sysproxy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlanEnableAndRestoreFlClashProxy(t *testing.T) {
	// User originally had FlClash running on 127.0.0.1:7890 with custom bypass & PAC
	flclash := ProxyState{
		ProxyEnable:   1,
		ProxyServer:   "127.0.0.1:7890",
		ProxyOverride: "localhost;127.*;<local>",
		AutoConfigURL: "http://127.0.0.1:7890/pac",
	}

	snap, applied := PlanEnableProxy(flclash, nil, "127.0.0.1:17897", defaultBypassList)
	if applied.ProxyEnable != 1 || applied.ProxyServer != "127.0.0.1:17897" || applied.AutoConfigURL != "" {
		t.Fatalf("unexpected applied proxy state: %+v", applied)
	}
	if snap.PrevProxy != flclash {
		t.Fatalf("expected PrevProxy to preserve FlClash verbatim, got %+v", snap.PrevProxy)
	}

	// Simulate crash + restart while still enabled: re-enabling must NOT overwrite PrevProxy with 127.0.0.1:17897
	snap2, _ := PlanEnableProxy(applied, &snap, "127.0.0.1:17897", defaultBypassList)
	if snap2.PrevProxy != flclash {
		t.Fatalf("re-enable clobbered PrevProxy: %+v", snap2.PrevProxy)
	}

	// Disabling FlowGate restores FlClash 127.0.0.1:7890 + PAC + ProxyOverride verbatim
	ok, restored, nextSnap := PlanDisableProxy(applied, &snap2)
	if !ok || restored != flclash || nextSnap.OwnedProxy {
		t.Fatalf("expected exact restoration of FlClash, got ok=%v restored=%+v", ok, restored)
	}
}

func TestPlanDisableDoesNotClobberExternalChange(t *testing.T) {
	orig := ProxyState{ProxyEnable: 0}
	snap, _ := PlanEnableProxy(orig, nil, "127.0.0.1:17897", defaultBypassList)

	// User switched to v2rayN 127.0.0.1:10809 externally before closing FlowGate
	externalNow := ProxyState{ProxyEnable: 1, ProxyServer: "127.0.0.1:10809"}
	ok, _, _ := PlanDisableProxy(externalNow, &snap)
	if ok {
		t.Fatal("PlanDisableProxy must not overwrite an external proxy that took over")
	}
}

func TestPlanEnvRestoreAndStartupCrashRecovery(t *testing.T) {
	origProxy := ProxyState{ProxyEnable: 1, ProxyServer: "127.0.0.1:7890", ProxyOverride: "<local>"}
	origEnv := EnvState{
		HTTPProxy:  EnvVarState{Existed: true, Value: "http://corp-proxy:8080"},
		HTTPSProxy: EnvVarState{Existed: false},
		NoProxy:    EnvVarState{Existed: true, Value: "internal.corp"},
	}

	snap, appliedProxy := PlanEnableProxy(origProxy, nil, "127.0.0.1:17897", defaultBypassList)
	snap, appliedEnv := PlanEnableEnv(origEnv, &snap, "http://127.0.0.1:17897", defaultNoProxyList)

	// Simulate force-kill & startup with cfgEnabled=false
	rec := PlanStartupRecovery(false, 17897, appliedProxy, appliedEnv, &snap)
	if !rec.RestoreProxy || rec.ProxyTarget != origProxy {
		t.Fatalf("expected crash recovery to restore FlClash proxy, got %+v", rec)
	}
	if !rec.EnvPlan.RestoreHTTP || rec.EnvPlan.HTTP.Value != "http://corp-proxy:8080" || !rec.EnvPlan.HTTP.Existed {
		t.Fatalf("expected HTTP_PROXY restored to corp-proxy, got %+v", rec.EnvPlan.HTTP)
	}
	if !rec.EnvPlan.RestoreHTTPS || rec.EnvPlan.HTTPS.Existed {
		t.Fatalf("expected HTTPS_PROXY deleted (Existed=false), got %+v", rec.EnvPlan.HTTPS)
	}
	if !rec.EnvPlan.RestoreNoPrx || !rec.EnvPlan.NoProxy.Existed || rec.EnvPlan.NoProxy.Value != "internal.corp" {
		t.Fatalf("expected NO_PROXY restored to internal.corp, got %+v", rec.EnvPlan.NoProxy)
	}
	if rec.Notice == "" {
		t.Fatal("expected user-facing recovery notice")
	}
}

func TestPlanDisableProxy_RestoresProxyEnableOriginalValue(t *testing.T) {
	cases := []struct {
		name      string
		original  ProxyState
		wantValue uint32
	}{
		{
			name: "original_ProxyEnable_1_restores_1",
			original: ProxyState{
				ProxyEnable:   1,
				ProxyServer:   "127.0.0.1:7890",
				ProxyOverride: "localhost;127.*;<local>",
				AutoConfigURL: "http://127.0.0.1:7890/pac",
			},
			wantValue: 1,
		},
		{
			name: "original_ProxyEnable_0_empty_restores_0",
			original: ProxyState{
				ProxyEnable:   0,
				ProxyServer:   "",
				ProxyOverride: "",
				AutoConfigURL: "",
			},
			wantValue: 0,
		},
		{
			name: "original_ProxyEnable_0_with_residual_server_restores_0",
			original: ProxyState{
				ProxyEnable:   0,
				ProxyServer:   "127.0.0.1:7890",
				ProxyOverride: "<local>",
				AutoConfigURL: "",
			},
			wantValue: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, applied := PlanEnableProxy(tc.original, nil, "127.0.0.1:17897", defaultBypassList)
			if applied.ProxyEnable != 1 {
				t.Fatalf("expected enabled proxy state to set ProxyEnable=1, got %d", applied.ProxyEnable)
			}

			ok, restored, nextSnap := PlanDisableProxy(applied, &snap)
			if !ok {
				t.Fatal("expected PlanDisableProxy to restore snapshot when FlowGate owns current proxy")
			}
			if restored.ProxyEnable != tc.wantValue {
				t.Fatalf("expected restored ProxyEnable=%d, got %d", tc.wantValue, restored.ProxyEnable)
			}
			if restored != tc.original {
				t.Fatalf("expected exact original ProxyState %+v, got %+v", tc.original, restored)
			}
			if nextSnap.OwnedProxy {
				t.Fatal("expected OwnedProxy to become false after disable")
			}
		})
	}
}

func TestDisableProxyWithIO_SnapshotRoundtripProxyEnable(t *testing.T) {
	cases := []struct {
		name     string
		original ProxyState
	}{
		{
			name: "original_1_restores_1",
			original: ProxyState{
				ProxyEnable:   1,
				ProxyServer:   "127.0.0.1:7890",
				ProxyOverride: "localhost;<local>",
				AutoConfigURL: "http://127.0.0.1:7890/pac",
			},
		},
		{
			name: "original_0_restores_0",
			original: ProxyState{
				ProxyEnable:   0,
				ProxyServer:   "",
				ProxyOverride: "",
				AutoConfigURL: "",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snapPath := filepath.Join(t.TempDir(), "runtime", "sysproxy-snapshot.json")
			regState := tc.original
			readFn := func() (ProxyState, error) { return regState, nil }
			writeFn := func(st ProxyState) error {
				regState = st
				return nil
			}

			if err := enableProxyWithIO(snapPath, 17897, readFn, writeFn); err != nil {
				t.Fatalf("enableProxyWithIO failed: %v", err)
			}
			if regState.ProxyEnable != 1 || regState.ProxyServer != "127.0.0.1:17897" {
				t.Fatalf("expected FlowGate proxy active after enable, got %+v", regState)
			}

			if err := disableProxyWithIO(snapPath, readFn, writeFn); err != nil {
				t.Fatalf("disableProxyWithIO failed: %v", err)
			}
			if regState.ProxyEnable != tc.original.ProxyEnable {
				t.Fatalf("expected ProxyEnable restored to %d, got %d", tc.original.ProxyEnable, regState.ProxyEnable)
			}
			if regState != tc.original {
				t.Fatalf("expected full ProxyState restored to %+v, got %+v", tc.original, regState)
			}
			if _, err := os.Stat(snapPath); !os.IsNotExist(err) {
				t.Fatalf("expected snapshot file removed after clean disable, stat err=%v", err)
			}
		})
	}
}
