package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tether/internal/config"
	"tether/internal/mcp"
	"tether/internal/tide"
)

const (
	DefaultMaxRounds       = 4
	MinMaxRounds           = 1
	MaxMaxRounds           = 10
	DefaultWaitSec         = 25
	MaxWaitSec             = 25
	MaxConsecutiveThinking = 6

	StateWaitingForPeer = "waiting_for_peer"
	StateActive         = "active"
	StateConcluded      = "concluded"
)

var (
	roomSlugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	handleSlugRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$`)
)

// WaitTimerFunc creates a single-shot wait channel and stop callback (injectable for deterministic zero-sleep unit tests).
type WaitTimerFunc func(d time.Duration) (<-chan time.Time, func())

func realWaitTimer(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTimer(d)
	return t.C, func() { t.Stop() }
}

// TurnEntry represents one immutable sequenced message in a Rendezvous debate room.
type TurnEntry struct {
	Seq        int    `json:"seq"`
	Handle     string `json:"handle"`
	Body       string `json:"body"`
	BodySHA256 string `json:"body_sha256"`
	CreatedAt  string `json:"created_at"`
}

// RoomSummary describes a room's metadata in `tether room list` and `tether room open`.
type RoomSummary struct {
	Room           string   `json:"room"`
	Topic          string   `json:"topic,omitempty"`
	State          string   `json:"state"`
	CurrentSeq     int      `json:"current_seq"`
	MaxRounds      int      `json:"max_rounds"`
	MaxTurns       int      `json:"max_turns"`
	RemainingTurns int      `json:"remaining_turns"`
	Participants   []string `json:"participants"`
	CreatedAt      string   `json:"created_at"`
}

// OpenRequest parameterizes `tether room open`.
type OpenRequest struct {
	Room      string `json:"room"`
	MaxRounds int    `json:"max_rounds"`
	Topic     string `json:"topic"`
}

// TurnRequest parameterizes `room_turn` and `tether room turn`.
type TurnRequest struct {
	Room              string `json:"room"`
	Handle            string `json:"handle"`
	Body              string `json:"body"`
	AfterSeq          int    `json:"after_seq"`
	MaxRounds         int    `json:"max_rounds,omitempty"`
	Topic             string `json:"topic,omitempty"`
	WaitSec           *int   `json:"wait_sec,omitempty"`
	Conclude          bool   `json:"conclude,omitempty"`
	AllowSelfFollowup bool   `json:"allow_self_followup,omitempty"`
}

// WaitRequest parameterizes `room_wait` and `tether room wait` / `read`.
type WaitRequest struct {
	Room     string `json:"room"`
	AfterSeq int    `json:"after_seq"`
	WaitSec  *int   `json:"wait_sec,omitempty"`
}

// PollResponse is the wire payload returned by `room_turn` and `room_wait`.
type PollResponse struct {
	Status         string      `json:"status"`
	Room           string      `json:"room"`
	Topic          string      `json:"topic,omitempty"`
	State          string      `json:"state"`
	CurrentSeq     int         `json:"current_seq"`
	MaxRounds      int         `json:"max_rounds"`
	MaxTurns       int         `json:"max_turns"`
	RemainingTurns int         `json:"remaining_turns"`
	Duplicate      bool        `json:"duplicate,omitempty"`
	NewEntries     []TurnEntry `json:"new_entries,omitempty"`
	Transcript     []TurnEntry `json:"transcript,omitempty"`
	NextAction     string      `json:"next_action,omitempty"`
}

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

// Broker coordinates multi-session Rendezvous rooms across Remote MCP and local 0600 UDS CLI callers.
type Broker struct {
	mu        sync.Mutex
	home      string
	clock     func() time.Time
	waitTimer WaitTimerFunc
	rooms     map[string]*roomInstance
}

// NewBroker constructs a Rendezvous room broker with optional JSONL persistence under <TETHER_HOME>/logs/rooms/.
func NewBroker(home string, clock func() time.Time, waitTimer WaitTimerFunc) *Broker {
	if clock == nil {
		clock = time.Now
	}
	if waitTimer == nil {
		waitTimer = realWaitTimer
	}
	return &Broker{
		home:      home,
		clock:     clock,
		waitTimer: waitTimer,
		rooms:     make(map[string]*roomInstance),
	}
}

func validateRoomSlug(slug string) error {
	if !roomSlugRe.MatchString(slug) {
		return &mcp.ToolError{
			Code:    "ROOM_INVALID_SLUG",
			Message: fmt.Sprintf("room slug %q must match ^[a-z0-9][a-z0-9._-]{0,63}$", slug),
		}
	}
	return nil
}

func validateHandle(handle string) error {
	if !handleSlugRe.MatchString(handle) {
		return &mcp.ToolError{
			Code:    "ROOM_INVALID_HANDLE",
			Message: fmt.Sprintf("handle %q must match ^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$", handle),
		}
	}
	return nil
}

func clampMaxRounds(n int) int {
	if n <= 0 {
		return DefaultMaxRounds
	}
	if n < MinMaxRounds {
		return MinMaxRounds
	}
	if n > MaxMaxRounds {
		return MaxMaxRounds
	}
	return n
}

func clampWaitSec(ptr *int) int {
	if ptr == nil {
		return DefaultWaitSec
	}
	v := *ptr
	if v <= 0 {
		return 0
	}
	if v > MaxWaitSec {
		return MaxWaitSec
	}
	return v
}

func sha256HexString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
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

// List returns summaries of all known rooms sorted by room slug.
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
		return RoomSummary{}, &mcp.ToolError{
			Code:    "ROOM_NOT_FOUND",
			Message: fmt.Sprintf("room %q does not exist", slug),
		}
	}
	if ri.state != StateConcluded {
		ri.state = StateConcluded
		ri.broadcastLocked()
	}
	return ri.summary(), nil
}

// Turn posts a sequenced message (with SHA-256 idempotent retry safety) and long-polls up to 25s for the peer's reply.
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
		return PollResponse{}, &mcp.ToolError{
			Code:    "ROOM_EMPTY_BODY",
			Message: "turn body must not be empty",
		}
	}
	if req.AfterSeq < 0 {
		return PollResponse{}, &mcp.ToolError{
			Code:    "INVALID_ARGUMENTS",
			Message: "after_seq must be >= 0",
		}
	}

	bodyDigest := sha256HexString(req.Body)
	waitSec := clampWaitSec(req.WaitSec)

	b.mu.Lock()
	ri := b.getOrCreateLocked(slug, req.MaxRounds, req.Topic)

	var (
		targetSeq int
		duplicate bool
	)

	// 1. Idempotent retry check (`seq = after_seq + 1` matches handle and SHA-256 body digest).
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
			return PollResponse{}, &mcp.ToolError{
				Code:    "ROOM_CONCLUDED",
				Message: fmt.Sprintf("room %q has already concluded at seq=%d", slug, cur),
				Details: map[string]any{"current_seq": cur, "state": StateConcluded},
			}
		}
		if req.AfterSeq != ri.currentSeq() {
			cur := ri.currentSeq()
			unseen := ri.entriesAfter(req.AfterSeq)
			b.mu.Unlock()
			return PollResponse{}, &mcp.ToolError{
				Code:    "ROOM_SEQ_CONFLICT",
				Message: fmt.Sprintf("sequence conflict in room %q: expected after_seq=%d, got %d", slug, cur, req.AfterSeq),
				Details: map[string]any{
					"current_seq": cur,
					"entries":     unseen,
				},
			}
		}
		if ri.currentSeq() >= 1 && !req.AllowSelfFollowup {
			last := ri.entries[ri.currentSeq()-1]
			if last.Handle == handle {
				b.mu.Unlock()
				return PollResponse{}, &mcp.ToolError{
					Code:    "ROOM_WAIT_FOR_PEER",
					Message: fmt.Sprintf("handle %q already posted seq=%d; wait for peer reply via room_wait or set allow_self_followup=true", handle, last.Seq),
				}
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
			ri.state = StateConcluded
		}
		b.persistEntryBestEffort(slug, entry)
		ri.broadcastLocked()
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
			Duplicate:      duplicate,
			NewEntries:     ri.entriesAfter(targetSeq),
			Transcript:     ri.fullTranscript(),
		}
		b.mu.Unlock()
		return resp, nil
	}

	if ri.currentSeq() > targetSeq {
		resp := PollResponse{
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
		b.mu.Unlock()
		return resp, nil
	}

	if waitSec == 0 {
		resp := PollResponse{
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
		b.mu.Unlock()
		return resp, nil
	}

	b.mu.Unlock()

	return b.awaitPeerLockedOut(ctx, slug, targetSeq, waitSec, duplicate, false)
}

// Wait long-polls up to 25s (or reads immediately when wait_sec == 0) for turns with seq > after_seq.
func (b *Broker) Wait(ctx context.Context, req WaitRequest) (PollResponse, error) {
	slug := strings.TrimSpace(req.Room)
	if err := validateRoomSlug(slug); err != nil {
		return PollResponse{}, err
	}
	if req.AfterSeq < 0 {
		return PollResponse{}, &mcp.ToolError{
			Code:    "INVALID_ARGUMENTS",
			Message: "after_seq must be >= 0",
		}
	}

	waitSec := clampWaitSec(req.WaitSec)

	b.mu.Lock()
	ri, exists := b.rooms[slug]
	if !exists {
		if waitSec == 0 || req.AfterSeq > 0 {
			b.mu.Unlock()
			return PollResponse{}, &mcp.ToolError{
				Code:    "ROOM_NOT_FOUND",
				Message: fmt.Sprintf("room %q does not exist", slug),
			}
		}
		// Allow a host agent (`tether room wait --room <slug> --after-seq 0`) to wait before the opening turn arrives.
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
			return PollResponse{}, &mcp.ToolError{Code: "ROOM_NOT_FOUND", Message: fmt.Sprintf("room %q disappeared", slug)}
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
			ri = b.rooms[slug]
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

func (b *Broker) persistEntryBestEffort(slug string, entry TurnEntry) {
	if b.home == "" {
		return
	}
	if err := config.EnsureHomeDirs(b.home, "logs", "logs/rooms"); err != nil {
		return
	}
	logPath := filepath.Join(config.RoomsLogDir(b.home), slug+".jsonl")
	if fi, err := os.Lstat(logPath); err == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()) {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_ = f.Chmod(0o600)
	_ = tide.WriteJSON(f, entry)
}

// HandleMCPTurn adapts `Broker.Turn` to the `room_turn` MCP tool (`readOnlyHint: true`).
func (b *Broker) HandleMCPTurn(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var req TurnRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	return b.Turn(ctx, req)
}

// HandleMCPWait adapts `Broker.Wait` to the `room_wait` MCP tool (`readOnlyHint: true`).
func (b *Broker) HandleMCPWait(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var req WaitRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	return b.Wait(ctx, req)
}

// RegisterUDS mounts `/v1/room/<open|turn|wait|read|list|close>` onto the local 0600 UDS mux.
func (b *Broker) RegisterUDS(mux *http.ServeMux) {
	mux.HandleFunc("/v1/room/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSMethodErr(w, "POST /v1/room/open")
			return
		}
		var req OpenRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSBadJSON(w)
			return
		}
		sum, err := b.Open(req)
		writeUDSRoomOutcome(w, sum, err)
	})

	mux.HandleFunc("/v1/room/turn", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSMethodErr(w, "POST /v1/room/turn")
			return
		}
		var req TurnRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSBadJSON(w)
			return
		}
		res, err := b.Turn(r.Context(), req)
		writeUDSRoomOutcome(w, res, err)
	})

	mux.HandleFunc("/v1/room/wait", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSMethodErr(w, "POST /v1/room/wait")
			return
		}
		var req WaitRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSBadJSON(w)
			return
		}
		res, err := b.Wait(r.Context(), req)
		writeUDSRoomOutcome(w, res, err)
	})

	mux.HandleFunc("/v1/room/read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeUDSMethodErr(w, "GET /v1/room/read")
			return
		}
		afterSeq := 0
		if rawAfter := r.URL.Query().Get("after_seq"); rawAfter != "" {
			n, err := strconv.Atoi(rawAfter)
			if err != nil || n < 0 {
				w.WriteHeader(http.StatusBadRequest)
				_ = tide.WriteEnvelopeError(w, "INVALID_ARGUMENTS", "after_seq must be a non-negative integer", false)
				return
			}
			afterSeq = n
		}
		zero := 0
		res, err := b.Wait(r.Context(), WaitRequest{
			Room:     r.URL.Query().Get("room"),
			AfterSeq: afterSeq,
			WaitSec:  &zero,
		})
		writeUDSRoomOutcome(w, res, err)
	})

	mux.HandleFunc("/v1/room/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeUDSMethodErr(w, "GET /v1/room/list")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, map[string]any{"rooms": b.List()})
	})

	mux.HandleFunc("/v1/room/close", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSMethodErr(w, "POST /v1/room/close")
			return
		}
		var req struct {
			Room string `json:"room"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSBadJSON(w)
			return
		}
		sum, err := b.Close(req.Room)
		writeUDSRoomOutcome(w, sum, err)
	})
}

func writeUDSMethodErr(w http.ResponseWriter, want string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusMethodNotAllowed)
	_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use "+want, false)
}

func writeUDSBadJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = tide.WriteEnvelopeError(w, "INVALID_JSON", "malformed JSON request body", false)
}

func writeUDSRoomOutcome(w http.ResponseWriter, data any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err == nil {
		_ = tide.WriteEnvelopeOK(w, data)
		return
	}
	var te *mcp.ToolError
	if errors.As(err, &te) {
		w.WriteHeader(http.StatusBadRequest)
		_ = tide.WriteEnvelopeError(w, te.Code, te.Message, false)
		return
	}
	w.WriteHeader(http.StatusInternalServerError)
	_ = tide.WriteEnvelopeError(w, "ROOM_ERROR", err.Error(), false)
}
