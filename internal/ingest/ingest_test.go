package ingest

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"session-detective/internal/store"
)

// env is one test's source directories and store, in a directory inside the project.
type env struct {
	t       *testing.T
	dir     string
	storeDB string
	st      *store.Store
	roots   Roots
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("testdata", "run-")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, dir: dir, storeDB: filepath.Join(dir, "store.db")}
	e.roots = Roots{
		ClaudeCode:  filepath.Join(dir, "claude"),
		Codex:       []string{filepath.Join(dir, "codex", "sessions")},
		Antigravity: []string{filepath.Join(dir, "antigravity")},
	}
	e.st, err = store.Open(e.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		e.st.Close()
		os.RemoveAll(dir)
		os.Remove("testdata") // only when it is empty
	})
	return e
}

func (e *env) run() Summary {
	e.t.Helper()
	sum, err := Run(e.st, e.roots)
	if err != nil {
		e.t.Fatal(err)
	}
	if len(sum.Errors) != 0 {
		e.t.Fatalf("errors = %v", sum.Errors)
	}
	return sum
}

// write replaces a file under the test directory. add appends to it.
func (e *env) write(name, content string) string {
	e.t.Helper()
	path := filepath.Join(e.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return path
}

func (e *env) add(name, content string) {
	e.t.Helper()
	f, err := os.OpenFile(filepath.Join(e.dir, name), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		e.t.Fatal(err)
	}
}

// totals reads the store through a connection of its own: row count and the sum of every token column.
func (e *env) totals() (rows int, tokens int64) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.storeDB)
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	err = db.QueryRow(`SELECT count(*), coalesce(sum(coalesce(input_tokens,0) + coalesce(output_tokens,0)
		+ coalesce(cache_write_tokens,0) + coalesce(cache_read_tokens,0)), 0) FROM request`).Scan(&rows, &tokens)
	if err != nil {
		e.t.Fatal(err)
	}
	return rows, tokens
}

func (e *env) query(query string) (n int) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.storeDB)
	if err != nil {
		e.t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(query).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func claudeLine(n int) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":"s1","timestamp":"2026-12-15T02:00:00.000Z","requestId":"req_%d","version":"2.1.346","effort":"high","message":{"id":"msg_%d","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000}}}`, n, n) + "\n"
}

const transcript = "claude/project/s1.jsonl"

func TestIngestingTheSameDataTwiceChangesNothing(t *testing.T) {
	e := newEnv(t)
	// The real, sanitized transcripts of every CLI version: see internal/claudecode/testdata.
	fixtures, err := filepath.Glob("../claudecode/testdata/*.jsonl")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("fixtures = %d, err = %v", len(fixtures), err)
	}
	for _, fixture := range fixtures {
		content, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		e.write("claude/project/"+filepath.Base(fixture), string(content))
	}

	first := e.run()
	rows, tokens := e.totals()
	if first.FilesRead != len(fixtures) || first.RequestsAdded == 0 || first.RequestsAdded != rows {
		t.Fatalf("first run = %+v, rows = %d", first, rows)
	}

	second := e.run()
	rowsAgain, tokensAgain := e.totals()
	if second.FilesRead != 0 || second.RequestsAdded != 0 {
		t.Errorf("second run = %+v, want nothing read and nothing added", second)
	}
	if rowsAgain != rows || tokensAgain != tokens {
		t.Errorf("after the second run: rows = %d, tokens = %d; want %d, %d", rowsAgain, tokensAgain, rows, tokens)
	}
}

func TestIngestReadsOnlyTheNewLinesOfATranscript(t *testing.T) {
	e := newEnv(t)
	path := e.write(transcript, claudeLine(1)+claudeLine(2))
	if sum := e.run(); sum.RequestsAdded != 2 {
		t.Fatalf("first run = %+v, want 2 added", sum)
	}
	mark, _ := e.st.Watermark(path)

	e.add(transcript, "{not json}\n"+claudeLine(3))
	sum := e.run()
	if sum.FilesRead != 1 || sum.RequestsAdded != 1 || sum.Skipped != 1 {
		t.Errorf("second run = %+v, want 1 file, 1 added, 1 skipped", sum)
	}
	// The skipped line is line 3 of the file: the count continues from the watermark.
	if n := e.query(`SELECT line FROM skipped`); n != 3 {
		t.Errorf("skipped line = %d, want 3", n)
	}
	after, _ := e.st.Watermark(path)
	info, _ := os.Stat(path)
	if after.Offset != info.Size() || after.Lines != 4 || after.Offset <= mark.Offset {
		t.Errorf("watermark = %+v, want offset %d and 4 lines", after, info.Size())
	}
}

func TestIngestLeavesALineThatIsStillBeingWritten(t *testing.T) {
	e := newEnv(t)
	line := claudeLine(2)
	e.write(transcript, claudeLine(1)+line[:40])
	if sum := e.run(); sum.RequestsAdded != 1 || sum.Skipped != 0 {
		t.Fatalf("first run = %+v, want 1 added and none skipped", sum)
	}
	if sum := e.run(); sum.FilesRead != 0 {
		t.Errorf("run with only the incomplete line = %+v, want nothing read", sum)
	}
	e.add(transcript, line[40:])
	if sum := e.run(); sum.RequestsAdded != 1 || sum.Skipped != 0 {
		t.Errorf("run after the line was completed = %+v, want 1 added and none skipped", sum)
	}
}

func TestIngestKeepsTheRowsOfADeletedSourceFile(t *testing.T) {
	e := newEnv(t)
	path := e.write(transcript, claudeLine(1)+claudeLine(2))
	e.run()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	e.write("claude/project/s2.jsonl", claudeLine(3))
	if sum := e.run(); sum.RequestsAdded != 1 {
		t.Errorf("run after the delete = %+v, want 1 added", sum)
	}
	if rows, _ := e.totals(); rows != 3 {
		t.Errorf("rows = %d, want 3", rows)
	}
}

func TestIngestReadsAReplacedTranscriptFromItsStart(t *testing.T) {
	e := newEnv(t)
	e.write(transcript, claudeLine(1)+claudeLine(2)+claudeLine(3))
	e.run()
	e.write(transcript, claudeLine(4)) // shorter than the watermark
	if sum := e.run(); sum.RequestsAdded != 1 {
		t.Errorf("run after the replace = %+v, want 1 added", sum)
	}
	if rows, _ := e.totals(); rows != 4 {
		t.Errorf("rows = %d, want 4", rows)
	}
}

func TestIngestCountsARequestThatIsInTwoTranscriptsOnce(t *testing.T) {
	e := newEnv(t)
	e.write("claude/project/a.jsonl", claudeLine(1))
	e.write("claude/project/b.jsonl", claudeLine(1)+claudeLine(2)) // a resumed session copies the history
	if sum := e.run(); sum.RequestsAdded != 2 {
		t.Errorf("run = %+v, want 2 added", sum)
	}
}

func TestIngestReadsTheAgentTypeOfASubagentTranscript(t *testing.T) {
	e := newEnv(t)
	sidechain := func(n int) string {
		return strings.Replace(claudeLine(n), `"type":"assistant"`, `"type":"assistant","isSidechain":true`, 1)
	}
	e.write(transcript, claudeLine(1))
	e.write("claude/project/s1/subagents/agent-a1.jsonl", sidechain(2))
	e.write("claude/project/s1/subagents/agent-a1.meta.json", `{"agentType":"Explore","description":"not read"}`)
	e.write("claude/project/s1/subagents/agent-b2.jsonl", sidechain(3)) // no meta file
	if sum := e.run(); sum.RequestsAdded != 3 || sum.FilesRead != 3 {
		t.Fatalf("run = %+v, want 3 files and 3 added: a .meta.json is no transcript", sum)
	}
	for agent, want := range map[string]int{"= 'main'": 1, "= 'Explore'": 1, "IS NULL": 1} {
		if n := e.query(`SELECT count(*) FROM request WHERE agent ` + agent); n != want {
			t.Errorf("requests with agent %s = %d, want %d", agent, n, want)
		}
	}
}

func TestIngestStoresToolCallsOnce(t *testing.T) {
	e := newEnv(t)
	toolRecord := strings.Replace(claudeLine(1), `"model":`, `"content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{}}],"model":`, 1)
	e.write(transcript, claudeLine(1)+toolRecord)
	e.run()
	e.add(transcript, claudeLine(2))
	e.run()
	if n := e.query(`SELECT count(*) FROM tool_call JOIN request ON request.id = tool_call.request_id WHERE name = 'Bash'`); n != 1 {
		t.Errorf("Bash calls that join a request = %d, want 1", n)
	}
}

func codexTokenCount(total int) string {
	return fmt.Sprintf(`{"timestamp":"2026-12-15T02:00:05.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":%d},"last_token_usage":{"input_tokens":100,"cached_input_tokens":80,"output_tokens":12}}}}`, total) + "\n"
}

func TestIngestReadsAChangedRolloutFileAgainWithoutDuplicates(t *testing.T) {
	e := newEnv(t)
	const rollout = "codex/sessions/2026/12/15/rollout-2026-12-15T02-00-00-t1.jsonl"
	meta := `{"timestamp":"2026-12-15T02:00:00.000Z","type":"session_meta","payload":{"id":"t1","cwd":"C:\\work","cli_version":"0.99.0"}}` + "\n"
	e.write(rollout, meta+codexTokenCount(112))
	e.write("codex/sessions/2026/12/15/notes.jsonl", "{not a rollout file}\n")
	if sum := e.run(); sum.FilesRead != 1 || sum.RequestsAdded != 1 || sum.Skipped != 0 {
		t.Fatalf("first run = %+v, want 1 file and 1 added", sum)
	}
	if sum := e.run(); sum.FilesRead != 0 {
		t.Errorf("run with no change = %+v, want nothing read", sum)
	}
	e.add(rollout, codexTokenCount(224))
	if sum := e.run(); sum.FilesRead != 1 || sum.RequestsAdded != 1 {
		t.Errorf("run after the file grew = %+v, want 1 file and 1 added", sum)
	}
	if rows, tokens := e.totals(); rows != 2 || tokens != 2*(20+80+12) {
		t.Errorf("rows = %d, tokens = %d; want 2, %d", rows, tokens, 2*(20+80+12))
	}
}

// antigravityGen builds a gen_metadata blob: #1.#4 holds #2 input, #3 output and #11 the response ID.
func antigravityGen(responseID string) []byte {
	field := func(number int, payload []byte) []byte {
		out := binary.AppendUvarint(nil, uint64(number)<<3|2)
		return append(binary.AppendUvarint(out, uint64(len(payload))), payload...)
	}
	usage := append([]byte{2 << 3, 50, 3 << 3, 7}, field(11, []byte(responseID))...)
	return field(1, field(4, usage))
}

func TestIngestReadsAChangedConversationDatabaseAgainWithoutDuplicates(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.dir, "antigravity", "conv-1.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB, size INTEGER);
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, metadata BLOB);
		CREATE TABLE trajectory_metadata_blob (id INTEGER PRIMARY KEY, data BLOB)`)
	exec(`INSERT INTO gen_metadata VALUES (0, ?, 0)`, antigravityGen("resp-1"))

	if sum := e.run(); sum.FilesRead != 1 || sum.RequestsAdded != 1 {
		t.Fatalf("first run = %+v, want 1 file and 1 added", sum)
	}
	if sum := e.run(); sum.FilesRead != 0 {
		t.Errorf("run with no change = %+v, want nothing read", sum)
	}
	// Enough new rows to make the database file grow by a page.
	for i := 1; i <= 200; i++ {
		exec(`INSERT INTO gen_metadata VALUES (?, ?, 0)`, i, antigravityGen(fmt.Sprintf("resp-%d", i+1)))
	}
	if sum := e.run(); sum.FilesRead != 1 || sum.RequestsAdded != 200 {
		t.Errorf("run after the database grew = %+v, want 1 file and 200 added", sum)
	}
	if rows, tokens := e.totals(); rows != 201 || tokens != 201*57 {
		t.Errorf("rows = %d, tokens = %d; want 201, %d", rows, tokens, 201*57)
	}
}

func TestIngestWithNoSourceDirectoriesDoesNothing(t *testing.T) {
	e := newEnv(t)
	if sum := e.run(); sum.FilesRead != 0 || sum.RequestsAdded != 0 {
		t.Errorf("run = %+v, want nothing", sum)
	}
}

func TestIngestStoresATypedSkillWhenItsRequestArrives(t *testing.T) {
	e := newEnv(t)
	command := `{"type":"user","uuid":"u1","sessionId":"s1","message":{"role":"user","content":"<command-message>mreq-apply</command-message>\n<command-name>/mreq-apply</command-name>"}}` + "\n"
	uses := `SELECT count(*) FROM skill_use JOIN request ON request.id = skill_use.request_id WHERE name = 'mreq-apply'`

	e.write(transcript, claudeLine(1)+command)
	e.run()
	if n := e.query(uses); n != 0 {
		t.Errorf("uses before the request that answers the command = %d, want 0", n)
	}
	e.add(transcript, claudeLine(2))
	e.run()
	e.add(transcript, claudeLine(3))
	e.run()
	if n := e.query(uses); n != 1 {
		t.Errorf("uses that join a request = %d, want 1", n)
	}
	if rows, _ := e.totals(); rows != 3 {
		t.Errorf("requests = %d, want 3", rows)
	}
}
