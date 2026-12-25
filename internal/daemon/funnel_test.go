package daemon_test

import (
	"context"
	"slices"
	"testing"

	"tether/internal/daemon"
	"tether/internal/domain"
)

func TestFunnelInspectServeVsFunnelSuggestionAndCleanTeardown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	httpPrefix := "http" + "://"
	httpsPrefix := "https" + "://"
	dnsHost := "macbook.example"

	var tailscaleCalls [][]string
	runner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
		tailscaleCalls = append(tailscaleCalls, append([]string{}, args...))
		if len(args) >= 2 && args[0] == "status" && args[1] == "--json" {
			return []byte(`{"Self":{"DNSName":"` + dnsHost + `."}}`), nil, nil
		}
		if len(args) >= 3 && args[0] == "funnel" && args[1] == "status" {
			// Port 443 is a tailnet-only Serve rule (3847, omitted from AllowFunnel), while port 8443 is an active Funnel rule for tether (47502).
			return []byte(`{
				"Web": {
					"` + dnsHost + `:443": {"Handlers": {"/": {"Proxy": "` + httpPrefix + `127.0.0.1:3847"}}},
					"` + dnsHost + `:8443": {"Handlers": {"/": {"Proxy": "` + httpPrefix + `127.0.0.1:47502"}}}
				},
				"AllowFunnel": {
					"` + dnsHost + `:8443": true
				}
			}`), nil, nil
		}
		return []byte(`{}`), nil, nil
	}

	getenv := func(k string) string {
		if k == "TETHER_TAILSCALE_BIN" {
			return "/custom/tailscale"
		}
		return ""
	}

	st, err := daemon.InspectFunnel(ctx, getenv, runner)
	if err != nil || !st.Available || st.DNSName != dnsHost {
		t.Fatalf("InspectFunnel failed: st=%#v err=%v", st, err)
	}
	if st.PortTargets[443] != 3847 || st.PortTargets[8443] != 47502 {
		t.Fatalf("unexpected PortTargets: %#v", st.PortTargets)
	}
	if st.FunnelEnabled[443] || !st.FunnelEnabled[8443] {
		t.Fatalf("expected :443 FunnelEnabled=false (Serve-only) and :8443 FunnelEnabled=true, got %#v", st.FunnelEnabled)
	}

	// SuggestAvailableFunnelPort: when 443 and 8443 are occupied by OTHER services (listenPort=49999), automatically suggests 10000!
	if got := daemon.SuggestAvailableFunnelPort(8443, 49999, st); got != 10000 {
		t.Fatalf("expected SuggestAvailableFunnelPort to pick free port 10000 when 443 & 8443 are foreign, got %d", got)
	}
	// When 8443 is already owned by tether (listenPort=47502), keeps 8443.
	if got := daemon.SuggestAvailableFunnelPort(8443, 47502, st); got != 8443 {
		t.Fatalf("expected SuggestAvailableFunnelPort to keep owned 8443, got %d", got)
	}

	// 1. Attempting to bind Funnel port 443 fails closed with FUNNEL_PORT_IN_USE (protecting Gul / Serve rule!).
	_, err = daemon.SyncFunnel(ctx, 443, 47502, getenv, runner)
	if de, ok := domain.AsError(err); !ok || de.Code != "FUNNEL_PORT_IN_USE" {
		t.Fatalf("expected FUNNEL_PORT_IN_USE on port 443, got %v", err)
	}

	// 2. DisableFunnel on port 443 is a no-op (returns false) because port 443 belongs to 3847, not 47502.
	disabledGul, err := daemon.DisableFunnel(ctx, 443, 47502, getenv, runner)
	if err != nil || disabledGul {
		t.Fatalf("DisableFunnel must never disable foreign Gul port 443: disabled=%v err=%v", disabledGul, err)
	}

	// 3. Switching tether from 8443 -> 10000 turns off BOTH funnel AND serve on 8443 (leaving 443 untouched!) and enables --bg --https=10000 47502.
	tailscaleCalls = nil
	rep, err := daemon.SyncFunnel(ctx, 10000, 47502, getenv, runner)
	if err != nil {
		t.Fatalf("SyncFunnel 10000 failed: %v", err)
	}
	wantOrigin := httpsPrefix + dnsHost + ":10000"
	if !rep.Applied || rep.PublicBaseURL != wantOrigin || !slices.Equal(rep.DisabledPorts, []int{8443}) {
		t.Fatalf("unexpected SyncFunnel report: %#v", rep)
	}
	saw8443FunnelOff := false
	saw8443ServeOff := false
	saw10000On := false
	for _, c := range tailscaleCalls {
		if slices.Equal(c, []string{"funnel", "--https=443", "off"}) || slices.Equal(c, []string{"serve", "--https=443", "off"}) {
			t.Fatalf("must NEVER disable Gul's :443 Funnel/Serve!")
		}
		if slices.Equal(c, []string{"funnel", "--https=8443", "off"}) {
			saw8443FunnelOff = true
		}
		if slices.Equal(c, []string{"serve", "--https=8443", "off"}) {
			saw8443ServeOff = true
		}
		if slices.Equal(c, []string{"funnel", "--bg", "--https=10000", "47502"}) {
			saw10000On = true
		}
	}
	if !saw8443FunnelOff || !saw8443ServeOff || !saw10000On {
		t.Fatalf("expected 8443 funnel off + 8443 serve off + 10000 funnel on calls, got %#v", tailscaleCalls)
	}
}
