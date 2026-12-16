package store

import (
	"database/sql"
	"testing"
	"time"
)

func str(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
func num(n int64) sql.NullInt64   { return sql.NullInt64{Int64: n, Valid: true} }

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestInsertRequestsWritesAndReadsBackOneRow(t *testing.T) {
	s := open(t)
	at := time.Date(2026, 12, 15, 10, 30, 0, 0, time.Local)
	added, err := s.InsertRequests([]Request{{
		ID: "msg_1|req_1", Source: SourceClaudeCode, SessionID: "s1", IsSubagent: true, Time: at,
		Model: str("claude-opus-5-5"), Effort: str("high"), CLIVersion: str("2.1.346"),
		Input: num(2), Output: num(615), CacheWrite: num(35245), CacheRead: num(0), Agent: str("Explore"),
	}})
	if err != nil || added != 1 {
		t.Fatalf("added = %d, err = %v; want 1, nil", added, err)
	}

	var id, source, session, day, model, effort, version, agent string
	var subagent bool
	var ts, in, out, cw, cr int64
	err = s.db.QueryRow(`SELECT * FROM request`).Scan(&id, &source, &session, &subagent, &ts, &day, &model, &effort, &version, &in, &out, &cw, &cr, &agent)
	if err != nil {
		t.Fatal(err)
	}
	if id != "claude-code:msg_1|req_1" || source != "claude-code" || session != "claude-code:s1" || !subagent {
		t.Errorf("identity = %q %q %q %v", id, source, session, subagent)
	}
	if ts != at.Unix() || day != "2026-12-15" {
		t.Errorf("ts = %d, day = %q; want %d, 2026-12-15", ts, day, at.Unix())
	}
	if model != "claude-opus-5-5" || effort != "high" || version != "2.1.346" || agent != "Explore" {
		t.Errorf("dimensions = %q %q %q %q", model, effort, version, agent)
	}
	if in != 2 || out != 615 || cw != 35245 || cr != 0 {
		t.Errorf("tokens = %d %d %d %d", in, out, cw, cr)
	}
}

func TestInsertRequestsDayIsTheLocalDate(t *testing.T) {
	s := open(t)
	// 23:30 local time. In UTC this is another date in every zone that is not UTC itself.
	at := time.Date(2026, 12, 15, 23, 30, 0, 0, time.Local)
	if _, err := s.InsertRequests([]Request{{ID: "a", Source: SourceCodex, SessionID: "s", Time: at.UTC()}}); err != nil {
		t.Fatal(err)
	}
	var day string
	if err := s.db.QueryRow(`SELECT day FROM request`).Scan(&day); err != nil {
		t.Fatal(err)
	}
	if day != "2026-12-15" {
		t.Errorf("day = %q, want 2026-12-15", day)
	}
}

func TestInsertRequestsStoresMissingFieldsAsNull(t *testing.T) {
	s := open(t)
	if _, err := s.InsertRequests([]Request{{ID: "a", Source: SourceAntigravity, SessionID: "s", Input: num(0)}}); err != nil {
		t.Fatal(err)
	}
	var nulls, zeroInput int
	err := s.db.QueryRow(`SELECT
		(ts IS NULL) + (day IS NULL) + (model IS NULL) + (effort IS NULL) + (cli_version IS NULL)
		+ (output_tokens IS NULL) + (cache_write_tokens IS NULL) + (cache_read_tokens IS NULL) + (agent IS NULL),
		input_tokens IS NOT NULL AND input_tokens = 0 FROM request`).Scan(&nulls, &zeroInput)
	if err != nil {
		t.Fatal(err)
	}
	if nulls != 9 {
		t.Errorf("NULL columns = %d, want 9", nulls)
	}
	if zeroInput != 1 {
		t.Error("a known zero must be stored as 0, not as NULL")
	}
}

func TestInsertRequestsTwiceAddsNothing(t *testing.T) {
	s := open(t)
	batch := []Request{
		{ID: "a", Source: SourceClaudeCode, SessionID: "s", Output: num(10)},
		{ID: "b", Source: SourceClaudeCode, SessionID: "s", Output: num(20)},
		{ID: "a", Source: SourceClaudeCode, SessionID: "s", Output: num(10)}, // the same request, seen in a second file
	}
	first, err := s.InsertRequests(batch)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.InsertRequests(batch)
	if err != nil {
		t.Fatal(err)
	}
	if first != 2 || second != 0 {
		t.Errorf("added = %d then %d, want 2 then 0", first, second)
	}
	var rows, total int
	if err := s.db.QueryRow(`SELECT count(*), sum(output_tokens) FROM request`).Scan(&rows, &total); err != nil {
		t.Fatal(err)
	}
	if rows != 2 || total != 30 {
		t.Errorf("rows = %d, total = %d; want 2, 30", rows, total)
	}
}

func TestSameIDInTwoSourcesIsTwoRequests(t *testing.T) {
	s := open(t)
	added, err := s.InsertRequests([]Request{
		{ID: "a", Source: SourceClaudeCode, SessionID: "s"},
		{ID: "a", Source: SourceCodex, SessionID: "s"},
	})
	if err != nil || added != 2 {
		t.Fatalf("added = %d, err = %v; want 2, nil", added, err)
	}
}

func TestAddSkippedStoresEachRecordOnce(t *testing.T) {
	s := open(t)
	batch := []Skipped{
		{Source: SourceClaudeCode, Path: "a.jsonl", Line: 3, Reason: "invalid JSON"},
		{Source: SourceClaudeCode, Path: "a.jsonl", Line: 9, Reason: "assistant record without message.id"},
	}
	for range 2 {
		if err := s.AddSkipped(batch); err != nil {
			t.Fatal(err)
		}
	}
	var rows int
	if err := s.db.QueryRow(`SELECT count(*) FROM skipped`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Errorf("rows = %d, want 2", rows)
	}
}

func TestWatermarkIsZeroUntilSetAndThenReturnsTheLastValue(t *testing.T) {
	s := open(t)
	w, err := s.Watermark("a.jsonl")
	if err != nil || w != (Watermark{}) {
		t.Fatalf("watermark = %+v, err = %v; want zero, nil", w, err)
	}
	for _, want := range []Watermark{{Offset: 10, Lines: 2, Size: 10, ModTime: 5}, {Offset: 30, Lines: 7, Size: 31, ModTime: 9}} {
		if err := s.SetWatermark("a.jsonl", want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Watermark("a.jsonl"); err != nil || got != want {
			t.Errorf("watermark = %+v, err = %v; want %+v", got, err, want)
		}
	}
}

func TestUpsertSessionsKeepsKnownValues(t *testing.T) {
	s := open(t)
	err := s.UpsertSessions([]Session{{ID: "s1", Source: SourceClaudeCode, Project: str(`F:\work`), Title: str("first")}})
	if err != nil {
		t.Fatal(err)
	}
	// A later ingest that knows only a new title must not erase the project.
	err = s.UpsertSessions([]Session{{ID: "s1", Source: SourceClaudeCode, Title: str("second")}})
	if err != nil {
		t.Fatal(err)
	}
	var rows int
	var project, title string
	if err := s.db.QueryRow(`SELECT count(*), project, title FROM session`).Scan(&rows, &project, &title); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || project != `F:\work` || title != "second" {
		t.Errorf("rows = %d, project = %q, title = %q", rows, project, title)
	}
}

// oldSchema is the request table as it was before requests had an agent.
const oldSchema = `
CREATE TABLE request (
	id TEXT PRIMARY KEY, source TEXT NOT NULL, session_id TEXT NOT NULL, is_subagent INTEGER NOT NULL,
	ts INTEGER, day TEXT, model TEXT, effort TEXT, cli_version TEXT,
	input_tokens INTEGER, output_tokens INTEGER, cache_write_tokens INTEGER, cache_read_tokens INTEGER
);
CREATE TABLE watermark (path TEXT PRIMARY KEY, offset INTEGER NOT NULL, lines INTEGER NOT NULL, size INTEGER NOT NULL, mod_time INTEGER NOT NULL);
INSERT INTO request VALUES ('claude-code:a', 'claude-code', 'claude-code:s', 0, NULL, NULL, NULL, NULL, NULL, 1, 10, NULL, NULL);
INSERT INTO request VALUES ('claude-code:gone', 'claude-code', 'claude-code:s', 0, NULL, NULL, NULL, NULL, NULL, 2, 20, NULL, NULL);
INSERT INTO watermark VALUES ('a.jsonl', 100, 3, 0, 0);
`

func TestAnOldStoreGetsTheAgentOfItsRequestsOnTheNextIngest(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}

	// The upgrade runs once, and running it again changes nothing.
	for range 2 {
		if err := addAgentColumn(db); err != nil {
			t.Fatal(err)
		}
	}
	s := &Store{db: db}
	if w, err := s.Watermark("a.jsonl"); err != nil || w != (Watermark{}) {
		t.Fatalf("watermark = %+v, err = %v; want it cleared, so the source file is read again", w, err)
	}

	// The next ingest finds request a again, now with its agent. The other request's source file is gone.
	added, err := s.InsertRequests([]Request{{ID: "a", Source: SourceClaudeCode, SessionID: "s", Output: num(999), Agent: str(AgentMain)}})
	if err != nil || added != 0 {
		t.Fatalf("added = %d, err = %v; want 0, nil", added, err)
	}
	var agent sql.NullString
	var output int64
	if err := db.QueryRow(`SELECT agent, output_tokens FROM request WHERE id = 'claude-code:a'`).Scan(&agent, &output); err != nil {
		t.Fatal(err)
	}
	if agent.String != AgentMain || output != 10 {
		t.Errorf("agent = %q, output = %d; want main, and the stored tokens unchanged (10)", agent.String, output)
	}
	if err := db.QueryRow(`SELECT agent FROM request WHERE id = 'claude-code:gone'`).Scan(&agent); err != nil || agent.Valid {
		t.Errorf("agent of the request with no source = %+v, err = %v; want NULL", agent, err)
	}
}

func TestInsertRequestsKeepsAnAgentThatIsAlreadyStored(t *testing.T) {
	s := open(t)
	for _, agent := range []string{"Explore", "web-fetch"} {
		if _, err := s.InsertRequests([]Request{{ID: "a", Source: SourceClaudeCode, SessionID: "s", Agent: str(agent)}}); err != nil {
			t.Fatal(err)
		}
	}
	var agent string
	if err := s.db.QueryRow(`SELECT agent FROM request`).Scan(&agent); err != nil || agent != "Explore" {
		t.Errorf("agent = %q, err = %v; want Explore", agent, err)
	}
}

func TestInsertToolCallsStoresEachCallOnce(t *testing.T) {
	s := open(t)
	calls := []ToolCall{
		{ID: "toolu_1", Source: SourceClaudeCode, RequestID: "a", Name: "Bash"},
		{ID: "toolu_2", Source: SourceClaudeCode, RequestID: "a", Name: "Read"},
	}
	for range 2 {
		if err := s.InsertToolCalls(calls); err != nil {
			t.Fatal(err)
		}
	}
	var rows int
	var id, request string
	if err := s.db.QueryRow(`SELECT count(*), min(id), min(request_id) FROM tool_call`).Scan(&rows, &id, &request); err != nil {
		t.Fatal(err)
	}
	if rows != 2 || id != "claude-code:toolu_1" || request != "claude-code:a" {
		t.Errorf("rows = %d, id = %q, request = %q", rows, id, request)
	}
}

func TestAStoreFromBeforeToolCallsReadsItsSourcesAgain(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if err := setUp(db); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	if w, _ := s.Watermark("a.jsonl"); w != (Watermark{}) {
		t.Errorf("watermark = %+v, want it cleared", w)
	}
	if err := s.InsertToolCalls([]ToolCall{{ID: "t", Source: SourceClaudeCode, RequestID: "a", Name: "Bash"}}); err != nil {
		t.Errorf("the tool_call table must exist after the upgrade: %v", err)
	}

	// A store that is up to date keeps its watermarks.
	if err := s.SetWatermark("a.jsonl", Watermark{Offset: 7}); err != nil {
		t.Fatal(err)
	}
	if err := setUp(db); err != nil {
		t.Fatal(err)
	}
	if w, _ := s.Watermark("a.jsonl"); w.Offset != 7 {
		t.Errorf("watermark = %+v, want it kept", w)
	}
}

func TestAStoreFromBeforeSkillUsesReadsItsSourcesAgain(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	// A store that already records tool calls, and has no skill_use table yet.
	if _, err := db.Exec(oldSchema + `CREATE TABLE tool_call (id TEXT PRIMARY KEY, request_id TEXT NOT NULL, name TEXT NOT NULL);
		ALTER TABLE request ADD COLUMN agent TEXT;`); err != nil {
		t.Fatal(err)
	}
	if err := setUp(db); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	if w, _ := s.Watermark("a.jsonl"); w != (Watermark{}) {
		t.Errorf("watermark = %+v, want it cleared", w)
	}
	uses := []SkillUse{{ID: "u", Source: SourceClaudeCode, RequestID: "a", Name: "hc"}}
	for range 2 {
		if err := s.InsertSkillUses(uses); err != nil {
			t.Fatalf("the skill_use table must exist after the upgrade: %v", err)
		}
	}
	var rows int
	var id, request string
	if err := db.QueryRow(`SELECT count(*), min(id), min(request_id) FROM skill_use`).Scan(&rows, &id, &request); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || id != "claude-code:u" || request != "claude-code:a" {
		t.Errorf("rows = %d, id = %q, request = %q", rows, id, request)
	}
}
