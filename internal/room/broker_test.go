package room_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/room"
)

func TestRoom(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal Room Broker Suite")
}

type fakeTimerController struct {
	mu     sync.Mutex
	timers []chan time.Time
	added  chan struct{}
}

func newFakeTimerController() *fakeTimerController {
	return &fakeTimerController{
		added: make(chan struct{}, 32),
	}
}

func (f *fakeTimerController) waitTimer(_ time.Duration) (<-chan time.Time, func()) {
	ch := make(chan time.Time, 1)
	f.mu.Lock()
	f.timers = append(f.timers, ch)
	f.mu.Unlock()
	select {
	case f.added <- struct{}{}:
	default:
	}
	return ch, func() {}
}

func (f *fakeTimerController) fireNext() {
	<-f.added
	f.mu.Lock()
	ch := f.timers[0]
	f.timers = f.timers[1:]
	f.mu.Unlock()
	ch <- time.Now()
}

func assertRoomErr(err error, want string) map[string]any {
	GinkgoHelper()
	Expect(err).To(HaveOccurred())
	de, ok := domain.AsError(err)
	Expect(ok).To(BeTrue(), "expected *domain.Error %q, got %v", want, err)
	Expect(de.Code).To(Equal(want))
	return de.Details
}

var _ = Describe("Rendezvous room broker state machine and persistence", func() {
	It("handles ping-pong turns, max_rounds auto-conclusion, idempotent retries, and zero-sleep heartbeats", func() {
		ctx := context.Background()

		timers := newFakeTimerController()
		now := time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC)
		broker := room.NewBroker("", func() time.Time { return now }, timers.waitTimer)

		type turnOut struct {
			res room.PollResponse
			err error
		}
		p1Ch := make(chan turnOut, 1)
		go func() {
			defer GinkgoRecover()
			res, err := broker.Turn(ctx, room.TurnRequest{
				Room:      "arch-debate",
				Handle:    "gemini-proposer",
				Body:      "Proposal round 1",
				AfterSeq:  0,
				MaxRounds: 2,
				Topic:     "UDS vs TCP",
			})
			p1Ch <- turnOut{res, err}
		}()

		timers.fireNext()
		p1 := <-p1Ch
		Expect(p1.err).NotTo(HaveOccurred())
		Expect(p1.res.Status).To(Equal("peer_thinking"))
		Expect(p1.res.CurrentSeq).To(Equal(1))
		Expect(p1.res.State).To(Equal(room.StateWaitingForPeer))

		_, err := broker.Turn(ctx, room.TurnRequest{
			Room:     "arch-debate",
			Handle:   "gemini-proposer",
			Body:     "Unfair double turn",
			AfterSeq: 1,
		})
		_ = assertRoomErr(err, "ROOM_WAIT_FOR_PEER")

		zero := 0
		retryRes, err := broker.Turn(ctx, room.TurnRequest{
			Room:     "arch-debate",
			Handle:   "gemini-proposer",
			Body:     "Proposal round 1",
			AfterSeq: 0,
			WaitSec:  &zero,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(retryRes.Duplicate).To(BeTrue())
		Expect(retryRes.CurrentSeq).To(Equal(1))

		_, err = broker.Turn(ctx, room.TurnRequest{
			Room:     "arch-debate",
			Handle:   "claude-host",
			Body:     "Different opening",
			AfterSeq: 0,
			WaitSec:  &zero,
		})
		conflictDetails := assertRoomErr(err, "ROOM_SEQ_CONFLICT")
		Expect(conflictDetails["current_seq"]).To(Equal(1))

		wait1Ch := make(chan turnOut, 1)
		go func() {
			defer GinkgoRecover()
			res, err := broker.Wait(ctx, room.WaitRequest{Room: "arch-debate", AfterSeq: 1})
			wait1Ch <- turnOut{res, err}
		}()
		<-timers.added

		c1Ch := make(chan turnOut, 1)
		go func() {
			defer GinkgoRecover()
			res, err := broker.Turn(ctx, room.TurnRequest{
				Room:     "arch-debate",
				Handle:   "claude-host",
				Body:     "Critique round 1",
				AfterSeq: 1,
			})
			c1Ch <- turnOut{res, err}
		}()

		w1 := <-wait1Ch
		Expect(w1.err).NotTo(HaveOccurred())
		Expect(w1.res.Status).To(Equal("turn_received"))
		Expect(w1.res.CurrentSeq).To(Equal(2))
		Expect(w1.res.NewEntries).To(HaveLen(1))
		<-timers.added

		p2Ch := make(chan turnOut, 1)
		go func() {
			defer GinkgoRecover()
			res, err := broker.Turn(ctx, room.TurnRequest{
				Room:     "arch-debate",
				Handle:   "gemini-proposer",
				Body:     "Rebuttal round 2",
				AfterSeq: 2,
			})
			p2Ch <- turnOut{res, err}
		}()

		c1 := <-c1Ch
		Expect(c1.err).NotTo(HaveOccurred())
		Expect(c1.res.Status).To(Equal("turn_received"))
		Expect(c1.res.CurrentSeq).To(Equal(3))
		<-timers.added

		c2Res, err := broker.Turn(ctx, room.TurnRequest{
			Room:     "arch-debate",
			Handle:   "claude-host",
			Body:     "Final synthesis round 2",
			AfterSeq: 3,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(c2Res.Status).To(Equal("concluded"))
		Expect(c2Res.State).To(Equal(room.StateConcluded))
		Expect(c2Res.Transcript).To(HaveLen(4))

		p2 := <-p2Ch
		Expect(p2.err).NotTo(HaveOccurred())
		Expect(p2.res.Status).To(Equal("concluded"))
		Expect(p2.res.Transcript).To(HaveLen(4))

		lonelyTimers := newFakeTimerController()
		lonelyBroker := room.NewBroker("", func() time.Time { return now }, lonelyTimers.waitTimer)
		_, err = lonelyBroker.Open(room.OpenRequest{Room: "lonely-room"})
		Expect(err).NotTo(HaveOccurred())
		for attempt := 1; attempt <= 6; attempt++ {
			wCh := make(chan turnOut, 1)
			go func() {
				defer GinkgoRecover()
				res, err := lonelyBroker.Wait(ctx, room.WaitRequest{Room: "lonely-room", AfterSeq: 0})
				wCh <- turnOut{res, err}
			}()
			lonelyTimers.fireNext()
			out := <-wCh
			Expect(out.err).NotTo(HaveOccurred())
			wantStatus := "peer_thinking"
			if attempt == 6 {
				wantStatus = "peer_timeout"
			}
			Expect(out.res.Status).To(Equal(wantStatus))
		}
	})

	It("adopts the opening turn max_rounds over an early pre-turn wait placeholder", func() {
		ctx := context.Background()

		timers := newFakeTimerController()
		broker := room.NewBroker("", nil, timers.waitTimer)

		waitCh := make(chan room.PollResponse, 1)
		go func() {
			defer GinkgoRecover()
			res, err := broker.Wait(ctx, room.WaitRequest{Room: "early-wait", AfterSeq: 0})
			Expect(err).NotTo(HaveOccurred())
			waitCh <- res
		}()
		<-timers.added

		zero := 0
		t1, err := broker.Turn(ctx, room.TurnRequest{
			Room:      "early-wait",
			Handle:    "gemini",
			Body:      "opening",
			AfterSeq:  0,
			MaxRounds: 1,
			WaitSec:   &zero,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(t1.MaxRounds).To(Equal(1))
		Expect(t1.MaxTurns).To(Equal(2))
		w1 := <-waitCh
		Expect(w1.CurrentSeq).To(Equal(1))
		Expect(w1.MaxTurns).To(Equal(2))
	})

	It("evicts concluded rooms FIFO while preserving live rooms and 0600 JSONL logs", func() {
		ctx := context.Background()

		base, err := os.MkdirTemp(config.ShortTempDir(), "tt-rm-*")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = os.RemoveAll(base) })
		home := filepath.Join(base, "th")
		broker := room.NewBroker(home, nil, nil)
		broker.SetMaxConcludedRooms(2)

		_, err = broker.Open(room.OpenRequest{Room: "active-keep"})
		Expect(err).NotTo(HaveOccurred())

		zero := 0
		for _, slug := range []string{"done-1", "done-2", "done-3"} {
			res, err := broker.Turn(ctx, room.TurnRequest{
				Room:     slug,
				Handle:   "gemini",
				Body:     "concluding message for " + slug,
				AfterSeq: 0,
				WaitSec:  &zero,
				Conclude: true,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(res.State).To(Equal(room.StateConcluded))
		}

		retained := broker.List()
		var names []string
		for _, r := range retained {
			names = append(names, r.Room)
		}
		Expect(strings.Join(names, ",")).To(Equal("active-keep,done-2,done-3"))

		done1Log := filepath.Join(config.RoomsLogDir(home), "done-1.jsonl")
		fi, err := os.Lstat(done1Log)
		Expect(err).NotTo(HaveOccurred())
		if runtime.GOOS != "windows" {
			Expect(fi.Mode().Perm()).To(Equal(os.FileMode(0o600)))
		} else {
			Expect(config.VerifySecretFileReadOnly(done1Log)).To(Succeed())
		}
		raw, err := os.ReadFile(done1Log)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring("concluding message for done-1"))
	})
})
