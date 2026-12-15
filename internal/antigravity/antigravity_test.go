package antigravity

import (
	"database/sql"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"session-detective/internal/store"
)

// The tests build the protobuf blobs field by field, with the field numbers seen in real databases.

func vint(number int, v uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(number)<<3), v)
}

func lenDelimited(number int, payload []byte) []byte {
	out := binary.AppendUvarint(nil, uint64(number)<<3|2)
	return append(binary.AppendUvarint(out, uint64(len(payload))), payload...)
}

func str(number int, s string) []byte { return lenDelimited(number, []byte(s)) }

func join(parts ...[]byte) []byte { return slices.Concat(parts...) }

func label(key, value string) []byte { return lenDelimited(20, join(str(1, key), str(2, value))) }

// gen builds one gen_metadata blob. usage and extra are the contents of #1.#4 and more fields of #1.
func gen(usage []byte, extra ...[]byte) []byte {
	return join(str(4, "execution-id"), lenDelimited(1, join(lenDelimited(4, usage), join(extra...))))
}

func usage(responseID string) []byte {
	return join(vint(1, 1530), vint(2, 3735), vint(3, 392), vint(5, 9000), vint(9, 257), vint(10, 135), str(11, responseID))
}

// sentinel is #9 as newer versions write it: no timestamp in #4.
var sentinel = lenDelimited(9, vint(2, 1<<64-1))

func timestamp(seconds uint64) []byte {
	return lenDelimited(9, lenDelimited(4, join(vint(1, seconds), vint(2, 5))))
}

// step builds the metadata of a step of type 15: its time and the response ID of its generation.
func step(seconds uint64, responseID string) []byte {
	return join(lenDelimited(1, vint(1, seconds)), lenDelimited(9, str(11, responseID)))
}

// toolStep builds the metadata of a step of type 132: the name of the tool it calls.
func toolStep(name string) []byte { return lenDelimited(4, str(2, name)) }

type fixture struct {
	gens      [][]byte
	steps     [][]byte // generation steps (type 15)
	sequence  []any    // steps in order, each from step() or toolCall(); used in place of steps
	workspace string
}

type toolCall string

func open(t *testing.T, f fixture) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB, size INTEGER);
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, metadata BLOB);
		CREATE TABLE trajectory_metadata_blob (id INTEGER PRIMARY KEY, data BLOB)`)
	for i, blob := range f.gens {
		exec(`INSERT INTO gen_metadata VALUES (?, ?, 0)`, i, blob)
	}
	for i, blob := range f.steps {
		exec(`INSERT INTO steps VALUES (?, 15, ?)`, i, blob)
	}
	for i, s := range f.sequence {
		if name, isTool := s.(toolCall); isTool {
			exec(`INSERT INTO steps VALUES (?, 132, ?)`, i, toolStep(string(name)))
		} else {
			exec(`INSERT INTO steps VALUES (?, 15, ?)`, i, s.([]byte))
		}
	}
	if f.workspace != "" {
		exec(`INSERT INTO trajectory_metadata_blob VALUES (1, ?)`, lenDelimited(1, str(1, f.workspace)))
	}
	return db
}

func mustParse(t *testing.T, f fixture) Result {
	t.Helper()
	res, err := parse(open(t, f), "conv-1", "conv-1.db")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestParseReadsEveryFieldOfARequest(t *testing.T) {
	res := mustParse(t, fixture{
		gens:      [][]byte{gen(usage("resp-1"), timestamp(1797300000), str(19, "gemini-4-neon"), str(21, "Gemini 4 Neon (High)"))},
		workspace: "file:///c:/work/my%20project",
	})
	if len(res.Requests) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("requests = %d, skipped = %+v; want 1, none", len(res.Requests), res.Skipped)
	}
	r := res.Requests[0]
	if r.ID != "resp-1" || r.Source != store.SourceAntigravity || r.SessionID != "conv-1" || r.IsSubagent || r.Agent.String != store.AgentMain {
		t.Errorf("identity = %+v", r)
	}
	if want := time.Unix(1797300000, 5); !r.Time.Equal(want) {
		t.Errorf("time = %v, want %v", r.Time, want)
	}
	if r.Model.String != "gemini-4-neon" || r.Effort.String != "high" || r.CLIVersion.Valid {
		t.Errorf("model = %q, effort = %q, CLI version valid = %v; want gemini-4-neon, high, false", r.Model.String, r.Effort.String, r.CLIVersion.Valid)
	}
	// #2 input, #3 output (thinking #9 and response #10 together), #5 cache read. #1 is the model enum, not a token count.
	if r.Input.Int64 != 3735 || r.Output.Int64 != 392 || r.CacheRead.Int64 != 9000 {
		t.Errorf("tokens = %d %d %d; want 3735 392 9000", r.Input.Int64, r.Output.Int64, r.CacheRead.Int64)
	}
	if r.CacheWrite.Valid {
		t.Error("cache write is not in the data: it must be NULL")
	}
	if len(res.Sessions) != 1 || res.Sessions[0].ID != "conv-1" || res.Sessions[0].Project.String != `c:\work\my project` {
		t.Errorf("sessions = %+v", res.Sessions)
	}
}

func TestParseTakesTheTimeFromTheStepWhenTheGenerationHasNone(t *testing.T) {
	res := mustParse(t, fixture{
		gens:  [][]byte{gen(usage("resp-1"), sentinel), gen(usage("resp-2"), sentinel), gen(usage("resp-3"), sentinel)},
		steps: [][]byte{step(1797300100, "resp-2"), step(1797300050, "resp-1")},
	})
	if len(res.Requests) != 3 {
		t.Fatalf("requests = %d, want 3", len(res.Requests))
	}
	if got := res.Requests[0].Time; !got.Equal(time.Unix(1797300050, 0)) {
		t.Errorf("resp-1 time = %v", got)
	}
	if got := res.Requests[1].Time; !got.Equal(time.Unix(1797300100, 0)) {
		t.Errorf("resp-2 time = %v", got)
	}
	if !res.Requests[2].Time.IsZero() {
		t.Error("resp-3 has no step: its time must be unknown")
	}
}

func TestParseReportsASubagentConversationUnderItsRoot(t *testing.T) {
	res := mustParse(t, fixture{
		gens: [][]byte{
			gen(usage("resp-1"), label("cascade_id", "conv-1"), label("root_cascade_id", "conv-0"), label("parent_cascade_id", "conv-0"), label("subagent_type", "image-generator")),
			gen(usage("resp-2"), label("root_cascade_id", "conv-0")), // a subagent with no type label
		},
		workspace: "file:///c:/work/project",
	})
	r := res.Requests[0]
	if r.SessionID != "conv-0" || !r.IsSubagent || r.Agent.String != "image-generator" {
		t.Errorf("SessionID = %q, IsSubagent = %v, Agent = %q; want conv-0, true, image-generator", r.SessionID, r.IsSubagent, r.Agent.String)
	}
	if got := res.Requests[1].Agent; got.Valid {
		t.Errorf("subagent with no type label: agent = %+v, want NULL", got)
	}
	if len(res.Sessions) != 0 {
		t.Errorf("sessions = %+v, want none: the root's database describes the session", res.Sessions)
	}
}

func TestParseKeepsARootConversationAsItsOwnSession(t *testing.T) {
	res := mustParse(t, fixture{gens: [][]byte{gen(usage("resp-1"), label("root_cascade_id", "conv-1"))}})
	if r := res.Requests[0]; r.SessionID != "conv-1" || r.IsSubagent {
		t.Errorf("SessionID = %q, IsSubagent = %v; want conv-1, false", r.SessionID, r.IsSubagent)
	}
	if len(res.Sessions) != 1 || res.Sessions[0].Project.Valid {
		t.Errorf("sessions = %+v, want one with no project", res.Sessions)
	}
}

func TestParseUsesTheRowIndexWhenThereIsNoResponseID(t *testing.T) {
	res := mustParse(t, fixture{gens: [][]byte{gen(usage("resp-1")), gen(join(vint(2, 10), vint(3, 4)))}})
	if len(res.Requests) != 2 || res.Requests[1].ID != "conv-1:1" {
		t.Errorf("requests = %+v, want the second with ID conv-1:1", res.Requests)
	}
}

func TestParseSkipsRowsItCannotParseAndGoesOn(t *testing.T) {
	res := mustParse(t, fixture{gens: [][]byte{
		{0xff, 0xff},                         // 0: not protobuf
		str(4, "execution-id"),               // 1: no chat model message
		lenDelimited(1, str(19, "model")),    // 2: no usage
		gen(join(vint(1, 1530), vint(7, 5))), // 3: usage in a format the adapter does not know
		gen(usage("resp-4")),                 // 4: good
	}})
	if len(res.Requests) != 1 || res.Requests[0].ID != "resp-4" {
		t.Errorf("requests = %+v, want only resp-4", res.Requests)
	}
	var rows []int
	for _, s := range res.Skipped {
		if s.Source != store.SourceAntigravity || s.Path != "conv-1.db" || s.Reason == "" {
			t.Errorf("skipped = %+v", s)
		}
		rows = append(rows, s.Line)
	}
	if want := []int{0, 1, 2, 3}; !slices.Equal(rows, want) {
		t.Errorf("skipped rows = %v, want %v", rows, want)
	}
}

func TestEffort(t *testing.T) {
	for name, want := range map[string]string{
		"Gemini 4 Neon (High)":      "high",
		"Gemini 3.5 Flash (Medium)": "medium",
		"Claude Opus 5.5 (High)":    "high",
		"Some Model":                "",
		"":                          "",
	} {
		if got := effort(name); got.String != want || got.Valid != (want != "") {
			t.Errorf("effort(%q) = %+v, want %q", name, got, want)
		}
	}
}

func TestDecodeRejectsATruncatedMessage(t *testing.T) {
	whole := gen(usage("resp-1"))
	if _, ok := decode(whole); !ok {
		t.Fatal("the whole message must decode")
	}
	if _, ok := decode(whole[:len(whole)-3]); ok {
		t.Error("a truncated message must not decode")
	}
}

func TestVarintDoesNotReadAFixedField(t *testing.T) {
	// Field 2 written as fixed32 (wire type 5), then field 3 as a varint.
	msg, ok := decode(join([]byte{2<<3 | 5, 1, 0, 0, 0}, vint(3, 7)))
	if !ok {
		t.Fatal("decode failed")
	}
	if msg.varint(2).Valid {
		t.Error("a fixed32 field is not a varint")
	}
	if got := msg.varint(3); !got.Valid || got.Int64 != 7 {
		t.Errorf("varint(3) = %+v, want 7", got)
	}
}

func TestParseGivesAToolStepToTheGenerationBeforeIt(t *testing.T) {
	res := mustParse(t, fixture{
		gens: [][]byte{gen(usage("resp-1"), sentinel), gen(usage("resp-2"), sentinel)},
		sequence: []any{
			toolCall("read_file"), // 0: before any generation, so it has no request
			step(1797300050, "resp-1"),
			toolCall("run_command"), // 2
			toolCall("read_file"),   // 3
			step(1797300100, "resp-2"),
			toolCall("generate_image"), // 5
		},
	})
	want := []store.ToolCall{
		{ID: "conv-1:2", Source: store.SourceAntigravity, RequestID: "resp-1", Name: "run_command"},
		{ID: "conv-1:3", Source: store.SourceAntigravity, RequestID: "resp-1", Name: "read_file"},
		{ID: "conv-1:5", Source: store.SourceAntigravity, RequestID: "resp-2", Name: "generate_image"},
	}
	if !slices.Equal(res.Tools, want) {
		t.Errorf("tools = %+v\nwant %+v", res.Tools, want)
	}
	// The generation steps still give the requests their time.
	if got := res.Requests[1].Time; !got.Equal(time.Unix(1797300100, 0)) {
		t.Errorf("resp-2 time = %v", got)
	}
}
