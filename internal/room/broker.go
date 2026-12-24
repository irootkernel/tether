package room

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"tether/internal/domain"
)

type roomInstance struct {
	slug         string
	explicitOpen bool
	topic        string
	state        string
	maxRounds    int
	maxTurns     int
	entries      []TurnEntry
	participants map[string]struct{}
	emptyPolls   int
	createdAt    string
	notifyCh     chan struct{}
}

func (ri *roomInstance) currentSeq() int {
	return len(ri.entries)
}

func (ri *roomInstance) remainingTurns() int {
	if ri.state == StateConcluded {
		return 0
	}
	rem := ri.maxTurns - len(ri.entries)
	if rem < 0 {
		return 0
	}
	return rem
}

func (ri *roomInstance) entriesAfter(afterSeq int) []TurnEntry {
	if afterSeq < 0 {
		afterSeq = 0
	}
	if afterSeq >= len(ri.entries) {
		return []TurnEntry{}
	}
	out := make([]TurnEntry, len(ri.entries)-afterSeq)
	copy(out, ri.entries[afterSeq:])
	return out
}

func (ri *roomInstance) fullTranscript() []TurnEntry {
	out := make([]TurnEntry, len(ri.entries))
	copy(out, ri.entries)
	return out
}

func (ri *roomInstance) summary() RoomSummary {
	parts := make([]string, 0, len(ri.participants))
	for h := range ri.participants {
		parts = append(parts, h)
	}
	sort.Strings(parts)
	return RoomSummary{
		Room:           ri.slug,
		Topic:          ri.topic,
		State:          ri.state,
		CurrentSeq:     len(ri.entries),
		MaxRounds:      ri.maxRounds,
		MaxTurns:       ri.maxTurns,
		RemainingTurns: ri.remainingTurns(),
		Participants:   parts,
		CreatedAt:      ri.createdAt,
	}
}

func (ri *roomInstance) broadcastLocked() {
	close(ri.notifyCh)
	ri.notifyCh = make(chan struct{})
}

// Broker coordinates multi-session Rendezvous rooms with zero transport coupling, out-of-lock persistence, and bounded concluded-room retention.
type Broker struct {
	mu                sync.Mutex
	clock             func() time.Time
	waitTimer         WaitTimerFunc
	store             TranscriptStore
	maxConcludedRooms int
	rooms             map[string]*roomInstance
	concludedOrder    []string
}

// NewBroker constructs a transport-independent Rendezvous room broker.
func NewBroker(home string, clock func() time.Time, waitTimer WaitTimerFunc) *Broker {
	if clock == nil {
		clock = time.Now
	}
	if waitTimer == nil {
		waitTimer = realWaitTimer
	}
	return &Broker{
		clock:             clock,
		waitTimer:         waitTimer,
		store:             NewFileTranscriptStore(home),
		maxConcludedRooms: DefaultMaxConcludedRooms,
		rooms:             make(map[string]*roomInstance),
	}
}

// SetMaxConcludedRooms sets the upper bound of retained concluded rooms in memory before oldest concluded rooms are evicted.
func (b *Broker) SetMaxConcludedRooms(limit int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if limit < 1 {
		limit = 1
	}
	b.maxConcludedRooms = limit
	b.evictExcessConcludedLocked()
}

func (b *Broker) markConcludedLocked(ri *roomInstance) {
	if ri.state == StateConcluded {
		return
	}
	ri.state = StateConcluded
	b.concludedOrder = append(b.concludedOrder, ri.slug)
	b.evictExcessConcludedLocked()
}

func (b *Broker) evictExcessConcludedLocked() {
	if b.maxConcludedRooms < 1 {
		return
	}
	for len(b.concludedOrder) > b.maxConcludedRooms {
		oldest := b.concludedOrder[0]
		b.concludedOrder = b.concludedOrder[1:]
		if ri, ok := b.rooms[oldest]; ok && ri.state == StateConcluded {
			delete(b.rooms, oldest)
		}
	}
}

func (b *Broker) getOrCreateLocked(slug string, maxRounds int, topic string) *roomInstance {
	if existing, ok := b.rooms[slug]; ok {
		if existing.topic == "" && strings.TrimSpace(topic) != "" {
			existing.topic = strings.TrimSpace(topic)
		}
		if existing.currentSeq() == 0 && !existing.explicitOpen && maxRounds > 0 {
			rounds := clampMaxRounds(maxRounds)
			existing.maxRounds = rounds
			existing.maxTurns = rounds * 2
		}
		return existing
	}
	rounds := clampMaxRounds(maxRounds)
	ri := &roomInstance{
		slug:         slug,
		topic:        strings.TrimSpace(topic),
		state:        StateWaitingForPeer,
		maxRounds:    rounds,
		maxTurns:     rounds * 2,
		entries:      []TurnEntry{},
		participants: make(map[string]struct{}),
		createdAt:    b.clock().UTC().Format(time.RFC3339),
		notifyCh:     make(chan struct{}),
	}
	b.rooms[slug] = ri
	return ri
}

// Open initializes a room explicitly (or returns its current summary if already open).
func (b *Broker) Open(req OpenRequest) (RoomSummary, error) {
	slug := strings.TrimSpace(req.Room)
	if err := validateRoomSlug(slug); err != nil {
		return RoomSummary{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	ri := b.getOrCreateLocked(slug, req.MaxRounds, req.Topic)
	if ri.currentSeq() == 0 && req.MaxRounds > 0 {
		rounds := clampMaxRounds(req.MaxRounds)
		ri.maxRounds = rounds
		ri.maxTurns = rounds * 2
	}
	ri.explicitOpen = true
	return ri.summary(), nil
}

// List returns summaries of all retained rooms sorted by room slug.
func (b *Broker) List() []RoomSummary {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]RoomSummary, 0, len(b.rooms))
	for _, ri := range b.rooms {
		out = append(out, ri.summary())
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Room < out[j].Room
	})
	return out
}

// Close transitions an existing room to `"concluded"` and wakes any active long-pollers immediately.
func (b *Broker) Close(roomSlug string) (RoomSummary, error) {
	slug := strings.TrimSpace(roomSlug)
	if err := validateRoomSlug(slug); err != nil {
		return RoomSummary{}, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	ri, ok := b.rooms[slug]
	if !ok {
		return RoomSummary{}, domain.NewError("ROOM_NOT_FOUND", fmt.Sprintf("room %q does not exist", slug))
	}
	sum := ri.summary()
	if ri.state != StateConcluded {
		b.markConcludedLocked(ri)
		ri.broadcastLocked()
		sum.State = StateConcluded
		sum.RemainingTurns = 0
	}
	return sum, nil
}

// Turn posts a sequenced message (with SHA-256 idempotent retry safety), persists out-of-lock, and long-polls up to 25s.
func (b *Broker) Turn(ctx context.Context, req TurnRequest) (PollResponse, error) {
	slug := strings.TrimSpace(req.Room)
	if err := validateRoomSlug(slug); err != nil {
		return PollResponse{}, err
	}
	handle := strings.TrimSpace(req.Handle)
	if err := validateHandle(handle); err != nil {
		return PollResponse{}, err
	}
	if strings.TrimSpace(req.Body) == "" {
		return PollResponse{}, domain.NewError("ROOM_EMPTY_BODY", "turn body must not be empty")
	}
	if req.AfterSeq < 0 {
		return PollResponse{}, domain.NewError("INVALID_ARGUMENTS", "after_seq must be >= 0")
	}

	bodyDigest := sha256HexString(req.Body)
	waitSec := clampWaitSec(req.WaitSec)

	b.mu.Lock()
	ri := b.getOrCreateLocked(slug, req.MaxRounds, req.Topic)

	var (
		targetSeq   int
		duplicate   bool
		entryToSave *TurnEntry
	)

	if ri.currentSeq() >= req.AfterSeq+1 {
		existing := ri.entries[req.AfterSeq]
		if existing.Handle == handle && existing.BodySHA256 == bodyDigest {
			duplicate = true
			targetSeq = req.AfterSeq + 1
		}
	}

	if !duplicate {
		if ri.state == StateConcluded {
			cur := ri.currentSeq()
			b.mu.Unlock()
			return PollResponse{}, domain.NewErrorWithDetails(
				"ROOM_CONCLUDED",
				fmt.Sprintf("room %q has already concluded at seq=%d", slug, cur),
				map[string]any{"current_seq": cur, "state": StateConcluded},
			)
		}
		if req.AfterSeq != ri.currentSeq() {
			cur := ri.currentSeq()
			unseen := ri.entriesAfter(req.AfterSeq)
			b.mu.Unlock()
			return PollResponse{}, domain.NewErrorWithDetails(
				"ROOM_SEQ_CONFLICT",
				fmt.Sprintf("sequence conflict in room %q: expected after_seq=%d, got %d", slug, cur, req.AfterSeq),
				map[string]any{"current_seq": cur, "entries": unseen},
			)
		}
		if ri.currentSeq() >= 1 && !req.AllowSelfFollowup {
			last := ri.entries[ri.currentSeq()-1]
			if last.Handle == handle {
				b.mu.Unlock()
				return PollResponse{}, domain.NewError("ROOM_WAIT_FOR_PEER", fmt.Sprintf("handle %q already posted seq=%d; wait for peer reply via room_wait or set allow_self_followup=true", handle, last.Seq))
			}
		}

		targetSeq = ri.currentSeq() + 1
		entry := TurnEntry{
			Seq:        targetSeq,
			Handle:     handle,
			Body:       req.Body,
			BodySHA256: bodyDigest,
			CreatedAt:  b.clock().UTC().Format(time.RFC3339),
		}
		ri.entries = append(ri.entries, entry)
		ri.participants[handle] = struct{}{}
		ri.emptyPolls = 0

		if len(ri.participants) >= 2 && ri.state == StateWaitingForPeer {
			ri.state = StateActive
		}
		if targetSeq >= ri.maxTurns || req.Conclude {
			b.markConcludedLocked(ri)
		}
		entryCopy := entry
		entryToSave = &entryCopy
		ri.broadcastLocked()
	}

	var immediateResp *PollResponse
	if ri.state == StateConcluded {
		immediateResp = &PollResponse{
			Status:         "concluded",
			Room:           ri.slug,
			Topic:          ri.topic,
			State:          ri.state,
			CurrentSeq:     ri.currentSeq(),
			MaxRounds:      ri.maxRounds,
			MaxTurns:       ri.maxTurns,
			RemainingTurns: 0,
			Duplicate:      duplicate,
			NewEntries:     ri.entriesAfter(targetSeq),
			Transcript:     ri.fullTranscript(),
		}
	} else if ri.currentSeq() > targetSeq {
		immediateResp = &PollResponse{
			Status:         "turn_received",
			Room:           ri.slug,
			Topic:          ri.topic,
			State:          ri.state,
			CurrentSeq:     ri.currentSeq(),
			MaxRounds:      ri.maxRounds,
			MaxTurns:       ri.maxTurns,
			RemainingTurns: ri.remainingTurns(),
			Duplicate:      duplicate,
			NewEntries:     ri.entriesAfter(targetSeq),
		}
	} else if waitSec == 0 {
		immediateResp = &PollResponse{
			Status:         "peer_thinking",
			Room:           ri.slug,
			Topic:          ri.topic,
			State:          ri.state,
			CurrentSeq:     ri.currentSeq(),
			MaxRounds:      ri.maxRounds,
			MaxTurns:       ri.maxTurns,
			RemainingTurns: ri.remainingTurns(),
			Duplicate:      duplicate,
			NextAction:     fmt.Sprintf("Call room_wait with after_seq=%d to continue waiting", targetSeq),
		}
	}
	b.mu.Unlock()

	// Persist JSONL outside Broker.mu so disk I/O never stalls concurrent room operations!
	if entryToSave != nil && b.store != nil {
		_ = b.store.Append(slug, *entryToSave)
	}

	if immediateResp != nil {
		return *immediateResp, nil
	}
	return b.awaitPeerLockedOut(ctx, slug, targetSeq, waitSec, duplicate, false)
}

// Wait long-polls up to 25s (or reads immediately when wait_sec == 0) for turns with seq > after_seq.
func (b *Broker) Wait(ctx context.Context, req WaitRequest) (PollResponse, error) {
	slug := strings.TrimSpace(req.Room)
	if err := validateRoomSlug(slug); err != nil {
		return PollResponse{}, err
	}
	if req.AfterSeq < 0 {
		return PollResponse{}, domain.NewError("INVALID_ARGUMENTS", "after_seq must be >= 0")
	}

	waitSec := clampWaitSec(req.WaitSec)

	b.mu.Lock()
	ri, exists := b.rooms[slug]
	if !exists {
		if waitSec == 0 || req.AfterSeq > 0 {
			b.mu.Unlock()
			return PollResponse{}, domain.NewError("ROOM_NOT_FOUND", fmt.Sprintf("room %q does not exist", slug))
		}
		ri = b.getOrCreateLocked(slug, DefaultMaxRounds, "")
	}

	if waitSec == 0 {
		status := "idle"
		if ri.state == StateConcluded {
			status = "concluded"
		} else if ri.currentSeq() > req.AfterSeq {
			status = "turn_received"
		}
		resp := PollResponse{
			Status:         status,
			Room:           ri.slug,
			Topic:          ri.topic,
			State:          ri.state,
			CurrentSeq:     ri.currentSeq(),
			MaxRounds:      ri.maxRounds,
			MaxTurns:       ri.maxTurns,
			RemainingTurns: ri.remainingTurns(),
			NewEntries:     ri.entriesAfter(req.AfterSeq),
			Transcript:     ri.fullTranscript(),
		}
		b.mu.Unlock()
		return resp, nil
	}

	if ri.currentSeq() > req.AfterSeq {
		ri.emptyPolls = 0
		status := "turn_received"
		var transcript []TurnEntry
		if ri.state == StateConcluded {
			status = "concluded"
			transcript = ri.fullTranscript()
		}
		resp := PollResponse{
			Status:         status,
			Room:           ri.slug,
			Topic:          ri.topic,
			State:          ri.state,
			CurrentSeq:     ri.currentSeq(),
			MaxRounds:      ri.maxRounds,
			MaxTurns:       ri.maxTurns,
			RemainingTurns: ri.remainingTurns(),
			NewEntries:     ri.entriesAfter(req.AfterSeq),
			Transcript:     transcript,
		}
		b.mu.Unlock()
		return resp, nil
	}

	if ri.state == StateConcluded {
		resp := PollResponse{
			Status:         "concluded",
			Room:           ri.slug,
			Topic:          ri.topic,
			State:          ri.state,
			CurrentSeq:     ri.currentSeq(),
			MaxRounds:      ri.maxRounds,
			MaxTurns:       ri.maxTurns,
			RemainingTurns: 0,
			NewEntries:     []TurnEntry{},
			Transcript:     ri.fullTranscript(),
		}
		b.mu.Unlock()
		return resp, nil
	}
	b.mu.Unlock()

	return b.awaitPeerLockedOut(ctx, slug, req.AfterSeq, waitSec, false, true)
}

func (b *Broker) awaitPeerLockedOut(ctx context.Context, slug string, targetSeq, waitSec int, duplicate, countEmptyPoll bool) (PollResponse, error) {
	timerCh, stopTimer := b.waitTimer(time.Duration(waitSec) * time.Second)
	defer stopTimer()

	for {
		b.mu.Lock()
		ri, ok := b.rooms[slug]
		if !ok {
			b.mu.Unlock()
			return PollResponse{}, domain.NewError("ROOM_NOT_FOUND", fmt.Sprintf("room %q disappeared", slug))
		}
		if ri.currentSeq() > targetSeq || ri.state == StateConcluded {
			ri.emptyPolls = 0
			status := "turn_received"
			var transcript []TurnEntry
			if ri.state == StateConcluded {
				status = "concluded"
				transcript = ri.fullTranscript()
			}
			resp := PollResponse{
				Status:         status,
				Room:           ri.slug,
				Topic:          ri.topic,
				State:          ri.state,
				CurrentSeq:     ri.currentSeq(),
				MaxRounds:      ri.maxRounds,
				MaxTurns:       ri.maxTurns,
				RemainingTurns: ri.remainingTurns(),
				Duplicate:      duplicate,
				NewEntries:     ri.entriesAfter(targetSeq),
				Transcript:     transcript,
			}
			b.mu.Unlock()
			return resp, nil
		}
		notifyCh := ri.notifyCh
		b.mu.Unlock()

		select {
		case <-notifyCh:
			continue
		case <-timerCh:
			b.mu.Lock()
			ri, stillExists := b.rooms[slug]
			if !stillExists {
				b.mu.Unlock()
				return PollResponse{}, domain.NewError("ROOM_NOT_FOUND", fmt.Sprintf("room %q was evicted", slug))
			}
			if ri.currentSeq() > targetSeq || ri.state == StateConcluded {
				b.mu.Unlock()
				continue
			}
			status := "peer_thinking"
			nextAction := fmt.Sprintf("Call room_wait with after_seq=%d to continue waiting", ri.currentSeq())
			if countEmptyPoll {
				ri.emptyPolls++
				if ri.emptyPolls >= MaxConsecutiveThinking {
					status = "peer_timeout"
					nextAction = "No peer joined or replied within 6 consecutive wait windows; report peer absence to the user and end this turn cleanly."
				}
			}
			resp := PollResponse{
				Status:         status,
				Room:           ri.slug,
				Topic:          ri.topic,
				State:          ri.state,
				CurrentSeq:     ri.currentSeq(),
				MaxRounds:      ri.maxRounds,
				MaxTurns:       ri.maxTurns,
				RemainingTurns: ri.remainingTurns(),
				Duplicate:      duplicate,
				NextAction:     nextAction,
			}
			b.mu.Unlock()
			return resp, nil
		case <-ctx.Done():
			return PollResponse{}, ctx.Err()
		}
	}
}
