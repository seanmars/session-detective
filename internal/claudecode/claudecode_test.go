package claudecode

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"session-detective/internal/store"
)

var update = flag.Bool("update", false, "write the golden files from the current output")

// assistant builds one assistant record. extra is appended inside the top-level object.
func assistant(msgID, reqID, usage, extra string) string {
	return `{"type":"assistant","sessionId":"s1","timestamp":"2026-12-15T02:00:00.000Z","requestId":"` + reqID +
		`","version":"2.1.346","effort":"high","cwd":"C:\\work\\project","message":{"id":"` + msgID +
		`","model":"claude-opus-5-5","usage":` + usage + `}` + extra + `}` + "\n"
}

const usage = `{"input_tokens":2,"output_tokens":615,"cache_creation_input_tokens":35245,"cache_read_input_tokens":7}`

func parse(t *testing.T, input string) Result {
	t.Helper()
	res, err := Parse(strings.NewReader(input), "a.jsonl", 1, "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestParseReadsEveryFieldOfARequest(t *testing.T) {
	res := parse(t, assistant("msg_1", "req_1", usage, ""))
	if len(res.Requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(res.Requests))
	}
	r := res.Requests[0]
	want := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	if r.ID != "msg_1|req_1" || r.Source != store.SourceClaudeCode || r.SessionID != "s1" || r.IsSubagent || !r.Time.Equal(want) {
		t.Errorf("identity = %+v", r)
	}
	if r.Model.String != "claude-opus-5-5" || r.Effort.String != "high" || r.CLIVersion.String != "2.1.346" {
		t.Errorf("dimensions = %q %q %q", r.Model.String, r.Effort.String, r.CLIVersion.String)
	}
	if r.Input.Int64 != 2 || r.Output.Int64 != 615 || r.CacheWrite.Int64 != 35245 || r.CacheRead.Int64 != 7 {
		t.Errorf("tokens = %d %d %d %d", r.Input.Int64, r.Output.Int64, r.CacheWrite.Int64, r.CacheRead.Int64)
	}
}

func TestParseCountsARequestWrittenAsSeveralRecordsOnce(t *testing.T) {
	res := parse(t, assistant("msg_1", "req_1", usage, "")+
		assistant("msg_1", "req_1", usage, "")+
		assistant("msg_1", "req_1", usage, "")+
		assistant("msg_2", "req_2", usage, ""))
	if len(res.Requests) != 2 {
		t.Errorf("requests = %d, want 2", len(res.Requests))
	}
}

func TestParseMarksSubagentRequestsAndKeepsTheParentSession(t *testing.T) {
	res := parse(t, assistant("msg_1", "req_1", usage, `,"isSidechain":true,"agentId":"a1"`))
	if r := res.Requests[0]; !r.IsSubagent || r.SessionID != "s1" {
		t.Errorf("IsSubagent = %v, SessionID = %q; want true, s1", r.IsSubagent, r.SessionID)
	}
}

func TestParseSetsTheAgentOfARequest(t *testing.T) {
	own := assistant("msg_1", "req_1", usage, "")
	sub := assistant("msg_2", "req_2", usage, `,"isSidechain":true,"agentId":"a1"`)

	// A subagent's transcript: its agent type comes from the caller.
	res, err := Parse(strings.NewReader(sub), "agent-a1.jsonl", 1, "Explore")
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Requests[0].Agent; got.String != "Explore" {
		t.Errorf("subagent request: agent = %+v, want Explore", got)
	}
	// A session's own request is "main", whatever the caller gives.
	res, err = Parse(strings.NewReader(own), "s1.jsonl", 1, "Explore")
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Requests[0].Agent; got.String != store.AgentMain {
		t.Errorf("own request: agent = %+v, want main", got)
	}
	// A subagent whose type is not known has no agent.
	if got := parse(t, sub).Requests[0].Agent; got.Valid {
		t.Errorf("subagent of an unknown type: agent = %+v, want NULL", got)
	}
}

// block builds a record of request msg_1 that holds one content block.
func block(content string) string {
	return strings.Replace(assistant("msg_1", "req_1", usage, ""), `"model":`, `"content":[`+content+`],"model":`, 1)
}

func TestParseReadsTheToolCallsOfARequest(t *testing.T) {
	// One response: a text block, then two tool calls, each on a record of its own.
	res := parse(t, block(`{"type":"text","text":"I will use the \"tool_use\" block"}`)+
		block(`{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}`)+
		block(`{"type":"tool_use","id":"toolu_2","name":"Read","input":{}}`)+
		block(`{"type":"tool_use","id":"","name":"NoID","input":{}}`))
	if len(res.Requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(res.Requests))
	}
	want := []store.ToolCall{
		{ID: "toolu_1", Source: store.SourceClaudeCode, RequestID: "msg_1|req_1", Name: "Bash"},
		{ID: "toolu_2", Source: store.SourceClaudeCode, RequestID: "msg_1|req_1", Name: "Read"},
	}
	if !slices.Equal(res.Tools, want) {
		t.Errorf("tools = %+v\nwant %+v", res.Tools, want)
	}
}

func TestParseReadsNoToolCallFromPlainTextContent(t *testing.T) {
	plain := strings.Replace(assistant("msg_1", "req_1", usage, ""), `"model":`, `"content":"a \"tool_use\" in text","model":`, 1)
	if res := parse(t, plain); len(res.Requests) != 1 || len(res.Tools) != 0 {
		t.Errorf("requests = %d, tools = %+v; want 1, none", len(res.Requests), res.Tools)
	}
}

func TestParseLeavesOutSyntheticMessages(t *testing.T) {
	synthetic := strings.Replace(assistant("msg_1", "req_1", usage, ""), "claude-opus-5-5", "<synthetic>", 1)
	res := parse(t, synthetic)
	if len(res.Requests) != 0 || len(res.Skipped) != 0 {
		t.Errorf("requests = %d, skipped = %d; want 0, 0", len(res.Requests), len(res.Skipped))
	}
}

func TestParseStoresAMissingTokenFieldAsNull(t *testing.T) {
	res := parse(t, assistant("msg_1", "req_1", `{"input_tokens":0,"output_tokens":5}`, ""))
	r := res.Requests[0]
	if !r.Input.Valid || r.Input.Int64 != 0 {
		t.Error("a zero that the source wrote must stay a known 0")
	}
	if r.CacheWrite.Valid || r.CacheRead.Valid {
		t.Error("a token field that the source did not write must be NULL")
	}
}

func TestParseSkipsRecordsItCannotParseAndGoesOn(t *testing.T) {
	input := "{not json}\n" + // line 1
		assistant("", "req_1", usage, "") + // line 2: no message.id
		`{"type":"assistant","sessionId":"s1","message":{"id":"msg_3","model":"m"}}` + "\n" + // line 3: no usage
		assistant("msg_4", "req_4", `{"prompt_tokens":9}`, "") + // line 4: usage in a format the adapter does not know
		`{"type":"mode","mode":"normal","sessionId":"s1"}` + "\n" + // line 5: a type the adapter ignores
		assistant("msg_6", "req_6", usage, "") // line 6: good

	res, err := Parse(strings.NewReader(input), "a.jsonl", 101, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Requests) != 1 || res.Requests[0].ID != "msg_6|req_6" {
		t.Errorf("requests = %+v, want only msg_6", res.Requests)
	}
	var lines []int
	for _, s := range res.Skipped {
		if s.Source != store.SourceClaudeCode || s.Path != "a.jsonl" || s.Reason == "" {
			t.Errorf("skipped = %+v", s)
		}
		lines = append(lines, s.Line)
	}
	// Line numbers continue from firstLine.
	if want := []int{101, 102, 103, 104}; !slices.Equal(lines, want) {
		t.Errorf("skipped lines = %v, want %v", lines, want)
	}
}

func TestParseLeavesAnIncompleteLastLineForTheNextCall(t *testing.T) {
	first := assistant("msg_1", "req_1", usage, "")
	second := assistant("msg_2", "req_2", usage, "")
	half := second[:len(second)/2]

	res := parse(t, first+half)
	if len(res.Requests) != 1 || res.Bytes != int64(len(first)) || res.Lines != 1 || len(res.Skipped) != 0 {
		t.Fatalf("requests = %d, bytes = %d, lines = %d, skipped = %d; want 1, %d, 1, 0",
			len(res.Requests), res.Bytes, res.Lines, len(res.Skipped), len(first))
	}

	// The next call starts where the first one stopped, when the line is complete.
	rest := (first + second)[res.Bytes:]
	next, err := Parse(strings.NewReader(rest), "a.jsonl", 1+res.Lines, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Requests) != 1 || next.Requests[0].ID != "msg_2|req_2" {
		t.Errorf("next requests = %+v, want only msg_2", next.Requests)
	}
}

func TestParseReadsProjectAndTitleOfASession(t *testing.T) {
	res := parse(t, `{"type":"ai-title","aiTitle":"generated","sessionId":"s1"}`+"\n"+
		assistant("msg_1", "req_1", usage, "")+
		`{"type":"custom-title","customTitle":"mine","sessionId":"s1"}`+"\n"+
		`{"type":"ai-title","aiTitle":"generated again","sessionId":"s1"}`+"\n")
	if len(res.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(res.Sessions))
	}
	s := res.Sessions[0]
	if s.ID != "s1" || s.Source != store.SourceClaudeCode || s.Project.String != `C:\work\project` || s.Title.String != "mine" {
		t.Errorf("session = %+v", s)
	}
}

// TestGolden parses one fixture per Claude Code CLI version and compares the result with its golden file.
// A fixture is real transcript data with the conversation content removed: see testdata/extract.py.
func TestGolden(t *testing.T) {
	fixtures, err := filepath.Glob("testdata/*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 {
		t.Fatal("no fixtures in testdata")
	}
	for _, fixture := range fixtures {
		version := strings.TrimSuffix(filepath.Base(fixture), ".jsonl")
		t.Run(version, func(t *testing.T) {
			input, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatal(err)
			}
			res, err := Parse(bytes.NewReader(input), filepath.Base(fixture), 1, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Requests) == 0 {
				t.Fatal("the fixture gives no request")
			}
			for _, r := range res.Requests {
				if r.CLIVersion.String != version {
					t.Errorf("request %s has CLI version %q, want %q", r.ID, r.CLIVersion.String, version)
				}
			}
			if len(res.Skipped) != 0 {
				t.Errorf("skipped = %+v, want none", res.Skipped)
			}

			got, err := json.MarshalIndent(res, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			golden := strings.TrimSuffix(fixture, ".jsonl") + ".golden.json"
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run `go test ./internal/claudecode -update` to write it)", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("the result differs from %s", golden)
			}
		})
	}
}

// typed builds the record that Claude Code writes when the user types the command of a skill.
func typed(uuid, name string) string {
	return `{"type":"user","uuid":"` + uuid + `","sessionId":"s1","message":{"role":"user","content":"<command-message>` + name +
		`</command-message>\n<command-name>/` + name + `</command-name>"}}` + "\n"
}

func TestParseReadsTheSkillOfASkillToolCall(t *testing.T) {
	res := parse(t, block(`{"type":"tool_use","id":"toolu_1","name":"Skill","input":{"skill":"group-commit","args":"all"}}`)+
		block(`{"type":"tool_use","id":"toolu_2","name":"Other","input":{"skill":7}}`)+
		block(`{"type":"tool_use","id":"toolu_3","name":"Skill","input":{}}`))
	want := []store.SkillUse{{ID: "toolu_1", Source: store.SourceClaudeCode, RequestID: "msg_1|req_1", Name: "group-commit"}}
	if !slices.Equal(res.Skills, want) {
		t.Errorf("skills = %+v\nwant %+v", res.Skills, want)
	}
	// A call of the Skill tool stays a tool call, and so does a call whose input has an unexpected form.
	if len(res.Tools) != 3 {
		t.Errorf("tools = %+v, want 3", res.Tools)
	}
}

func TestParseGivesATypedSkillToTheRequestThatAnswersIt(t *testing.T) {
	builtIn := `{"type":"user","uuid":"u0","sessionId":"s1","message":{"role":"user","content":"<command-name>/clear</command-name>\n<command-message>clear</command-message>"}}` + "\n"
	expanded := `{"type":"user","uuid":"u2","isMeta":true,"sessionId":"s1","message":{"role":"user","content":[{"type":"text","text":"<command-message>quoted</command-message>"}]}}` + "\n"
	subagent := assistant("msg_0", "req_0", usage, `,"isSidechain":true`)

	res := parse(t, builtIn+typed("u1", "mreq:mreq-apply")+expanded+subagent+
		assistant("msg_1", "req_1", usage, "")+assistant("msg_1", "req_1", usage, "")+assistant("msg_2", "req_2", usage, ""))
	want := []store.SkillUse{{ID: "u1", Source: store.SourceClaudeCode, RequestID: "msg_1|req_1", Name: "mreq:mreq-apply"}}
	if !slices.Equal(res.Skills, want) {
		t.Errorf("skills = %+v\nwant %+v", res.Skills, want)
	}
}

func TestParseLeavesAnUnansweredSkillCommandForTheNextCall(t *testing.T) {
	first := assistant("msg_1", "req_1", usage, "")
	command := typed("u1", "mreq-apply") + `{"type":"mode","mode":"normal","sessionId":"s1"}` + "\n"

	res := parse(t, first+command)
	if len(res.Requests) != 1 || len(res.Skills) != 0 || res.Bytes != int64(len(first)) || res.Lines != 1 {
		t.Fatalf("requests = %d, skills = %+v, bytes = %d, lines = %d; want 1, none, %d, 1",
			len(res.Requests), res.Skills, res.Bytes, res.Lines, len(first))
	}

	// The next call reads the command again, now with the request that answers it.
	next, err := Parse(strings.NewReader(command+assistant("msg_2", "req_2", usage, "")), "a.jsonl", 1+res.Lines, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []store.SkillUse{{ID: "u1", Source: store.SourceClaudeCode, RequestID: "msg_2|req_2", Name: "mreq-apply"}}
	if !slices.Equal(next.Skills, want) || next.Lines != 3 {
		t.Errorf("skills = %+v, lines = %d\nwant %+v, 3", next.Skills, next.Lines, want)
	}
}
