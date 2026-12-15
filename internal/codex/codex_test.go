package codex

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"session-detective/internal/store"
)

// The lines below are written by hand from the Codex source. They are not from a real rollout file.

const meta = `{"timestamp":"2026-12-15T02:00:00.000Z","type":"session_meta","payload":{"id":"t1","timestamp":"2026-12-15T02:00:00.000Z","cwd":"C:\\work\\project","originator":"codex_cli_rs","cli_version":"0.99.0","model_provider":null}}` + "\n"

func turn(model, effort string) string {
	return `{"timestamp":"2026-12-15T02:00:01.000Z","type":"turn_context","payload":{"cwd":"C:\\work\\project","approval_policy":"on-request","model":"` + model + `","effort":"` + effort + `"}}` + "\n"
}

// tokenCount builds a token_count event. total is the running total_tokens of the thread.
func tokenCount(second int, total int64, last string) string {
	return fmt.Sprintf(`{"timestamp":"2026-12-15T02:00:%02d.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":%d},"last_token_usage":%s,"model_context_window":null},"rate_limits":null}}`, second, total, last) + "\n"
}

const last = `{"input_tokens":1000,"cached_input_tokens":800,"cache_write_input_tokens":50,"output_tokens":120,"reasoning_output_tokens":40,"total_tokens":1120}`

func parse(t *testing.T, input string) Result {
	t.Helper()
	res, err := Parse(strings.NewReader(input), "rollout.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestParseReadsEveryFieldOfARequest(t *testing.T) {
	res := parse(t, meta+turn("gpt-5.5-codex", "high")+tokenCount(5, 1120, last))
	if len(res.Requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(res.Requests))
	}
	r := res.Requests[0]
	want := time.Date(2026, 12, 15, 2, 0, 5, 0, time.UTC)
	if r.ID != "t1:3" || r.Source != store.SourceCodex || r.SessionID != "t1" || r.IsSubagent || !r.Time.Equal(want) || r.Agent.String != store.AgentMain {
		t.Errorf("identity = %+v", r)
	}
	if r.Model.String != "gpt-5.5-codex" || r.Effort.String != "high" || r.CLIVersion.String != "0.99.0" {
		t.Errorf("dimensions = %q %q %q", r.Model.String, r.Effort.String, r.CLIVersion.String)
	}
	// Codex counts the cached tokens inside input_tokens: 1000 - 800 = 200 were not read from the cache.
	if r.Input.Int64 != 200 || r.CacheRead.Int64 != 800 || r.CacheWrite.Int64 != 50 || r.Output.Int64 != 120 {
		t.Errorf("tokens = %d %d %d %d; want 200 800 50 120", r.Input.Int64, r.CacheRead.Int64, r.CacheWrite.Int64, r.Output.Int64)
	}
	if len(res.Sessions) != 1 || res.Sessions[0].ID != "t1" || res.Sessions[0].Project.String != `C:\work\project` {
		t.Errorf("sessions = %+v", res.Sessions)
	}
}

func TestParseUsesTheModelAndEffortOfTheCurrentTurn(t *testing.T) {
	res := parse(t, meta+
		turn("gpt-5.5-codex", "low")+tokenCount(5, 100, last)+
		turn("gpt-5.5", "xhigh")+tokenCount(9, 200, last))
	if len(res.Requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(res.Requests))
	}
	first, second := res.Requests[0], res.Requests[1]
	if first.Model.String != "gpt-5.5-codex" || first.Effort.String != "low" || second.Model.String != "gpt-5.5" || second.Effort.String != "xhigh" {
		t.Errorf("first = %q %q, second = %q %q", first.Model.String, first.Effort.String, second.Model.String, second.Effort.String)
	}
}

func TestParseCountsAnEventWithAnUnchangedTotalOnce(t *testing.T) {
	// The second event repeats the first: only the rate limits changed.
	res := parse(t, meta+turn("m", "high")+tokenCount(5, 1120, last)+tokenCount(6, 1120, last)+tokenCount(9, 2240, last))
	if len(res.Requests) != 2 {
		t.Errorf("requests = %d, want 2", len(res.Requests))
	}
}

func TestParseIgnoresTokenCountWithoutInfo(t *testing.T) {
	unknown := `{"timestamp":"2026-12-15T02:00:05.000Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":null}}` + "\n"
	res := parse(t, meta+unknown)
	if len(res.Requests) != 0 || len(res.Skipped) != 0 {
		t.Errorf("requests = %d, skipped = %d; want 0, 0", len(res.Requests), len(res.Skipped))
	}
}

func TestParseReportsASubagentThreadUnderItsParent(t *testing.T) {
	child := strings.Replace(meta, `"id":"t1"`, `"id":"t2","parent_thread_id":"t1","agent_role":"reviewer"`, 1)
	res := parse(t, child+turn("m", "high")+tokenCount(5, 1120, last))
	r := res.Requests[0]
	if r.ID != "t2:3" || r.SessionID != "t1" || !r.IsSubagent || r.Agent.String != "reviewer" {
		t.Errorf("ID = %q, SessionID = %q, IsSubagent = %v, Agent = %q; want t2:3, t1, true, reviewer", r.ID, r.SessionID, r.IsSubagent, r.Agent.String)
	}
	if len(res.Sessions) != 0 {
		t.Errorf("sessions = %+v, want none: the parent's file describes the session", res.Sessions)
	}
}

func TestParseStoresAMissingTokenFieldAsNull(t *testing.T) {
	res := parse(t, meta+tokenCount(5, 10, `{"input_tokens":7,"output_tokens":3}`))
	r := res.Requests[0]
	if r.Input.Int64 != 7 || r.Output.Int64 != 3 {
		t.Errorf("input = %d, output = %d; want 7, 3", r.Input.Int64, r.Output.Int64)
	}
	if r.CacheRead.Valid || r.CacheWrite.Valid || r.Model.Valid || r.Effort.Valid {
		t.Error("a field that the source did not write must be NULL")
	}
}

func TestParseSkipsLinesItCannotParseAndGoesOn(t *testing.T) {
	input := tokenCount(1, 5, last) + // line 1: before session_meta
		"{not json}\n" + // line 2
		meta + // line 3
		tokenCount(5, 10, `{"prompt_tokens":9}`) + // line 4: usage in a format the adapter does not know
		`{"timestamp":"2026-12-15T02:00:06.000Z","type":"response_item","payload":{"type":"message"}}` + "\n" + // line 5: ignored
		tokenCount(7, 20, last) // line 6: good
	res := parse(t, input)
	if len(res.Requests) != 1 || res.Requests[0].ID != "t1:6" {
		t.Errorf("requests = %+v, want only t1:6", res.Requests)
	}
	var lines []int
	for _, s := range res.Skipped {
		if s.Source != store.SourceCodex || s.Path != "rollout.jsonl" || s.Reason == "" {
			t.Errorf("skipped = %+v", s)
		}
		lines = append(lines, s.Line)
	}
	if want := []int{1, 2, 4}; !slices.Equal(lines, want) {
		t.Errorf("skipped lines = %v, want %v", lines, want)
	}
}

func TestParseLeavesAnIncompleteLastLine(t *testing.T) {
	second := tokenCount(9, 2240, last)
	res := parse(t, meta+tokenCount(5, 1120, last)+second[:len(second)/2])
	if len(res.Requests) != 1 || len(res.Skipped) != 0 {
		t.Errorf("requests = %d, skipped = %d; want 1, 0", len(res.Requests), len(res.Skipped))
	}
}

func item(payload string) string {
	return `{"timestamp":"2026-12-15T02:00:03.000Z","type":"response_item","payload":` + payload + "}\n"
}

func TestParseGivesToolCallsToTheRequestThatClosesTheirResponse(t *testing.T) {
	res := parse(t, meta+turn("m", "high")+
		item(`{"type":"message","role":"assistant"}`)+ // line 3: no tool call
		item(`{"type":"function_call","name":"shell","arguments":"{}","call_id":"call_1"}`)+ // line 4
		item(`{"type":"local_shell_call","call_id":"call_2","status":"completed"}`)+ // line 5
		tokenCount(5, 100, last)+ // line 6: the request of the two calls above
		item(`{"type":"custom_tool_call","name":"apply_patch","input":"..."}`)+ // line 7: no call_id
		item(`{"type":"function_call_output","call_id":"call_1","output":"ok"}`)+ // line 8: an output is no call
		tokenCount(9, 200, last)+ // line 9
		item(`{"type":"function_call","name":"shell","call_id":"call_9"}`)) // line 10: no request after it
	want := []store.ToolCall{
		{ID: "call_1", Source: store.SourceCodex, RequestID: "t1:6", Name: "shell"},
		{ID: "call_2", Source: store.SourceCodex, RequestID: "t1:6", Name: "local_shell"},
		{ID: "t1:7", Source: store.SourceCodex, RequestID: "t1:9", Name: "apply_patch"},
	}
	if !slices.Equal(res.Tools, want) {
		t.Errorf("tools = %+v\nwant %+v", res.Tools, want)
	}
	if len(res.Skipped) != 0 {
		t.Errorf("skipped = %+v, want none", res.Skipped)
	}
}
