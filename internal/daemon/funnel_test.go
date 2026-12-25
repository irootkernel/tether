package daemon_test

import (
	"context"
	"slices"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/daemon"
	"tether/internal/domain"
)

var _ = Describe("Managed Tailscale Funnel port collision and teardown logic", func() {
	It("distinguishes Tailscale Serve vs Funnel, protects Gul :443, and clears owned ports on switch", func() {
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
		Expect(err).NotTo(HaveOccurred())
		Expect(st.Available).To(BeTrue())
		Expect(st.DNSName).To(Equal(dnsHost))
		Expect(st.PortTargets[443]).To(Equal(3847))
		Expect(st.PortTargets[8443]).To(Equal(47502))
		Expect(st.FunnelEnabled[443]).To(BeFalse())
		Expect(st.FunnelEnabled[8443]).To(BeTrue())

		Expect(daemon.SuggestAvailableFunnelPort(8443, 49999, st)).To(Equal(10000))
		Expect(daemon.SuggestAvailableFunnelPort(8443, 47502, st)).To(Equal(8443))

		_, err = daemon.SyncFunnel(ctx, 443, 47502, getenv, runner)
		de, ok := domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Code).To(Equal("FUNNEL_PORT_IN_USE"))

		disabledGul, err := daemon.DisableFunnel(ctx, 443, 47502, getenv, runner)
		Expect(err).NotTo(HaveOccurred())
		Expect(disabledGul).To(BeFalse())

		tailscaleCalls = nil
		rep, err := daemon.SyncFunnel(ctx, 10000, 47502, getenv, runner)
		Expect(err).NotTo(HaveOccurred())
		Expect(rep.Applied).To(BeTrue())
		Expect(rep.PublicBaseURL).To(Equal(httpsPrefix + dnsHost + ":10000"))
		Expect(rep.DisabledPorts).To(Equal([]int{8443}))

		saw8443FunnelOff := false
		saw8443ServeOff := false
		saw10000On := false
		for _, c := range tailscaleCalls {
			Expect(slices.Equal(c, []string{"funnel", "--https=443", "off"})).To(BeFalse())
			Expect(slices.Equal(c, []string{"serve", "--https=443", "off"})).To(BeFalse())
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
		Expect(saw8443FunnelOff).To(BeTrue())
		Expect(saw8443ServeOff).To(BeTrue())
		Expect(saw10000On).To(BeTrue())
	})
})
