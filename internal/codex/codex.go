// Package codex is the source adapter for Codex rollout files:
// <codex home>/sessions/YYYY/MM/DD/rollout-<timestamp>-<id>.jsonl.
//
// The format comes from the openai/codex source (codex-rs/history and codex-rs/protocol).
// It was not checked against real rollout files: the machine it was written on had none.
package codex

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"session-detective/internal/store"
)

// Result is what Parse read from one rollout file.
type Result struct {
	Requests []store.Request
	Tools    []store.ToolCall
	Sessions []store.Session
	Skipped  []store.Skipped
}

type line struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMeta struct {
	ID             string `json:"id"`
	Cwd            string `json:"cwd"`
	CLIVersion     string `json:"cli_version"`
	ParentThreadID string `json:"parent_thread_id"`
	AgentRole      string `json:"agent_role"` // the role of a subagent thread
}

type turnContext struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

type tokenUsage struct {
	Input      *int64 `json:"input_tokens"` // includes the cached tokens
	Cached     *int64 `json:"cached_input_tokens"`
	CacheWrite *int64 `json:"cache_write_input_tokens"`
	Output     *int64 `json:"output_tokens"`
	Total      *int64 `json:"total_tokens"`
}

// responseItem is one item of a model response. A tool call is one of the *_call types.
type responseItem struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	CallID string `json:"call_id"`
}

// toolName returns the name of the tool that a response item calls, or "" when the item is no tool call.
// function_call and custom_tool_call carry the name; the other call types are the tool themselves.
func (r responseItem) toolName() string {
	switch r.Type {
	case "function_call", "custom_tool_call":
		return r.Name
	case "local_shell_call", "web_search_call":
		return strings.TrimSuffix(r.Type, "_call")
	}
	return ""
}

type event struct {
	Type string `json:"type"`
	Info *struct {
		Total *tokenUsage `json:"total_token_usage"`
		Last  *tokenUsage `json:"last_token_usage"`
	} `json:"info"`
}

// Parse reads a whole rollout file from r. path names the file in Skipped.
//
// A rollout file must be read from its start: the session, the model and the effort of a request
// are on earlier lines than its token counts.
func Parse(r io.Reader, path string) (Result, error) {
	var res Result
	var meta sessionMeta
	var turn turnContext
	var lastTotal *int64
	// The tool calls of a response come before the token_count that closes it.
	var pending []store.ToolCall

	reader := bufio.NewReaderSize(r, 1<<20)
	for lineNo := 1; ; lineNo++ {
		raw, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return res, err
		}
		if err == io.EOF {
			break // no newline: the line is incomplete, or empty at the end of the file
		}
		skip := func(reason string) {
			res.Skipped = append(res.Skipped, store.Skipped{Source: store.SourceCodex, Path: path, Line: lineNo, Reason: reason})
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}

		var l line
		if json.Unmarshal(raw, &l) != nil {
			skip("invalid JSON or an unexpected field type")
			continue
		}
		switch l.Type {
		case "session_meta":
			if json.Unmarshal(l.Payload, &meta) != nil || meta.ID == "" {
				skip("session_meta without id")
				continue
			}
			// A subagent thread is reported under its parent.
			if meta.ParentThreadID == "" {
				res.Sessions = append(res.Sessions, store.Session{ID: meta.ID, Source: store.SourceCodex, Project: text(meta.Cwd)})
			}

		case "turn_context":
			var next turnContext
			if json.Unmarshal(l.Payload, &next) != nil {
				skip("turn_context in an unexpected format")
				continue
			}
			turn = next

		case "response_item":
			var item responseItem
			if json.Unmarshal(l.Payload, &item) != nil {
				continue // an item this adapter does not read
			}
			if name := item.toolName(); name != "" && meta.ID != "" {
				id := item.CallID
				if id == "" {
					id = fmt.Sprintf("%s:%d", meta.ID, lineNo)
				}
				pending = append(pending, store.ToolCall{ID: id, Source: store.SourceCodex, Name: name})
			}

		case "event_msg":
			var ev event
			if json.Unmarshal(l.Payload, &ev) != nil {
				skip("event_msg in an unexpected format")
				continue
			}
			if ev.Type != "token_count" || ev.Info == nil {
				continue // info is null when the usage is unknown
			}
			u := ev.Info.Last
			switch {
			case meta.ID == "":
				skip("token_count before session_meta")
				continue
			case u == nil:
				skip("token_count without last_token_usage")
				continue
			case u.Input == nil && u.Output == nil && u.Cached == nil && u.CacheWrite == nil:
				skip("last_token_usage has no known token field")
				continue
			}
			// Codex also writes token_count when only the rate limits changed. The running total
			// then stays the same: that event is no new request.
			if total := ev.Info.Total; total != nil && total.Total != nil {
				if lastTotal != nil && *lastTotal == *total.Total {
					continue
				}
				lastTotal = total.Total
			}

			sessionID, isSubagent, agent := meta.ID, false, text(store.AgentMain)
			if meta.ParentThreadID != "" {
				sessionID, isSubagent, agent = meta.ParentThreadID, true, text(meta.AgentRole)
			}
			at, _ := time.Parse(time.RFC3339Nano, l.Timestamp) // zero when missing or malformed
			// token_count has no response ID. A rollout file only grows, so the line number is stable.
			requestID := fmt.Sprintf("%s:%d", meta.ID, lineNo)
			for _, call := range pending {
				call.RequestID = requestID
				res.Tools = append(res.Tools, call)
			}
			pending = nil
			res.Requests = append(res.Requests, store.Request{
				ID:         requestID,
				Source:     store.SourceCodex,
				SessionID:  sessionID,
				IsSubagent: isSubagent,
				Time:       at,
				Model:      text(turn.Model),
				Effort:     text(turn.Effort),
				CLIVersion: text(meta.CLIVersion),
				Input:      nonCached(u.Input, u.Cached),
				Output:     number(u.Output),
				CacheWrite: number(u.CacheWrite),
				CacheRead:  number(u.Cached),
				Agent:      agent,
			})
		}
	}
	return res, nil
}

// nonCached takes the cached tokens out of Codex's input count, as TokenUsage::non_cached_input does
// in the Codex source. The common schema's input is the input that was not read from the cache.
func nonCached(input, cached *int64) sql.NullInt64 {
	if input == nil {
		return sql.NullInt64{}
	}
	n := *input
	if cached != nil {
		n -= max(*cached, 0)
	}
	return sql.NullInt64{Int64: max(n, 0), Valid: true}
}

func text(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func number(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}
