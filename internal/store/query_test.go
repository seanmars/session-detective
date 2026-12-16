package store

import (
	"reflect"
	"testing"
	"time"
)

func day(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.Local) }

// seed is a small, known data set:
//
//	id  source       session  day    model   effort  version  in  out  cw   cr
//	a   claude-code  s1       12-01  opus    high    2.1.1    1   10   100  1000
//	b   claude-code  s1       12-01  opus    medium  2.1.1    2   20   200  2000
//	c   claude-code  s2       12-02  haiku   high    2.1.2    3   30   300  3000
//	d   antigravity  c1       12-02  neon    high    NULL     4   40   NULL 4000
//	e   codex        t1       12-03  NULL    NULL    0.99.0   5   50   500  5000
func seed(t *testing.T) *Store {
	t.Helper()
	s := open(t)
	_, err := s.InsertRequests([]Request{
		{ID: "a", Agent: str(AgentMain), Source: SourceClaudeCode, SessionID: "s1", Time: day(1), Model: str("opus"), Effort: str("high"), CLIVersion: str("2.1.1"), Input: num(1), Output: num(10), CacheWrite: num(100), CacheRead: num(1000)},
		{ID: "b", Agent: str(AgentMain), Source: SourceClaudeCode, SessionID: "s1", Time: day(1), Model: str("opus"), Effort: str("medium"), CLIVersion: str("2.1.1"), Input: num(2), Output: num(20), CacheWrite: num(200), CacheRead: num(2000)},
		{ID: "c", Agent: str(AgentMain), Source: SourceClaudeCode, SessionID: "s2", Time: day(2), Model: str("haiku"), Effort: str("high"), CLIVersion: str("2.1.2"), Input: num(3), Output: num(30), CacheWrite: num(300), CacheRead: num(3000)},
		{ID: "d", Agent: str(AgentMain), Source: SourceAntigravity, SessionID: "c1", Time: day(2), Model: str("neon"), Effort: str("high"), Input: num(4), Output: num(40), CacheRead: num(4000)},
		{ID: "e", Agent: str(AgentMain), Source: SourceCodex, SessionID: "t1", Time: day(3), CLIVersion: str("0.99.0"), Input: num(5), Output: num(50), CacheWrite: num(500), CacheRead: num(5000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func breakdown(t *testing.T, s *Store, f Filter, dimension string) []Row {
	t.Helper()
	rows, err := s.Breakdown(f, dimension)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestBreakdownGroupsTheMeasuresByADimension(t *testing.T) {
	s := seed(t)
	want := []Row{
		{"haiku", Measures{Requests: 1, Sessions: 1, Input: 3, Output: 30, CacheWrite: 300, CacheRead: 3000}},
		{"neon", Measures{Requests: 1, Sessions: 1, Input: 4, Output: 40, CacheWrite: 0, CacheRead: 4000}},
		{"opus", Measures{Requests: 2, Sessions: 1, Input: 3, Output: 30, CacheWrite: 300, CacheRead: 3000}},
	}
	got := breakdown(t, s, Filter{Sources: []string{SourceClaudeCode, SourceAntigravity}}, "model")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("by model = %+v\nwant %+v", got, want)
	}
}

func TestBreakdownByDayUsesTheLocalDate(t *testing.T) {
	s := seed(t)
	var keys []string
	var requests []int64
	for _, r := range breakdown(t, s, Filter{}, "day") {
		keys = append(keys, r.Key)
		requests = append(requests, r.Requests)
	}
	if !reflect.DeepEqual(keys, []string{"2026-12-01", "2026-12-02", "2026-12-03"}) || !reflect.DeepEqual(requests, []int64{2, 2, 1}) {
		t.Errorf("days = %v, requests = %v", keys, requests)
	}
}

func TestBreakdownPutsAMissingValueUnderUnknown(t *testing.T) {
	s := seed(t)
	got := map[string]int64{}
	for _, r := range breakdown(t, s, Filter{}, "cliVersion") {
		got[r.Key] = r.Requests
	}
	want := map[string]int64{"0.99.0": 1, "2.1.1": 2, "2.1.2": 1, Unknown: 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("by CLI version = %v, want %v", got, want)
	}
}

func TestFilterCombinesEveryDimension(t *testing.T) {
	s := seed(t)
	tests := []struct {
		name   string
		filter Filter
		want   int64 // output tokens: each request has a different power of ten
	}{
		{"no filter", Filter{}, 150},
		{"from", Filter{From: "2026-12-02"}, 120},
		{"to", Filter{To: "2026-12-02"}, 100},
		{"one day", Filter{From: "2026-12-02", To: "2026-12-02"}, 70},
		{"source", Filter{Sources: []string{SourceClaudeCode}}, 60},
		{"two models", Filter{Models: []string{"opus", "neon"}}, 70},
		{"effort", Filter{Efforts: []string{"high"}}, 80},
		{"CLI version", Filter{CLIVersions: []string{"2.1.1"}}, 30},
		{"unknown effort", Filter{Efforts: []string{Unknown}}, 50},
		{"unknown or a value", Filter{CLIVersions: []string{Unknown, "2.1.2"}}, 70},
		{"all together", Filter{From: "2026-12-01", To: "2026-12-02", Sources: []string{SourceClaudeCode}, Models: []string{"opus", "haiku"}, Efforts: []string{"high"}}, 40},
		{"nothing matches", Filter{Models: []string{"opus"}, Efforts: []string{Unknown}}, 0},
	}
	for _, tt := range tests {
		m, err := s.Totals(tt.filter)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if m.Output != tt.want {
			t.Errorf("%s: output = %d, want %d", tt.name, m.Output, tt.want)
		}
	}
}

func TestTotalsCountsRequestsAndSessions(t *testing.T) {
	s := seed(t)
	m, err := s.Totals(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	want := Measures{Requests: 5, Sessions: 4, Input: 15, Output: 150, CacheWrite: 1100, CacheRead: 15000}
	if m != want {
		t.Errorf("totals = %+v, want %+v", m, want)
	}
}

func TestBreakdownRejectsAnUnknownDimension(t *testing.T) {
	s := seed(t)
	if _, err := s.Breakdown(Filter{}, "session_id; DROP TABLE request"); err == nil {
		t.Error("want an error")
	}
}

func TestBreakdownOfAnEmptyStoreIsAnEmptyList(t *testing.T) {
	rows := breakdown(t, open(t), Filter{}, "model")
	if rows == nil || len(rows) != 0 {
		t.Errorf("rows = %#v, want an empty list that is not nil", rows)
	}
}

func TestSkippedCount(t *testing.T) {
	s := open(t)
	if err := s.AddSkipped([]Skipped{{Source: SourceCodex, Path: "a", Line: 1, Reason: "x"}, {Source: SourceCodex, Path: "a", Line: 2, Reason: "x"}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SkippedCount(); err != nil || n != 2 {
		t.Errorf("skipped = %d, err = %v; want 2, nil", n, err)
	}
}

// seedSessions adds to seed: session s1 gets two subagent requests, and s1 and c1 get a session row.
//
//	id  source       session  day    model  effort  subagent  in  out   cw    cr
//	f   claude-code  s1       12-04  haiku  high    yes       6   600   6000  60000   agent Explore
//	g   claude-code  s1       12-04  haiku  high    yes       7   700   7000  70000   agent not known
func seedSessions(t *testing.T) *Store {
	t.Helper()
	s := seed(t)
	_, err := s.InsertRequests([]Request{
		{ID: "f", Agent: str("Explore"), Source: SourceClaudeCode, SessionID: "s1", IsSubagent: true, Time: day(4), Model: str("haiku"), Effort: str("high"), CLIVersion: str("2.1.1"), Input: num(6), Output: num(600), CacheWrite: num(6000), CacheRead: num(60000)},
		{ID: "g", Source: SourceClaudeCode, SessionID: "s1", IsSubagent: true, Time: day(4), Model: str("haiku"), Effort: str("high"), CLIVersion: str("2.1.1"), Input: num(7), Output: num(700), CacheWrite: num(7000), CacheRead: num(70000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.UpsertSessions([]Session{
		{ID: "s1", Source: SourceClaudeCode, Project: str(`C:\work\one`), Title: str("first session")},
		{ID: "c1", Source: SourceAntigravity, Project: str(`C:\work\two`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSessionsRollsUpEachSessionWithItsSubagents(t *testing.T) {
	s := seedSessions(t)
	rows, err := s.Sessions(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// The most recently active first: s1 (12-04), t1 (12-03), then c1 and s2 (12-02) by ID.
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if want := []string{"claude-code:s1", "codex:t1", "antigravity:c1", "claude-code:s2"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("sessions = %v, want %v", ids, want)
	}
	want := SessionRow{
		ID: "claude-code:s1", Source: SourceClaudeCode, Project: `C:\work\one`, Title: "first session",
		First: day(1).Unix(), Last: day(4).Unix(), SubagentRequests: 2,
		Measures: Measures{Requests: 4, Sessions: 1, Input: 16, Output: 1330, CacheWrite: 13300, CacheRead: 133000},
	}
	if rows[0] != want {
		t.Errorf("s1 = %+v\nwant %+v", rows[0], want)
	}
	// A session with no session row still appears, with no project and no title.
	if rows[1].Project != "" || rows[1].Title != "" || rows[1].Requests != 1 {
		t.Errorf("t1 = %+v", rows[1])
	}
}

func TestSessionsAppliesTheFilter(t *testing.T) {
	s := seedSessions(t)
	rows, err := s.Sessions(Filter{Sources: []string{SourceClaudeCode}, Models: []string{"opus"}})
	if err != nil {
		t.Fatal(err)
	}
	// Only s1 has opus requests, and only its two opus requests count.
	if len(rows) != 1 || rows[0].ID != "claude-code:s1" || rows[0].Requests != 2 || rows[0].Output != 30 || rows[0].SubagentRequests != 0 {
		t.Errorf("sessions = %+v", rows)
	}
}

func TestSessionDetailSeparatesTheSessionFromItsSubagents(t *testing.T) {
	s := seedSessions(t)
	d, err := s.SessionDetail("claude-code:s1")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Measures{Requests: 2, Sessions: 1, Input: 3, Output: 30, CacheWrite: 300, CacheRead: 3000}); d.Self != want {
		t.Errorf("self = %+v, want %+v", d.Self, want)
	}
	if want := (Measures{Requests: 4, Sessions: 1, Input: 16, Output: 1330, CacheWrite: 13300, CacheRead: 133000}); d.WithSubagents != want {
		t.Errorf("with subagents = %+v, want %+v", d.WithSubagents, want)
	}
	// The session's own rows first, then one row per agent type. Request g has no known agent type.
	want := []DetailRow{
		{"main", "opus", "high", "2.1.1", false, Measures{Requests: 1, Sessions: 1, Input: 1, Output: 10, CacheWrite: 100, CacheRead: 1000}},
		{"main", "opus", "medium", "2.1.1", false, Measures{Requests: 1, Sessions: 1, Input: 2, Output: 20, CacheWrite: 200, CacheRead: 2000}},
		{Unknown, "haiku", "high", "2.1.1", true, Measures{Requests: 1, Sessions: 1, Input: 7, Output: 700, CacheWrite: 7000, CacheRead: 70000}},
		{"Explore", "haiku", "high", "2.1.1", true, Measures{Requests: 1, Sessions: 1, Input: 6, Output: 600, CacheWrite: 6000, CacheRead: 60000}},
	}
	if !reflect.DeepEqual(d.Rows, want) {
		t.Errorf("rows = %+v\nwant %+v", d.Rows, want)
	}
}

func TestSessionDetailOfAnUnknownSessionIsEmpty(t *testing.T) {
	d, err := seedSessions(t).SessionDetail("claude-code:nope")
	if err != nil || len(d.Rows) != 0 || d.Self != (Measures{}) || d.WithSubagents != (Measures{}) {
		t.Errorf("detail = %+v, err = %v", d, err)
	}
}

func TestBreakdownAndFilterByAgent(t *testing.T) {
	s := seedSessions(t)
	got := map[string]int64{}
	for _, r := range breakdown(t, s, Filter{}, "agent") {
		got[r.Key] = r.Output
	}
	if want := map[string]int64{"main": 150, "Explore": 600, Unknown: 700}; !reflect.DeepEqual(got, want) {
		t.Errorf("output by agent = %v, want %v", got, want)
	}
	for _, tt := range []struct {
		agents []string
		want   int64
	}{{[]string{"Explore"}, 600}, {[]string{"main", Unknown}, 850}, {[]string{"nope"}, 0}} {
		m, err := s.Totals(Filter{Agents: tt.agents})
		if err != nil || m.Output != tt.want {
			t.Errorf("agents %v: output = %d, err = %v; want %d", tt.agents, m.Output, err, tt.want)
		}
	}
	// The agent filter works together with another dimension.
	if m, _ := s.Totals(Filter{Agents: []string{"main"}, Models: []string{"haiku"}}); m.Output != 30 {
		t.Errorf("main and haiku: output = %d, want 30", m.Output)
	}
}

// seedTools adds tool calls to seedSessions:
//
//	request a (s1, opus, 12-01):   Bash, Bash, Read
//	request c (s2, haiku, 12-02):  Bash
//	request d (c1, neon, 12-02):   run_command
//	request f (s1 subagent):       Read
func seedTools(t *testing.T) *Store {
	t.Helper()
	s := seedSessions(t)
	err := s.InsertToolCalls([]ToolCall{
		{ID: "1", Source: SourceClaudeCode, RequestID: "a", Name: "Bash"},
		{ID: "2", Source: SourceClaudeCode, RequestID: "a", Name: "Bash"},
		{ID: "3", Source: SourceClaudeCode, RequestID: "a", Name: "Read"},
		{ID: "4", Source: SourceClaudeCode, RequestID: "c", Name: "Bash"},
		{ID: "5", Source: SourceAntigravity, RequestID: "d", Name: "run_command"},
		{ID: "6", Source: SourceClaudeCode, RequestID: "f", Name: "Read"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestToolsCountsTheCallsOfTheFilteredRequests(t *testing.T) {
	s := seedTools(t)
	all, err := s.Tools(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// The most called first. Bash: 3 calls in sessions s1 and s2. Read: 2 calls, both in s1.
	want := []CallRow{{"Bash", 3, 2}, {"Read", 2, 1}, {"run_command", 1, 1}}
	if !reflect.DeepEqual(all, want) {
		t.Errorf("tools = %+v\nwant %+v", all, want)
	}

	opus, err := s.Tools(Filter{Models: []string{"opus"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []CallRow{{"Bash", 2, 1}, {"Read", 1, 1}}; !reflect.DeepEqual(opus, want) {
		t.Errorf("tools of opus = %+v\nwant %+v", opus, want)
	}

	none, err := s.Tools(Filter{Sources: []string{SourceCodex}})
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("tools of codex = %#v, err = %v; want an empty list that is not nil", none, err)
	}
}

func TestFilterByToolKeepsTheRequestsThatCalledIt(t *testing.T) {
	s := seedTools(t)
	for _, tt := range []struct {
		name   string
		filter Filter
		want   int64 // output tokens: a 10, c 30, d 40, f 600
	}{
		{"Bash", Filter{Tools: []string{"Bash"}}, 40},
		{"Read", Filter{Tools: []string{"Read"}}, 610},
		{"either", Filter{Tools: []string{"Bash", "run_command"}}, 80},
		{"with another dimension", Filter{Tools: []string{"Bash"}, Models: []string{"haiku"}}, 30},
		{"a tool nobody called", Filter{Tools: []string{"Write"}}, 0},
	} {
		m, err := s.Totals(tt.filter)
		if err != nil || m.Output != tt.want {
			t.Errorf("%s: output = %d, err = %v; want %d", tt.name, m.Output, err, tt.want)
		}
	}
	// The other queries take the same filter.
	sessions, err := s.Sessions(Filter{Tools: []string{"run_command"}})
	if err != nil || len(sessions) != 1 || sessions[0].ID != "antigravity:c1" {
		t.Errorf("sessions = %+v, err = %v", sessions, err)
	}
	byModel := breakdown(t, s, Filter{Tools: []string{"Bash"}}, "model")
	if len(byModel) != 2 || byModel[0].Key != "haiku" || byModel[1].Key != "opus" {
		t.Errorf("by model = %+v", byModel)
	}
}

func TestSessionDetailListsTheToolsOfTheSessionAndItsSubagents(t *testing.T) {
	d, err := seedTools(t).SessionDetail("claude-code:s1")
	if err != nil {
		t.Fatal(err)
	}
	// Bash twice by the session, Read once by the session and once by its subagent.
	if want := []CallRow{{"Bash", 2, 1}, {"Read", 2, 1}}; !reflect.DeepEqual(d.Tools, want) {
		t.Errorf("tools = %+v\nwant %+v", d.Tools, want)
	}
}

// seedSkills adds skill uses to seedSessions:
//
//	request a (s1, opus, 12-01):   mreq-apply, hc
//	request c (s2, haiku, 12-02):  mreq-apply
//	request f (s1 subagent):       hc
func seedSkills(t *testing.T) *Store {
	t.Helper()
	s := seedSessions(t)
	err := s.InsertSkillUses([]SkillUse{
		{ID: "1", Source: SourceClaudeCode, RequestID: "a", Name: "mreq-apply"},
		{ID: "2", Source: SourceClaudeCode, RequestID: "a", Name: "hc"},
		{ID: "3", Source: SourceClaudeCode, RequestID: "c", Name: "mreq-apply"},
		{ID: "4", Source: SourceClaudeCode, RequestID: "f", Name: "hc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSkillsCountsTheUsesOfTheFilteredRequests(t *testing.T) {
	s := seedSkills(t)
	all, err := s.Skills(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// The same count sorts by name. hc: 2 uses, both in s1. mreq-apply: 2 uses in sessions s1 and s2.
	if want := []CallRow{{"hc", 2, 1}, {"mreq-apply", 2, 2}}; !reflect.DeepEqual(all, want) {
		t.Errorf("skills = %+v\nwant %+v", all, want)
	}

	opus, err := s.Skills(Filter{Models: []string{"opus"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []CallRow{{"hc", 1, 1}, {"mreq-apply", 1, 1}}; !reflect.DeepEqual(opus, want) {
		t.Errorf("skills of opus = %+v\nwant %+v", opus, want)
	}

	none, err := s.Skills(Filter{Sources: []string{SourceCodex}})
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("skills of codex = %#v, err = %v; want an empty list that is not nil", none, err)
	}
}

func TestFilterBySkillKeepsTheRequestsThatUsedIt(t *testing.T) {
	s := seedSkills(t)
	for _, tt := range []struct {
		name   string
		filter Filter
		want   int64 // output tokens: a 10, c 30, f 600
	}{
		{"mreq-apply", Filter{Skills: []string{"mreq-apply"}}, 40},
		{"hc", Filter{Skills: []string{"hc"}}, 610},
		{"with another dimension", Filter{Skills: []string{"mreq-apply"}, Models: []string{"haiku"}}, 30},
		{"a skill nobody used", Filter{Skills: []string{"pdf"}}, 0},
	} {
		m, err := s.Totals(tt.filter)
		if err != nil || m.Output != tt.want {
			t.Errorf("%s: output = %d, err = %v; want %d", tt.name, m.Output, err, tt.want)
		}
	}
}

func TestSessionDetailListsTheSkillsOfTheSessionAndItsSubagents(t *testing.T) {
	d, err := seedSkills(t).SessionDetail("claude-code:s1")
	if err != nil {
		t.Fatal(err)
	}
	// hc once by the session and once by its subagent, mreq-apply once by the session.
	if want := []CallRow{{"hc", 2, 1}, {"mreq-apply", 1, 1}}; !reflect.DeepEqual(d.Skills, want) {
		t.Errorf("skills = %+v\nwant %+v", d.Skills, want)
	}
}
