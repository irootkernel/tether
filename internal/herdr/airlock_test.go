package herdr_test

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/herdr"
)

func startMockAirlockServer(airlockHome string, handler http.HandlerFunc) string {
	GinkgoHelper()
	sockPath := filepath.Join(airlockHome, "run", "airlock.sock")
	Expect(os.MkdirAll(filepath.Dir(sockPath), 0o700)).To(Succeed())
	ln, err := net.Listen("unix", sockPath)
	Expect(err).NotTo(HaveOccurred())
	srv := &http.Server{Handler: handler}
	go func() {
		_ = srv.Serve(ln)
	}()
	DeferCleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return sockPath
}

var _ = Describe("Optional read-only airlock.sock advisory takeover check", func() {
	It("returns TAKEOVER_LOCKED only on HTTP 200 with airlock.envelope/v1 ok==true and data.pane.takeover.locked==true", func() {
		airlockHome := shortTempDir("th-al-")
		var gotPath string
		var mu sync.Mutex

		startMockAirlockServer(airlockHome, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			gotPath = r.RequestURI
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"schema":"airlock.envelope/v1","ok":true,"data":{"pane":{"pane_id":"core:default:t3","takeover":{"locked":true}}},"request_id":"req_0123456789abcdef"}`))
		})

		err := herdr.CheckAirlockTakeoverLock(context.Background(), "default", "t3", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return airlockHome
			}
			return ""
		})
		assertHerdrErr(err, "TAKEOVER_LOCKED")
		mu.Lock()
		Expect(gotPath).To(Equal("/api/v1/panes/" + url.PathEscape("core:default:t3")))
		mu.Unlock()

		// Verify slashes in targetAddr are percent-encoded by url.PathEscape.
		err = herdr.CheckAirlockTakeoverLock(context.Background(), "default", "ns/t3", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return airlockHome
			}
			return ""
		})
		assertHerdrErr(err, "TAKEOVER_LOCKED")
		mu.Lock()
		Expect(gotPath).To(Equal("/api/v1/panes/" + url.PathEscape("core:default:ns/t3")))
		Expect(gotPath).To(ContainSubstring("%2F"))
		mu.Unlock()
	})

	It("passes through on locked=false, ok=false, non-envelope schemas, 404, malformed JSON, ENOENT, and timeout", func() {
		ctx := context.Background()

		// ENOENT pass-through.
		absentHome := shortTempDir("th-an-")
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return absentHome
			}
			return ""
		})).To(Succeed())

		// data.pane.takeover.locked: false.
		unlockedHome := shortTempDir("th-au-")
		startMockAirlockServer(unlockedHome, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"schema":"airlock.envelope/v1","ok":true,"data":{"pane":{"takeover":{"locked":false}}},"request_id":"req_0123456789abcdef"}`))
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return unlockedHome
			}
			return ""
		})).To(Succeed())

		// ok: false envelope must not lock even if data carries locked: true.
		errEnvHome := shortTempDir("th-ae-")
		startMockAirlockServer(errEnvHome, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"schema":"airlock.envelope/v1","ok":false,"data":{"pane":{"takeover":{"locked":true}}},"request_id":"req_0123456789abcdef"}`))
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return errEnvHome
			}
			return ""
		})).To(Succeed())

		// Unknown envelope schema must not lock even if ok==true and data.pane.takeover.locked==true.
		wrongSchemaHome := shortTempDir("th-aw-")
		startMockAirlockServer(wrongSchemaHome, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"schema":"airlock.envelope/v2","ok":true,"data":{"pane":{"takeover":{"locked":true}}},"request_id":"req_0123456789abcdef"}`))
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return wrongSchemaHome
			}
			return ""
		})).To(Succeed())

		// Un-enveloped flat JSON must not trigger TAKEOVER_LOCKED.
		flatHome := shortTempDir("th-af-")
		startMockAirlockServer(flatHome, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"takeover":{"locked":true}}`))
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return flatHome
			}
			return ""
		})).To(Succeed())

		// HTTP 404.
		notFoundHome := shortTempDir("th-a4-")
		startMockAirlockServer(notFoundHome, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return notFoundHome
			}
			return ""
		})).To(Succeed())

		// Malformed JSON.
		badJSONHome := shortTempDir("th-aj-")
		startMockAirlockServer(badJSONHome, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{not-json`))
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return badJSONHome
			}
			return ""
		})).To(Succeed())

		// Slow handler exceeding 200ms timeout (released on cleanup via channel, zero time.Sleep).
		release := make(chan struct{})
		DeferCleanup(func() { close(release) })
		slowHome := shortTempDir("th-as-")
		startMockAirlockServer(slowHome, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"schema":"airlock.envelope/v1","ok":true,"data":{"pane":{"takeover":{"locked":true}}},"request_id":"req_0123456789abcdef"}`))
		})
		Expect(herdr.CheckAirlockTakeoverLock(ctx, "default", "t1", func(k string) string {
			if k == "AIRLOCK_HOME" {
				return slowHome
			}
			return ""
		})).To(Succeed())
	})
})
