package app

import (
	"encoding/json"
	"net/http"
	"strconv"

	"tether/internal/domain"
	"tether/internal/room"
	"tether/internal/tide"
)

// RegisterRoomUDS mounts `/v1/room/{open,turn,wait,read,list,close}` onto the local UDS HTTP mux while keeping internal/room transport-free.
func RegisterRoomUDS(mux *http.ServeMux, broker *room.Broker) {
	mux.HandleFunc("/v1/room/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST /v1/room/open")
			return
		}
		var req room.OpenRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSError(w, http.StatusBadRequest, "INVALID_ARGUMENTS", "invalid JSON request body")
			return
		}
		sum, err := broker.Open(req)
		if err != nil {
			writeRoomDomainErr(w, err)
			return
		}
		writeUDSOK(w, sum)
	})

	mux.HandleFunc("/v1/room/turn", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST /v1/room/turn")
			return
		}
		var req room.TurnRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSError(w, http.StatusBadRequest, "INVALID_ARGUMENTS", "invalid JSON request body")
			return
		}
		res, err := broker.Turn(r.Context(), req)
		if err != nil {
			writeRoomDomainErr(w, err)
			return
		}
		writeUDSOK(w, res)
	})

	mux.HandleFunc("/v1/room/wait", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST /v1/room/wait")
			return
		}
		var req room.WaitRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSError(w, http.StatusBadRequest, "INVALID_ARGUMENTS", "invalid JSON request body")
			return
		}
		res, err := broker.Wait(r.Context(), req)
		if err != nil {
			writeRoomDomainErr(w, err)
			return
		}
		writeUDSOK(w, res)
	})

	mux.HandleFunc("/v1/room/read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeUDSError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET /v1/room/read")
			return
		}
		q := r.URL.Query()
		afterSeq := 0
		if rawSeq := q.Get("after_seq"); rawSeq != "" {
			n, err := strconv.Atoi(rawSeq)
			if err != nil || n < 0 {
				writeUDSError(w, http.StatusBadRequest, "INVALID_ARGUMENTS", "after_seq must be a non-negative integer")
				return
			}
			afterSeq = n
		}
		zero := 0
		res, err := broker.Wait(r.Context(), room.WaitRequest{
			Room:     q.Get("room"),
			AfterSeq: afterSeq,
			WaitSec:  &zero,
		})
		if err != nil {
			writeRoomDomainErr(w, err)
			return
		}
		writeUDSOK(w, res)
	})

	mux.HandleFunc("/v1/room/list", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeUDSError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use GET /v1/room/list")
			return
		}
		writeUDSOK(w, map[string]any{
			"rooms": broker.List(),
		})
	})

	mux.HandleFunc("/v1/room/close", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeUDSError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "use POST /v1/room/close")
			return
		}
		var req struct {
			Room string `json:"room"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeUDSError(w, http.StatusBadRequest, "INVALID_ARGUMENTS", "invalid JSON request body")
			return
		}
		sum, err := broker.Close(req.Room)
		if err != nil {
			writeRoomDomainErr(w, err)
			return
		}
		writeUDSOK(w, sum)
	})
}

func writeUDSOK(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = tide.WriteEnvelopeOK(w, data)
}

func writeUDSError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = tide.WriteEnvelopeError(w, code, msg, false)
}

func writeRoomDomainErr(w http.ResponseWriter, err error) {
	if derr, ok := domain.AsError(err); ok {
		writeUDSError(w, http.StatusBadRequest, derr.Code, derr.Message)
		return
	}
	writeUDSError(w, http.StatusInternalServerError, "ROOM_ERROR", err.Error())
}
