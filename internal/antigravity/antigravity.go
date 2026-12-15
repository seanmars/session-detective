// Package antigravity is the source adapter for Antigravity conversation databases:
// ~/.gemini/antigravity-cli/conversations/<id>.db and ~/.gemini/antigravity/conversations/<id>.db.
//
// Each database is SQLite. Its gen_metadata table has one row per model generation, and the row's
// data column is a protobuf message with no published schema. The field numbers below were read
// from real databases; junhoyeo/tokscale (MIT) describes the same layout.
package antigravity

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"session-detective/internal/store"
)

// Result is what ParseDB read from one conversation database.
type Result struct {
	Requests []store.Request
	Tools    []store.ToolCall
	Sessions []store.Session
	Skipped  []store.Skipped
}

// ParseDB reads the conversation database at path. It opens the database read-only.
func ParseDB(path string) (Result, error) {
	// A URI needs '/' separators, and '%', '?' and '#' escaped.
	uri := "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(filepath.ToSlash(path)) + "?mode=ro"
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return Result{}, err
	}
	defer db.Close()
	conversation := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return parse(db, conversation, path)
}

func parse(db *sql.DB, conversation, path string) (Result, error) {
	var res Result

	stepTimes, tools, err := readSteps(db, conversation)
	if err != nil {
		return res, err
	}
	res.Tools = tools
	rows, err := db.Query(`SELECT idx, data FROM gen_metadata ORDER BY idx`)
	if err != nil {
		return res, fmt.Errorf("read gen_metadata: %w", err)
	}
	defer rows.Close()

	isRoot := true
	for rows.Next() {
		var idx int
		var blob []byte
		if err := rows.Scan(&idx, &blob); err != nil {
			return res, err
		}
		skip := func(reason string) {
			res.Skipped = append(res.Skipped, store.Skipped{Source: store.SourceAntigravity, Path: path, Line: idx, Reason: reason})
		}

		root, ok := decode(blob)
		if !ok {
			skip("gen_metadata is not a protobuf message")
			continue
		}
		chat, ok := root.message(1)
		if !ok {
			skip("gen_metadata without the chat model message (#1)")
			continue
		}
		usage, ok := chat.message(4)
		if !ok {
			skip("gen_metadata without usage (#1.#4)")
			continue
		}
		input, output := usage.varint(2), usage.varint(3)
		cacheWrite, cacheRead := usage.varint(4), usage.varint(5)
		if !input.Valid && !output.Valid && !cacheWrite.Valid && !cacheRead.Valid {
			skip("usage has no known token field")
			continue
		}

		// #20 is a list of key and value labels.
		labels := map[string]string{}
		for _, raw := range chat.all(20) {
			if pair, ok := decode(raw); ok {
				labels[pair.text(1)] = pair.text(2)
			}
		}
		// A subagent's conversation names the conversation that started it as its root.
		sessionID, isSubagent, agent := conversation, false, nullText(store.AgentMain)
		if r := labels["root_cascade_id"]; r != "" && r != conversation {
			sessionID, isSubagent, agent = r, true, nullText(labels["subagent_type"])
			isRoot = false
		}

		responseID := usage.text(11)
		id := responseID
		if id == "" {
			id = fmt.Sprintf("%s:%d", conversation, idx)
		}

		res.Requests = append(res.Requests, store.Request{
			ID:         id,
			Source:     store.SourceAntigravity,
			SessionID:  sessionID,
			IsSubagent: isSubagent,
			Time:       requestTime(chat, stepTimes[responseID]),
			Model:      nullText(chat.text(19)),
			Effort:     effort(chat.text(21)),
			// The data holds no CLI version.
			Input:      input,
			Output:     output, // thinking and response tokens together
			CacheWrite: cacheWrite,
			CacheRead:  cacheRead,
			Agent:      agent,
		})
	}
	if err := rows.Err(); err != nil {
		return res, err
	}

	if isRoot {
		res.Sessions = append(res.Sessions, store.Session{ID: conversation, Source: store.SourceAntigravity, Project: workspace(db)})
	}
	return res, nil
}

// requestTime takes the generation's own timestamp (#9.#4). Newer versions do not write it:
// then the time comes from the step that holds the same response ID.
func requestTime(chat message, stepTime time.Time) time.Time {
	if timing, ok := chat.message(9); ok {
		if ts, ok := timing.message(4); ok {
			if seconds := ts.varint(1); seconds.Valid && seconds.Int64 > 0 {
				return time.Unix(seconds.Int64, ts.varint(2).Int64).UTC()
			}
		}
	}
	return stepTime
}

// Step types. A generation step holds its time in metadata.#1 and its response ID in metadata.#9.#11.
// A tool step holds the tool's name in metadata.#4.#2.
const (
	stepGeneration = 15
	stepTool       = 132
)

// readSteps reads the conversation's steps in order. It returns the time of each generation by its
// response ID, and the tool calls. A tool step does not name its request: it belongs to the generation
// before it.
func readSteps(db *sql.DB, conversation string) (map[string]time.Time, []store.ToolCall, error) {
	rows, err := db.Query(`SELECT idx, step_type, metadata FROM steps
		WHERE step_type IN (?, ?) AND metadata IS NOT NULL ORDER BY idx`, stepGeneration, stepTool)
	if err != nil {
		return nil, nil, fmt.Errorf("read steps: %w", err)
	}
	defer rows.Close()

	times := map[string]time.Time{}
	var tools []store.ToolCall
	lastResponse := ""
	for rows.Next() {
		var idx, stepType int
		var blob []byte
		if err := rows.Scan(&idx, &stepType, &blob); err != nil {
			return nil, nil, err
		}
		meta, ok := decode(blob)
		if !ok {
			continue
		}
		if stepType == stepTool {
			call, _ := meta.message(4)
			if name := call.text(2); name != "" && lastResponse != "" {
				tools = append(tools, store.ToolCall{
					ID: fmt.Sprintf("%s:%d", conversation, idx), Source: store.SourceAntigravity, RequestID: lastResponse, Name: name,
				})
			}
			continue
		}
		gen, hasGen := meta.message(9)
		if !hasGen {
			continue
		}
		id := gen.text(11)
		if id == "" {
			continue
		}
		lastResponse = id
		if ts, ok := meta.message(1); ok {
			if seconds := ts.varint(1); seconds.Valid && seconds.Int64 > 0 {
				times[id] = time.Unix(seconds.Int64, ts.varint(2).Int64).UTC()
			}
		}
	}
	return times, tools, rows.Err()
}

// workspace reads the conversation's working directory: trajectory_metadata_blob.#1.#1, a file:// URI.
func workspace(db *sql.DB) sql.NullString {
	var blob []byte
	if db.QueryRow(`SELECT data FROM trajectory_metadata_blob LIMIT 1`).Scan(&blob) != nil {
		return sql.NullString{}
	}
	meta, ok := decode(blob)
	if !ok {
		return sql.NullString{}
	}
	first, ok := meta.message(1)
	if !ok {
		return sql.NullString{}
	}
	u, err := url.Parse(first.text(1))
	if err != nil || u.Scheme != "file" {
		return sql.NullString{}
	}
	// file:///c:/work/project gives the path /c:/work/project.
	path := u.Path
	if len(path) > 2 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return nullText(filepath.FromSlash(path))
}

// effort reads the reasoning effort from the model's display name: "Gemini 4 Neon (High)" gives "high".
// The data has no other effort field.
func effort(displayName string) sql.NullString {
	open := strings.LastIndex(displayName, "(")
	if open < 0 || !strings.HasSuffix(displayName, ")") {
		return sql.NullString{}
	}
	return nullText(strings.ToLower(displayName[open+1 : len(displayName)-1]))
}

func nullText(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// message is a decoded protobuf message: its fields in the order they were written.
type message []field

type field struct {
	number int
	wire   int    // 0 varint, 1 fixed64, 2 length-delimited, 5 fixed32
	varint uint64 // the value for wire type 0
	bytes  []byte // the value for wire type 2
}

// decode reads the protobuf wire format. It reports false when buf is not a well-formed message.
func decode(buf []byte) (message, bool) {
	var msg message
	for len(buf) > 0 {
		key, n := binary.Uvarint(buf)
		if n <= 0 {
			return nil, false
		}
		buf = buf[n:]
		f := field{number: int(key >> 3), wire: int(key & 7)}
		switch f.wire {
		case 0:
			v, n := binary.Uvarint(buf)
			if n <= 0 {
				return nil, false
			}
			f.varint, buf = v, buf[n:]
		case 1:
			if len(buf) < 8 {
				return nil, false
			}
			buf = buf[8:]
		case 2:
			size, n := binary.Uvarint(buf)
			if n <= 0 || size > uint64(len(buf)-n) {
				return nil, false
			}
			f.bytes, buf = buf[n:n+int(size)], buf[n+int(size):]
		case 5:
			if len(buf) < 4 {
				return nil, false
			}
			buf = buf[4:]
		default:
			return nil, false
		}
		msg = append(msg, f)
	}
	return msg, true
}

// all returns every length-delimited value of a repeated field.
func (m message) all(number int) [][]byte {
	var out [][]byte
	for _, f := range m {
		if f.number == number && f.wire == 2 {
			out = append(out, f.bytes)
		}
	}
	return out
}

// message returns the first value of a field as a nested message.
func (m message) message(number int) (message, bool) {
	for _, raw := range m.all(number) {
		return decode(raw)
	}
	return nil, false
}

// text returns the first value of a string field, or "".
func (m message) text(number int) string {
	for _, raw := range m.all(number) {
		return string(raw)
	}
	return ""
}

// varint returns the first value of an integer field. It is invalid when the field is not written.
func (m message) varint(number int) sql.NullInt64 {
	for _, f := range m {
		if f.number == number && f.wire == 0 {
			return sql.NullInt64{Int64: int64(f.varint), Valid: true}
		}
	}
	return sql.NullInt64{}
}
