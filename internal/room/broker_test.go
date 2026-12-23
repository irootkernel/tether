package room_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"tether/internal/mcp"
	"tether/internal/room"
)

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

func (f *fakeTimerController) fireNext(t *testing.T) {
	t.Helper()
	<-f.added
	f.mu.Lock()
	ch := f.timers[0]
	f.timers = f.timers[1:]
	f.mu.Unlock()
	ch <- time.Now()
}

func assertRoomErr(t *testing.T, err error, want string) map[string]any {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ToolError %q, got nil", want)
	}
	var te *mcp.ToolError
	if !errors.As(err, &te) || te.Code != want {
		t.Fatalf("expected ToolError %q, got %v", want, err)
	}
	return te.Details
}

func TestPingPongMaxRoundsIdempotentRetryAndZeroSleepHeartbeats(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	timers := newFakeTimerController()
	now := time.Date(2026, 12, 24, 5, 0, 0, 0, time.UTC)
	broker := room.NewBroker("", func() time.Time { return now }, timers.waitTimer)

	// 1. Proposer posts seq=1 (max_rounds=2 -> max_turns=4) and blocks; fake timer fires -> returns "peer_thinking" instantaneously!
	type turnOut struct {
		res room.PollResponse
		err error
	}
	p1Ch := make(chan turnOut, 1)
	go func() {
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

	timers.fireNext(t)
	p1 := <-p1Ch
	if p1.err != nil || p1.res.Status != "peer_thinking" || p1.res.CurrentSeq != 1 || p1.res.State != room.StateWaitingForPeer {
		t.Fatalf("expected peer_thinking at seq=1, got %#v (err=%v)", p1.res, p1.err)
	}

	// 2. Consecutive self-turn without allow_self_followup is rejected with ROOM_WAIT_FOR_PEER.
	_, err := broker.Turn(ctx, room.TurnRequest{
		Room:     "arch-debate",
		Handle:   "gemini-proposer",
		Body:     "Unfair double turn",
		AfterSeq: 1,
	})
	_ = assertRoomErr(t, err, "ROOM_WAIT_FOR_PEER")

	// 3. Idempotent retry of seq=1 (after_seq=0, same handle + exact SHA-256 body) does NOT duplicate seq=1!
	zero := 0
	retryRes, err := broker.Turn(ctx, room.TurnRequest{
		Room:     "arch-debate",
		Handle:   "gemini-proposer",
		Body:     "Proposal round 1",
		AfterSeq: 0,
		WaitSec:  &zero,
	})
	if err != nil || !retryRes.Duplicate || retryRes.CurrentSeq != 1 {
		t.Fatalf("expected idempotent duplicate=true at seq=1, got %#v (err=%v)", retryRes, err)
	}

	// Stale after_seq=0 with DIFFERENT body returns ROOM_SEQ_CONFLICT + unseen entries so caller catches up!
	_, err = broker.Turn(ctx, room.TurnRequest{
		Room:     "arch-debate",
		Handle:   "claude-host",
		Body:     "Different opening",
		AfterSeq: 0,
		WaitSec:  &zero,
	})
	conflictDetails := assertRoomErr(t, err, "ROOM_SEQ_CONFLICT")
	if conflictDetails["current_seq"] != 1 {
		t.Fatalf("expected current_seq=1 in ROOM_SEQ_CONFLICT details: %#v", conflictDetails)
	}

	// 4. Proposer waits via room_wait(after_seq=1), Critic posts seq=2 -> wakes Proposer immediately with "turn_received", while Critic blocks awaiting seq=3!
	wait1Ch := make(chan turnOut, 1)
	go func() {
		res, err := broker.Wait(ctx, room.WaitRequest{Room: "arch-debate", AfterSeq: 1})
		wait1Ch <- turnOut{res, err}
	}()
	// Ensure wait1 registered its timer before critic posts seq=2.
	<-timers.added

	c1Ch := make(chan turnOut, 1)
	go func() {
		res, err := broker.Turn(ctx, room.TurnRequest{
			Room:     "arch-debate",
			Handle:   "claude-host",
			Body:     "Critique round 1",
			AfterSeq: 1,
		})
		c1Ch <- turnOut{res, err}
	}()

	w1 := <-wait1Ch
	if w1.err != nil || w1.res.Status != "turn_received" || w1.res.CurrentSeq != 2 || len(w1.res.NewEntries) != 1 {
		t.Fatalf("expected Proposer to wake with seq=2 turn_received, got %#v (err=%v)", w1.res, w1.err)
	}
	// Drain Critic's pending timer registration slot, then Proposer posts seq=3 waking Critic!
	<-timers.added

	p2Ch := make(chan turnOut, 1)
	go func() {
		res, err := broker.Turn(ctx, room.TurnRequest{
			Room:     "arch-debate",
			Handle:   "gemini-proposer",
			Body:     "Rebuttal round 2",
			AfterSeq: 2,
		})
		p2Ch <- turnOut{res, err}
	}()

	c1 := <-c1Ch
	if c1.err != nil || c1.res.Status != "turn_received" || c1.res.CurrentSeq != 3 {
		t.Fatalf("expected Critic to wake with seq=3 turn_received, got %#v (err=%v)", c1.res, c1.err)
	}
	<-timers.added

	// 5. Critic posts seq=4 (`max_rounds = 2` -> `max_turns = 4`) -> room auto-concludes and wakes Proposer with "concluded"!
	c2Res, err := broker.Turn(ctx, room.TurnRequest{
		Room:     "arch-debate",
		Handle:   "claude-host",
		Body:     "Final synthesis round 2",
		AfterSeq: 3,
	})
	if err != nil || c2Res.Status != "concluded" || c2Res.State != room.StateConcluded || len(c2Res.Transcript) != 4 {
		t.Fatalf("expected max_rounds=2 auto-conclusion at seq=4, got %#v (err=%v)", c2Res, err)
	}
	p2 := <-p2Ch
	if p2.err != nil || p2.res.Status != "concluded" || len(p2.res.Transcript) != 4 {
		t.Fatalf("expected Proposer woken with concluded transcript, got %#v (err=%v)", p2.res, p2.err)
	}

	// 6. Verify 6 consecutive empty room_wait polls transition from "peer_thinking" to "peer_timeout".
	lonelyTimers := newFakeTimerController()
	lonelyBroker := room.NewBroker("", func() time.Time { return now }, lonelyTimers.waitTimer)
	if _, err := lonelyBroker.Open(room.OpenRequest{Room: "lonely-room"}); err != nil {
		t.Fatalf("Open lonely-room: %v", err)
	}
	for attempt := 1; attempt <= 6; attempt++ {
		wCh := make(chan turnOut, 1)
		go func() {
			res, err := lonelyBroker.Wait(ctx, room.WaitRequest{Room: "lonely-room", AfterSeq: 0})
			wCh <- turnOut{res, err}
		}()
		lonelyTimers.fireNext(t)
		out := <-wCh
		if out.err != nil {
			t.Fatalf("wait attempt %d failed: %v", attempt, out.err)
		}
		wantStatus := "peer_thinking"
		if attempt == 6 {
			wantStatus = "peer_timeout"
		}
		if out.res.Status != wantStatus {
			t.Fatalf("attempt %d: got status %q, want %q", attempt, out.res.Status, wantStatus)
		}
	}
}

func TestPreTurnWaitPlaceholderAdoptsOpeningTurnMaxRounds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	timers := newFakeTimerController()
	broker := room.NewBroker("", nil, timers.waitTimer)

	waitCh := make(chan room.PollResponse, 1)
	go func() {
		res, err := broker.Wait(ctx, room.WaitRequest{Room: "early-wait", AfterSeq: 0})
		if err != nil {
			t.Errorf("early Wait failed: %v", err)
			return
		}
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
	if err != nil || t1.MaxRounds != 1 || t1.MaxTurns != 2 {
		t.Fatalf("expected opening turn max_rounds=1 (max_turns=2) applied over early wait placeholder, got %#v (err=%v)", t1, err)
	}
	w1 := <-waitCh
	if w1.CurrentSeq != 1 || w1.MaxTurns != 2 {
		t.Fatalf("unexpected woken wait response: %#v", w1)
	}
}
