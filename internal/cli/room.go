package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/room"
	"tether/internal/tide"
)

func runRoom(args []string, jsonMode bool, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	var (
		action            string
		roomSlug          string
		handle            string
		body              string
		bodyFile          string
		topic             string
		afterSeq          int
		hasAfterSeq       bool
		maxRounds         int
		hasMaxRounds      bool
		waitSec           int
		hasWaitSec        bool
		conclude          bool
		allowSelfFollowup bool
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--conclude":
			conclude = true
		case tok == "--allow-self-followup":
			allowSelfFollowup = true
		case tok == "--room":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--room requires a room slug")
			}
			i++
			roomSlug = args[i]
		case strings.HasPrefix(tok, "--room="):
			roomSlug = strings.TrimPrefix(tok, "--room=")
		case tok == "--handle":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--handle requires a participant handle")
			}
			i++
			handle = args[i]
		case strings.HasPrefix(tok, "--handle="):
			handle = strings.TrimPrefix(tok, "--handle=")
		case tok == "--body":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--body requires text content")
			}
			i++
			body = args[i]
		case strings.HasPrefix(tok, "--body="):
			body = strings.TrimPrefix(tok, "--body=")
		case tok == "--body-file":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--body-file requires a file path")
			}
			i++
			bodyFile = args[i]
		case strings.HasPrefix(tok, "--body-file="):
			bodyFile = strings.TrimPrefix(tok, "--body-file=")
		case tok == "--topic":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--topic requires a topic string")
			}
			i++
			topic = args[i]
		case strings.HasPrefix(tok, "--topic="):
			topic = strings.TrimPrefix(tok, "--topic=")
		case tok == "--after-seq":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--after-seq requires a non-negative integer")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 {
				return usageError(stdout, stderr, jsonMode, "--after-seq must be a non-negative integer")
			}
			afterSeq = n
			hasAfterSeq = true
		case strings.HasPrefix(tok, "--after-seq="):
			n, err := strconv.Atoi(strings.TrimPrefix(tok, "--after-seq="))
			if err != nil || n < 0 {
				return usageError(stdout, stderr, jsonMode, "--after-seq must be a non-negative integer")
			}
			afterSeq = n
			hasAfterSeq = true
		case tok == "--max-rounds":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--max-rounds requires an integer between 1 and 10")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 10 {
				return usageError(stdout, stderr, jsonMode, "--max-rounds must be an integer between 1 and 10")
			}
			maxRounds = n
			hasMaxRounds = true
		case strings.HasPrefix(tok, "--max-rounds="):
			n, err := strconv.Atoi(strings.TrimPrefix(tok, "--max-rounds="))
			if err != nil || n < 1 || n > 10 {
				return usageError(stdout, stderr, jsonMode, "--max-rounds must be an integer between 1 and 10")
			}
			maxRounds = n
			hasMaxRounds = true
		case tok == "--wait-sec":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--wait-sec requires an integer between 0 and 25")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 || n > 25 {
				return usageError(stdout, stderr, jsonMode, "--wait-sec must be an integer between 0 and 25")
			}
			waitSec = n
			hasWaitSec = true
		case strings.HasPrefix(tok, "--wait-sec="):
			n, err := strconv.Atoi(strings.TrimPrefix(tok, "--wait-sec="))
			if err != nil || n < 0 || n > 25 {
				return usageError(stdout, stderr, jsonMode, "--wait-sec must be an integer between 0 and 25")
			}
			waitSec = n
			hasWaitSec = true
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for room", tok))
		default:
			if action != "" {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected extra argument %q for room", tok))
			}
			action = tok
		}
	}

	switch action {
	case "open", "turn", "wait", "read", "list", "close":
	default:
		return usageError(stdout, stderr, jsonMode, "expected room action: open, turn, wait, read, list, or close")
	}

	if action != "list" && strings.TrimSpace(roomSlug) == "" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("`room %s` requires --room <slug>", action))
	}
	if action == "turn" {
		if strings.TrimSpace(handle) == "" {
			return usageError(stdout, stderr, jsonMode, "`room turn` requires --handle <handle>")
		}
		if !hasAfterSeq {
			return usageError(stdout, stderr, jsonMode, "`room turn` requires --after-seq <n>")
		}
		if (body != "") == (bodyFile != "") {
			return usageError(stdout, stderr, jsonMode, "`room turn` requires exactly one of --body or --body-file")
		}
		if bodyFile != "" {
			raw, err := os.ReadFile(bodyFile)
			if err != nil {
				return runtimeError(stdout, stderr, jsonMode, "ROOM_BODY_FILE_FAILED", err.Error())
			}
			body = string(raw)
		}
	}
	if action == "wait" && !hasAfterSeq {
		return usageError(stdout, stderr, jsonMode, "`room wait` requires --after-seq <n>")
	}

	home, err := config.ResolveHome(getenv, userHomeDir)
	if err != nil {
		return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
	}
	if !daemon.ProbeControlPlaneRunningReadOnly(home) {
		return runtimeError(stdout, stderr, jsonMode, "DAEMON_NOT_RUNNING", "tether daemon is stopped; start it with `tether daemon start` before using `tether room`")
	}
	sockPath := config.SocketPath(home)
	const udsPollTimeout = 35 * time.Second

	switch action {
	case "open":
		var sum room.RoomSummary
		req := room.OpenRequest{Room: roomSlug, Topic: topic}
		if hasMaxRounds {
			req.MaxRounds = maxRounds
		}
		if err := callUDSJSON(sockPath, http.MethodPost, "/v1/room/open", req, &sum); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "ROOM_OPEN_FAILED", err.Error())
		}
		return renderRoomResult(stdout, jsonMode, sum, fmt.Sprintf("room %s: %s (seq=%d/%d)\n", sum.Room, sum.State, sum.CurrentSeq, sum.MaxTurns))

	case "turn":
		var res room.PollResponse
		req := room.TurnRequest{
			Room:              roomSlug,
			Handle:            handle,
			Body:              body,
			AfterSeq:          afterSeq,
			Topic:             topic,
			Conclude:          conclude,
			AllowSelfFollowup: allowSelfFollowup,
		}
		if hasMaxRounds {
			req.MaxRounds = maxRounds
		}
		if hasWaitSec {
			w := waitSec
			req.WaitSec = &w
		}
		if err := callUDSJSONWithTimeout(sockPath, http.MethodPost, "/v1/room/turn", req, &res, udsPollTimeout); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "ROOM_TURN_FAILED", err.Error())
		}
		return renderRoomPoll(stdout, jsonMode, res)

	case "wait":
		var res room.PollResponse
		req := room.WaitRequest{
			Room:     roomSlug,
			AfterSeq: afterSeq,
		}
		if hasWaitSec {
			w := waitSec
			req.WaitSec = &w
		}
		if err := callUDSJSONWithTimeout(sockPath, http.MethodPost, "/v1/room/wait", req, &res, udsPollTimeout); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "ROOM_WAIT_FAILED", err.Error())
		}
		return renderRoomPoll(stdout, jsonMode, res)

	case "read":
		var res room.PollResponse
		q := url.Values{"room": {roomSlug}, "after_seq": {strconv.Itoa(afterSeq)}}
		if err := callUDSJSON(sockPath, http.MethodGet, "/v1/room/read?"+q.Encode(), nil, &res); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "ROOM_READ_FAILED", err.Error())
		}
		return renderRoomPoll(stdout, jsonMode, res)

	case "list":
		var data struct {
			Rooms []room.RoomSummary `json:"rooms"`
		}
		if err := callUDSJSON(sockPath, http.MethodGet, "/v1/room/list", nil, &data); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "ROOM_LIST_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, data)
			return 0
		}
		if len(data.Rooms) == 0 {
			_, _ = io.WriteString(stdout, "no active or concluded rooms\n")
			return 0
		}
		for _, rm := range data.Rooms {
			_, _ = fmt.Fprintf(stdout, "%s\tstate=%s\tseq=%d/%d\n", rm.Room, rm.State, rm.CurrentSeq, rm.MaxTurns)
		}
		return 0

	case "close":
		var sum room.RoomSummary
		if err := callUDSJSON(sockPath, http.MethodPost, "/v1/room/close", map[string]any{"room": roomSlug}, &sum); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "ROOM_CLOSE_FAILED", err.Error())
		}
		return renderRoomResult(stdout, jsonMode, sum, fmt.Sprintf("closed room %s (seq=%d)\n", sum.Room, sum.CurrentSeq))

	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown room action %q", action))
	}
}

func renderRoomResult(stdout io.Writer, jsonMode bool, data any, human string) int {
	if jsonMode {
		_ = tide.WriteEnvelopeOK(stdout, data)
		return 0
	}
	_, _ = io.WriteString(stdout, human)
	return 0
}

func renderRoomPoll(stdout io.Writer, jsonMode bool, res room.PollResponse) int {
	if jsonMode {
		_ = tide.WriteEnvelopeOK(stdout, res)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "room %s: status=%s state=%s seq=%d/%d\n", res.Room, res.Status, res.State, res.CurrentSeq, res.MaxTurns)
	for _, entry := range res.NewEntries {
		_, _ = fmt.Fprintf(stdout, "[%d] %s: %s\n", entry.Seq, entry.Handle, entry.Body)
	}
	if res.NextAction != "" {
		_, _ = fmt.Fprintf(stdout, "next: %s\n", res.NextAction)
	}
	return 0
}
