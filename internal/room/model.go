package room

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"

	"tether/internal/domain"
)

const (
	DefaultMaxRounds         = 4
	MinMaxRounds             = 1
	MaxMaxRounds             = 10
	DefaultWaitSec           = 25
	MaxWaitSec               = 25
	MaxConsecutiveThinking   = 6
	DefaultMaxConcludedRooms = 64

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

// OpenRequest parameterizes opening a debate room.
type OpenRequest struct {
	Room      string `json:"room"`
	MaxRounds int    `json:"max_rounds"`
	Topic     string `json:"topic"`
}

// TurnRequest parameterizes posting a sequenced turn and awaiting a peer reply.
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

// WaitRequest parameterizes awaiting or reading turns after `after_seq`.
type WaitRequest struct {
	Room     string `json:"room"`
	AfterSeq int    `json:"after_seq"`
	WaitSec  *int   `json:"wait_sec,omitempty"`
}

// PollResponse is the domain result returned by `Turn` and `Wait`.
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

func validateRoomSlug(slug string) error {
	if !roomSlugRe.MatchString(slug) {
		return domain.NewError("ROOM_INVALID_SLUG", fmt.Sprintf("room slug %q must match ^[a-z0-9][a-z0-9._-]{0,63}$", slug))
	}
	return nil
}

func validateHandle(handle string) error {
	if !handleSlugRe.MatchString(handle) {
		return domain.NewError("ROOM_INVALID_HANDLE", fmt.Sprintf("handle %q must match ^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$", handle))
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
