package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"tether/internal/domain"
)

// CommandRunner executes a short-lived external CLI process (`tailscale` or `launchctl`), injectable for tests.
type CommandRunner func(ctx context.Context, bin string, args []string, env []string) ([]byte, []byte, error)

// DefaultCommandRunner runs bin with a 15-second timeout.
func DefaultCommandRunner(ctx context.Context, bin string, args []string, env []string) ([]byte, []byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Env = env
	configureHiddenCmd(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil && runCtx.Err() != nil {
		err = fmt.Errorf("%w (%v)", runCtx.Err(), err)
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

// ValidateFunnelPort verifies port is one of Tailscale Funnel's three supported external HTTPS ports (443, 8443, 10000).
func ValidateFunnelPort(port int) error {
	if port != 443 && port != 8443 && port != 10000 {
		return domain.NewError("INVALID_FUNNEL_PORT", fmt.Sprintf("funnel_port must be 443, 8443, or 10000 (got %d)", port))
	}
	return nil
}

// ExtractListenTCPPort parses the numeric TCP port from a loopback `host:port` string.
func ExtractListenTCPPort(listenAddr string) (int, error) {
	_, portStr, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err != nil {
		return 0, fmt.Errorf("split listen_addr %q: %w", listenAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("listen_addr %q must specify a concrete TCP port 1..65535", listenAddr)
	}
	return port, nil
}

// FormatPublicBaseURL builds the canonical external HTTPS origin URL for a Tailscale MagicDNS node and Funnel port.
func FormatPublicBaseURL(dnsName string, funnelPort int) string {
	host := strings.TrimSuffix(strings.TrimSpace(dnsName), ".")
	if host == "" {
		return ""
	}
	httpsPrefix := "https" + "://"
	if funnelPort == 443 {
		return httpsPrefix + host
	}
	return fmt.Sprintf("%s%s:%d", httpsPrefix, host, funnelPort)
}

// RewritePublicBaseURLPort updates an existing public_base_url (or synthesizes one from dnsFallback) for funnelPort.
func RewritePublicBaseURLPort(existingURL, dnsFallback string, funnelPort int) string {
	trimmed := strings.TrimSpace(existingURL)
	if trimmed != "" {
		if u, err := url.Parse(trimmed); err == nil && u.Hostname() != "" {
			return FormatPublicBaseURL(u.Hostname(), funnelPort)
		}
	}
	if host := strings.TrimSuffix(strings.TrimSpace(dnsFallback), "."); host != "" {
		return FormatPublicBaseURL(host, funnelPort)
	}
	return trimmed
}

// FunnelStatus summarizes local Tailscale MagicDNS identity and active HTTPS Serve/Funnel port mappings.
type FunnelStatus struct {
	Available     bool           `json:"available"`
	DNSName       string         `json:"dns_name,omitempty"`
	PortTargets   map[int]int    `json:"port_targets,omitempty"`
	RawTargets    map[int]string `json:"raw_targets,omitempty"`
	FunnelEnabled map[int]bool   `json:"funnel_enabled,omitempty"`
}

// SuggestAvailableFunnelPort returns preferred if unused (or already owned by listenPort); otherwise picks the first free port in [8443, 10000, 443] (or 0 if all three are occupied by other services).
func SuggestAvailableFunnelPort(preferred, listenPort int, st FunnelStatus) int {
	if ValidateFunnelPort(preferred) != nil {
		preferred = 8443
	}
	if !st.Available {
		return preferred
	}
	if target, used := st.PortTargets[preferred]; !used || (listenPort > 0 && target == listenPort) {
		return preferred
	}
	for _, cand := range []int{8443, 10000, 443} {
		if target, used := st.PortTargets[cand]; !used || (listenPort > 0 && target == listenPort) {
			return cand
		}
	}
	return 0
}

// FunnelSyncReport summarizes an applied Tailscale Funnel port synchronization.
type FunnelSyncReport struct {
	Applied       bool   `json:"applied"`
	DNSName       string `json:"dns_name,omitempty"`
	FunnelPort    int    `json:"funnel_port"`
	ListenPort    int    `json:"listen_port"`
	PublicBaseURL string `json:"public_base_url,omitempty"`
	DisabledPorts []int  `json:"disabled_ports,omitempty"`
}

func tailscaleBin(getenv func(string) string) string {
	if getenv != nil {
		if b := strings.TrimSpace(getenv("TETHER_TAILSCALE_BIN")); b != "" {
			return b
		}
	}
	return "tailscale"
}

func parseProxyLocalPort(proxy string) (int, bool) {
	p := strings.TrimSpace(proxy)
	if p == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
		return n, true
	}
	if strings.Contains(p, "://") {
		if u, err := url.Parse(p); err == nil && u.Port() != "" {
			if n, err := strconv.Atoi(u.Port()); err == nil && n > 0 && n <= 65535 {
				return n, true
			}
		}
	}
	if _, portStr, err := net.SplitHostPort(p); err == nil {
		if n, err := strconv.Atoi(portStr); err == nil && n > 0 && n <= 65535 {
			return n, true
		}
	}
	return 0, false
}

func parseHostKeyExternalPort(hostPortKey string) int {
	key := strings.TrimSpace(hostPortKey)
	if _, portStr, err := net.SplitHostPort(key); err == nil {
		if n, err := strconv.Atoi(portStr); err == nil && n > 0 {
			return n
		}
	}
	return 443
}

// InspectFunnel queries `tailscale status --json` and `tailscale funnel status --json` read-only.
func InspectFunnel(ctx context.Context, getenv func(string) string, runner CommandRunner) (FunnelStatus, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	bin := tailscaleBin(getenv)
	env := ScrubEnv(os.Environ())

	statusOut, stderr, err := runner(ctx, bin, []string{"status", "--json"}, env)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		return FunnelStatus{Available: false}, fmt.Errorf("tailscale status --json failed: %s", msg)
	}

	var tsStatus struct {
		Self struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	_ = json.Unmarshal(statusOut, &tsStatus)
	dns := strings.TrimSuffix(strings.TrimSpace(tsStatus.Self.DNSName), ".")

	out := FunnelStatus{
		Available:     true,
		DNSName:       dns,
		PortTargets:   map[int]int{},
		RawTargets:    map[int]string{},
		FunnelEnabled: map[int]bool{},
	}

	funnelOut, _, fErr := runner(ctx, bin, []string{"funnel", "status", "--json"}, env)
	if fErr != nil || len(bytes.TrimSpace(funnelOut)) == 0 {
		return out, nil
	}

	var serveCfg struct {
		Web map[string]struct {
			Handlers map[string]struct {
				Proxy string `json:"Proxy"`
			} `json:"Handlers"`
		} `json:"Web"`
		AllowFunnel map[string]bool `json:"AllowFunnel"`
	}
	if json.Unmarshal(funnelOut, &serveCfg) != nil {
		return out, nil
	}

	for hostKey, web := range serveCfg.Web {
		extPort := parseHostKeyExternalPort(hostKey)
		var chosenProxy string
		if rootHandler, ok := web.Handlers["/"]; ok && strings.TrimSpace(rootHandler.Proxy) != "" {
			chosenProxy = strings.TrimSpace(rootHandler.Proxy)
		} else {
			for _, h := range web.Handlers {
				if strings.TrimSpace(h.Proxy) != "" {
					chosenProxy = strings.TrimSpace(h.Proxy)
					break
				}
			}
		}
		if chosenProxy == "" {
			continue
		}
		out.RawTargets[extPort] = chosenProxy
		if lp, ok := parseProxyLocalPort(chosenProxy); ok {
			out.PortTargets[extPort] = lp
		}
		if serveCfg.AllowFunnel != nil && serveCfg.AllowFunnel[hostKey] {
			out.FunnelEnabled[extPort] = true
		}
	}
	return out, nil
}

// disableTetherPort disables both Tailscale Funnel (`AllowFunnel`) and the underlying `tailscale serve` `Web` handler for an owned port so no stale Serve proxy remains.
func disableTetherPort(ctx context.Context, bin string, port int, env []string, runner CommandRunner) error {
	httpsFlag := fmt.Sprintf("--https=%d", port)
	_, fStderr, fErr := runner(ctx, bin, []string{"funnel", httpsFlag, "off"}, env)
	_, sStderr, sErr := runner(ctx, bin, []string{"serve", httpsFlag, "off"}, env)
	if fErr != nil && sErr != nil {
		msg := firstNonEmptyStr(string(sStderr), string(fStderr), sErr.Error(), fErr.Error())
		return domain.NewError("FUNNEL_EXEC_FAILED", fmt.Sprintf("tailscale funnel/serve %s off failed: %s", httpsFlag, msg))
	}
	return nil
}

// SyncFunnel validates port collisions (protecting Gul :443 and active Serve rules), disables any prior tether-owned Funnel+Serve port, and activates `tailscale funnel --bg --https=<funnelPort> <listenPort>`.
func SyncFunnel(ctx context.Context, funnelPort, listenPort int, getenv func(string) string, runner CommandRunner) (FunnelSyncReport, error) {
	if err := ValidateFunnelPort(funnelPort); err != nil {
		return FunnelSyncReport{}, err
	}
	if listenPort <= 0 || listenPort > 65535 {
		return FunnelSyncReport{}, domain.NewError("INVALID_LISTEN_PORT", fmt.Sprintf("invalid local TCP port %d for Tailscale Funnel", listenPort))
	}
	if runner == nil {
		runner = DefaultCommandRunner
	}

	st, err := InspectFunnel(ctx, getenv, runner)
	if err != nil {
		return FunnelSyncReport{}, domain.NewError("FUNNEL_UNAVAILABLE", err.Error())
	}

	if existingLocal, occupied := st.PortTargets[funnelPort]; occupied && existingLocal != listenPort {
		kind := "Tailscale Serve"
		if st.FunnelEnabled[funnelPort] {
			kind = "Tailscale Funnel"
		}
		return FunnelSyncReport{}, domain.NewError(
			"FUNNEL_PORT_IN_USE",
			fmt.Sprintf("%s HTTPS port %d is already forwarding to %s (local port %d != tether port %d); choose an unused Funnel port or clear it with `tailscale serve --https=%d off`", kind, funnelPort, st.RawTargets[funnelPort], existingLocal, listenPort, funnelPort),
		)
	}

	bin := tailscaleBin(getenv)
	env := ScrubEnv(os.Environ())

	var priorPorts []int
	for extPort, targetPort := range st.PortTargets {
		if extPort != funnelPort && targetPort == listenPort {
			priorPorts = append(priorPorts, extPort)
		}
	}
	sort.Ints(priorPorts)

	var disabled []int
	for _, oldPort := range priorPorts {
		if err := disableTetherPort(ctx, bin, oldPort, env, runner); err != nil {
			return FunnelSyncReport{}, err
		}
		disabled = append(disabled, oldPort)
	}

	_, stderr, applyErr := runner(ctx, bin, []string{
		"funnel",
		"--bg",
		fmt.Sprintf("--https=%d", funnelPort),
		strconv.Itoa(listenPort),
	}, env)
	if applyErr != nil {
		msg := firstNonEmptyStr(string(stderr), applyErr.Error())
		return FunnelSyncReport{}, domain.NewError("FUNNEL_EXEC_FAILED", fmt.Sprintf("tailscale funnel --bg --https=%d %d failed: %s", funnelPort, listenPort, msg))
	}

	return FunnelSyncReport{
		Applied:       true,
		DNSName:       st.DNSName,
		FunnelPort:    funnelPort,
		ListenPort:    listenPort,
		PublicBaseURL: FormatPublicBaseURL(st.DNSName, funnelPort),
		DisabledPorts: disabled,
	}, nil
}

// DisableFunnel turns off both `tailscale funnel --https=<funnelPort> off` and `tailscale serve --https=<funnelPort> off` strictly when that port forwards to tether's listenPort.
func DisableFunnel(ctx context.Context, funnelPort, listenPort int, getenv func(string) string, runner CommandRunner) (bool, error) {
	if err := ValidateFunnelPort(funnelPort); err != nil {
		return false, err
	}
	if runner == nil {
		runner = DefaultCommandRunner
	}
	st, err := InspectFunnel(ctx, getenv, runner)
	if err != nil {
		return false, domain.NewError("FUNNEL_UNAVAILABLE", err.Error())
	}
	targetPort, occupied := st.PortTargets[funnelPort]
	if !occupied || targetPort != listenPort {
		return false, nil
	}

	bin := tailscaleBin(getenv)
	if err := disableTetherPort(ctx, bin, funnelPort, ScrubEnv(os.Environ()), runner); err != nil {
		return false, err
	}
	return true, nil
}
