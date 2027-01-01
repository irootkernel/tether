package app_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/room"
)

func TestApp(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal App Composition Suite")
}

func shortAppHome() string {
	base, err := os.MkdirTemp(config.ShortTempDir(), "tt-ap-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

var _ = Describe("App composition root", func() {
	It("wires daemon hooks and the UDS room adapter in-memory", func() {
		home := shortAppHome()
		hooks, err := app.BuildDaemonHooks(home, cli.Version)
		Expect(err).NotTo(HaveOccurred())
		Expect(hooks.RegisterUDS).NotTo(BeNil())
		Expect(hooks.RegisterHTTP).NotTo(BeNil())

		udsMux := http.NewServeMux()
		hooks.RegisterUDS(udsMux)

		openRec := httptest.NewRecorder()
		udsMux.ServeHTTP(openRec, httptest.NewRequest(http.MethodPost, "/v1/room/open", strings.NewReader(`{"room":"unit-room","max_rounds":2,"topic":"clean-arch"}`)))
		Expect(openRec.Code).To(Equal(http.StatusOK))

		var env struct {
			OK   bool             `json:"ok"`
			Data room.RoomSummary `json:"data"`
		}
		Expect(json.Unmarshal(openRec.Body.Bytes(), &env)).To(Succeed())
		Expect(env.OK).To(BeTrue())
		Expect(env.Data.Room).To(Equal("unit-room"))
		Expect(env.Data.MaxTurns).To(Equal(4))

		var out, errBuf bytes.Buffer
		code := app.RunWithEnv([]string{"version"}, &out, &errBuf, func(string) string { return "" }, nil)
		Expect(code).To(Equal(0))
		Expect(out.String()).To(ContainSubstring("tether v0.1.1"))
	})
})
