package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"tether/internal/domain"
	"tether/internal/herdr"
	"tether/internal/room"
	"tether/internal/workspace"
)

func decodeToolArgs[T any](raw json.RawMessage) (T, error) {
	var dst T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("{}")) {
		return dst, nil
	}
	if err := json.Unmarshal(trimmed, &dst); err != nil {
		return dst, domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid tool arguments: %v", err))
	}
	return dst, nil
}

func decodeHerdrToolArgs[T any](raw json.RawMessage) (T, error) {
	var zero T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) && !bytes.Equal(trimmed, []byte("{}")) {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &fields); err == nil {
			for k, v := range fields {
				if strings.EqualFold(k, "runtime") && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
					return zero, domain.NewError("UNSUPPORTED_RUNTIME", `unsupported herdr runtime null (only "core" is supported)`)
				}
			}
		}
	}
	return decodeToolArgs[T](raw)
}

// RegisterDomainTools adapts typed domain use cases (workspace, herdr, room) onto Streamable HTTP MCP JSON-RPC handlers.
func RegisterDomainTools(srv *Server, ws *workspace.Manager, hd *herdr.Manager, rm *room.Broker) {
	if ws != nil {
		srv.RegisterTool("workspace_list", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeToolArgs[workspace.ListWorkspacesInput](args)
			if err != nil {
				return nil, err
			}
			return ws.ListWorkspaces(ctx, in)
		})
		srv.RegisterTool("fs_read", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeToolArgs[workspace.FSReadInput](args)
			if err != nil {
				return nil, err
			}
			return ws.FSRead(ctx, in)
		})
		srv.RegisterTool("fs_edit", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeToolArgs[workspace.FSEditInput](args)
			if err != nil {
				return nil, err
			}
			return ws.FSEdit(ctx, in)
		})
		srv.RegisterTool("term_exec", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeToolArgs[workspace.TermExecInput](args)
			if err != nil {
				return nil, err
			}
			return ws.TermExec(ctx, in)
		})
		if srv.HasTool("aquarium_load") {
			srv.RegisterTool("aquarium_load", func(ctx context.Context, args json.RawMessage) (any, error) {
				in, err := decodeToolArgs[workspace.AquariumLoadInput](args)
				if err != nil {
					return nil, err
				}
				return ws.AquariumLoad(ctx, in)
			})
		}
	}

	if hd != nil {
		srv.RegisterTool("herdr_list", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeHerdrToolArgs[herdr.ListPanesInput](args)
			if err != nil {
				return nil, err
			}
			return hd.ListPanes(ctx, in)
		})
		srv.RegisterTool("herdr_open", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeHerdrToolArgs[herdr.OpenPaneInput](args)
			if err != nil {
				return nil, err
			}
			return hd.OpenPane(ctx, in)
		})
		srv.RegisterTool("herdr_read", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeHerdrToolArgs[herdr.ReadPaneInput](args)
			if err != nil {
				return nil, err
			}
			return hd.ReadPane(ctx, in)
		})
		srv.RegisterTool("herdr_send", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeHerdrToolArgs[herdr.SendPaneInput](args)
			if err != nil {
				return nil, err
			}
			return hd.SendPane(ctx, in)
		})
		srv.RegisterTool("herdr_close", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeHerdrToolArgs[herdr.ClosePaneInput](args)
			if err != nil {
				return nil, err
			}
			return hd.ClosePane(ctx, in)
		})
	}

	if rm != nil {
		srv.RegisterTool("room_turn", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeToolArgs[room.TurnRequest](args)
			if err != nil {
				return nil, err
			}
			return rm.Turn(ctx, in)
		})
		srv.RegisterTool("room_wait", func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := decodeToolArgs[room.WaitRequest](args)
			if err != nil {
				return nil, err
			}
			return rm.Wait(ctx, in)
		})
	}
}
