// Package claudecode is the source adapter for Claude Code transcripts:
// ~/.claude/projects/<project>/<session>.jsonl and <session>/subagents/*.jsonl.
package claudecode

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"strings"
	"time"

	"session-detective/internal/store"
)

// Result is what Parse read from one transcript.
type Result struct {
	Requests []store.Request
	Tools    []store.ToolCall
	Skills   []store.SkillUse
	Sessions []store.Session
	Skipped  []store.Skipped
	Bytes    int64 // size of the complete lines that were read
	Lines    int   // number of complete lines that were read
}

type record struct {
	Type        string `json:"type"`
	UUID        string `json:"uuid"`
	IsMeta      bool   `json:"isMeta"`
	SessionID   string `json:"sessionId"`
	Timestamp   string `json:"timestamp"`
	RequestID   string `json:"requestId"`
	Version     string `json:"version"`
	Effort      string `json:"effort"`
	Cwd         string `json:"cwd"`
	IsSidechain bool   `json:"isSidechain"`
	AITitle     string `json:"aiTitle"`
	CustomTitle string `json:"customTitle"`
	Message     struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input      *int64 `json:"input_tokens"`
			Output     *int64 `json:"output_tokens"`
			CacheWrite *int64 `json:"cache_creation_input_tokens"`
			CacheRead  *int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// Parse reads transcript lines from r. path names the transcript in Skipped, and firstLine is the
// 1-based number of the first line in r: both let a caller continue a file from a saved position.
//
// agentType is the agent type of a subagent's transcript, from the agent-<id>.meta.json beside it;
// "" when the transcript is a session's own or the type is not known.
//
// Parse reads only complete lines. A last line with no newline is still being written, so it is
// left for the next call and not counted in Bytes and Lines. A skill command that no request has
// answered yet is left for the next call too, with the lines after it.
func Parse(r io.Reader, path string, firstLine int, agentType string) (Result, error) {
	var res Result
	seen := map[string]bool{}
	sessions := map[string]*store.Session{}
	var order []string // session IDs, first seen first
	customTitle := map[string]bool{}
	var typed []typedSkill // skill commands that wait for the request that answers them

	reader := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return res, err
		}
		if err == io.EOF {
			break // line holds no newline: it is incomplete, or empty at the end of the file
		}
		res.Bytes += int64(len(line))
		res.Lines++
		lineNo := firstLine + res.Lines - 1
		skip := func(reason string) {
			res.Skipped = append(res.Skipped, store.Skipped{Source: store.SourceClaudeCode, Path: path, Line: lineNo, Reason: reason})
		}

		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var rec record
		if json.Unmarshal(line, &rec) != nil {
			skip("invalid JSON or an unexpected field type")
			continue
		}

		if rec.SessionID != "" {
			s := sessions[rec.SessionID]
			if s == nil {
				s = &store.Session{ID: rec.SessionID, Source: store.SourceClaudeCode}
				sessions[rec.SessionID] = s
				order = append(order, rec.SessionID)
			}
			if rec.Cwd != "" && !s.Project.Valid {
				s.Project = sql.NullString{String: rec.Cwd, Valid: true}
			}
			// A title the user set wins over a generated one.
			if rec.Type == "custom-title" && rec.CustomTitle != "" {
				s.Title = sql.NullString{String: rec.CustomTitle, Valid: true}
				customTitle[rec.SessionID] = true
			}
			if rec.Type == "ai-title" && rec.AITitle != "" && !customTitle[rec.SessionID] {
				s.Title = sql.NullString{String: rec.AITitle, Valid: true}
			}
		}

		if name := typedSkillName(rec); name != "" {
			typed = append(typed, typedSkill{name: name, id: rec.UUID, bytes: res.Bytes - int64(len(line)), lines: res.Lines - 1})
		}

		// "<synthetic>" marks a message that Claude Code wrote itself: no API request was made.
		if rec.Type != "assistant" || rec.Message.Model == "<synthetic>" {
			continue
		}
		u := rec.Message.Usage
		switch {
		case rec.Message.ID == "":
			skip("assistant record without message.id")
			continue
		case rec.SessionID == "":
			skip("assistant record without sessionId")
			continue
		case u == nil:
			skip("assistant record without message.usage")
			continue
		case u.Input == nil && u.Output == nil && u.CacheWrite == nil && u.CacheRead == nil:
			skip("message.usage has no known token field")
			continue
		}

		id := rec.Message.ID + "|" + rec.RequestID
		// Each record of a response holds one content block. A tool call is a tool_use block, so the
		// calls of a request are on its later records: they are read before the request is deduplicated.
		for _, call := range toolUses(rec.Message.Content) {
			res.Tools = append(res.Tools, store.ToolCall{ID: call.ID, Source: store.SourceClaudeCode, RequestID: id, Name: call.Name})
			if name := call.skill(); name != "" {
				res.Skills = append(res.Skills, store.SkillUse{ID: call.ID, Source: store.SourceClaudeCode, RequestID: id, Name: name})
			}
		}

		// One API response is written as several records that carry the same usage: keep the first.
		if seen[id] {
			continue
		}
		seen[id] = true

		// The user types a skill command to the session itself, so a subagent's request does not answer it.
		if !rec.IsSidechain {
			for _, t := range typed {
				res.Skills = append(res.Skills, store.SkillUse{ID: t.id, Source: store.SourceClaudeCode, RequestID: id, Name: t.name})
			}
			typed = nil
		}

		at, _ := time.Parse(time.RFC3339Nano, rec.Timestamp) // zero when missing or malformed
		agent := text(agentType)                             // NULL for a subagent of an unknown type
		if !rec.IsSidechain {
			agent = text(store.AgentMain)
		}
		res.Requests = append(res.Requests, store.Request{
			ID:         id,
			Source:     store.SourceClaudeCode,
			SessionID:  rec.SessionID, // a subagent's records carry the parent's sessionId
			IsSubagent: rec.IsSidechain,
			Time:       at,
			Model:      text(rec.Message.Model),
			Effort:     text(rec.Effort),
			CLIVersion: text(rec.Version),
			Input:      number(u.Input),
			Output:     number(u.Output),
			CacheWrite: number(u.CacheWrite),
			CacheRead:  number(u.CacheRead),
			Agent:      agent,
		})
	}

	for _, id := range order {
		res.Sessions = append(res.Sessions, *sessions[id])
	}
	if len(typed) > 0 {
		res.Bytes, res.Lines = typed[0].bytes, typed[0].lines
	}
	return res, nil
}

// typedSkill is a skill command that the user typed, and where its record starts in the input.
type typedSkill struct {
	name  string
	id    string
	bytes int64 // size of the lines before the record
	lines int   // number of the lines before the record
}

// typedSkillName returns the name of the skill whose command the user typed in rec, or "".
//
// The record of a typed skill or custom command holds "<command-message>" first. The record of a
// built-in command such as /clear holds "<command-name>" first: it is no skill.
func typedSkillName(rec record) string {
	if rec.Type != "user" || rec.IsMeta || rec.IsSidechain || rec.UUID == "" ||
		!bytes.HasPrefix(rec.Message.Content, []byte(`"<command-message>`)) {
		return ""
	}
	var content string
	if json.Unmarshal(rec.Message.Content, &content) != nil {
		return ""
	}
	_, rest, found := strings.Cut(content, "<command-name>")
	name, _, closed := strings.Cut(rest, "</command-name>")
	if !found || !closed {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(name), "/")
}

type toolUse struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// skill returns the name of the skill that a call of the Skill tool uses, or "" for another tool.
func (u toolUse) skill() string {
	if u.Name != "Skill" {
		return ""
	}
	var input struct {
		Skill string `json:"skill"`
	}
	json.Unmarshal(u.Input, &input) // the name stays "" when the input has another form
	return input.Skill
}

// toolUses returns the tool_use blocks of a message's content that have an ID and a name.
func toolUses(content json.RawMessage) []toolUse {
	if !bytes.Contains(content, []byte(`"tool_use"`)) {
		return nil
	}
	var blocks []toolUse
	if json.Unmarshal(content, &blocks) != nil { // the content can also be a plain string
		return nil
	}
	var out []toolUse
	for _, b := range blocks {
		if b.Type == "tool_use" && b.ID != "" && b.Name != "" {
			out = append(out, b)
		}
	}
	return out
}

func text(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func number(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}
