package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// transferDir is a directory for export files, inside the project.
func transferDir(t *testing.T) string {
	t.Helper()
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("testdata", "transfer-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.RemoveAll(dir)
		os.Remove("testdata") // only when it is empty
	})
	return dir
}

// seedTransfer is seedSkills with tool calls, and with the state of one computer that must not travel.
func seedTransfer(t *testing.T) *Store {
	t.Helper()
	s := seedSkills(t)
	err := s.InsertToolCalls([]ToolCall{
		{ID: "1", Source: SourceClaudeCode, RequestID: "a", Name: "Bash"},
		{ID: "2", Source: SourceClaudeCode, RequestID: "f", Name: "Read"},
		{ID: "3", Source: SourceAntigravity, RequestID: "d", Name: "run_command"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetWatermark("a.jsonl", Watermark{Offset: 7, Lines: 1}); err != nil {
		t.Fatal(err)
	}
	return s
}

// exported writes the export file of s and returns its path.
func exported(t *testing.T, s *Store) string {
	t.Helper()
	path := filepath.Join(transferDir(t), "export.sqlite")
	if err := s.Export(path); err != nil {
		t.Fatal(err)
	}
	return path
}

// rowCounts returns the number of rows of every table of the database.
func rowCounts(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range []string{"request", "session", "tool_call", "skill_use", "skipped", "watermark"} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		counts[table] = n
	}
	return counts
}

// answers is everything the app shows of a store.
func answers(t *testing.T, s *Store) map[string]any {
	t.Helper()
	out := map[string]any{}
	keep := func(name string, value any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = value
	}
	totals, err := s.Totals(Filter{})
	keep("totals", totals, err)
	for dimension := range dimensions {
		rows, err := s.Breakdown(Filter{}, dimension)
		keep("breakdown "+dimension, rows, err)
	}
	tools, err := s.Tools(Filter{})
	keep("tools", tools, err)
	skills, err := s.Skills(Filter{})
	keep("skills", skills, err)
	sessions, err := s.Sessions(Filter{})
	keep("sessions", sessions, err)
	for _, session := range sessions {
		detail, err := s.SessionDetail(session.ID)
		keep("detail "+session.ID, detail, err)
	}
	return out
}

func TestExportWritesOnlyTheSessionData(t *testing.T) {
	s := seedTransfer(t)
	path := exported(t, s)
	// A second export replaces the file.
	if err := s.Export(path); err != nil {
		t.Fatal(err)
	}

	file, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var tables string
	if err := file.QueryRow(`SELECT group_concat(name) FROM (SELECT name FROM sqlite_master ORDER BY name)`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != "request,session,skill_use,tool_call" {
		t.Errorf("the file holds %s; want only the four tables of session data", tables)
	}
	want := rowCounts(t, s.db)
	for _, table := range transferTables {
		var n int
		if err := file.QueryRow(`SELECT count(*) FROM ` + table.name).Scan(&n); err != nil || n != want[table.name] || n == 0 {
			t.Errorf("%s: %d rows, err = %v; want %d", table.name, n, err, want[table.name])
		}
	}
	var applicationID, version int
	file.QueryRow(`PRAGMA application_id`).Scan(&applicationID)
	file.QueryRow(`PRAGMA user_version`).Scan(&version)
	if applicationID != exportApplicationID || version != exportVersion {
		t.Errorf("application_id = %d, user_version = %d; want %d, %d", applicationID, version, exportApplicationID, exportVersion)
	}
}

func TestImportIntoAnEmptyStoreGivesTheSameAnswers(t *testing.T) {
	a := seedTransfer(t)
	path := exported(t, a)

	b := open(t)
	added, err := b.Import(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := rowCounts(t, a.db)["request"]; added != want {
		t.Errorf("added = %d, want %d", added, want)
	}
	want, got := answers(t, a), answers(t, b)
	for name := range want {
		if !reflect.DeepEqual(got[name], want[name]) {
			t.Errorf("%s = %+v\nwant %+v", name, got[name], want[name])
		}
	}
	if len(got) != len(want) {
		t.Errorf("answers = %d, want %d", len(got), len(want))
	}
}

func TestImportingTheSameFileTwiceChangesNothing(t *testing.T) {
	path := exported(t, seedTransfer(t))
	b := open(t)
	if _, err := b.Import(path); err != nil {
		t.Fatal(err)
	}
	before, shown := rowCounts(t, b.db), answers(t, b)

	added, err := b.Import(path)
	if err != nil || added != 0 {
		t.Errorf("second import: added = %d, err = %v; want 0, nil", added, err)
	}
	if after := rowCounts(t, b.db); !reflect.DeepEqual(after, before) {
		t.Errorf("rows = %v\nwant %v", after, before)
	}
	if !reflect.DeepEqual(answers(t, b), shown) {
		t.Error("the second import changed what the store shows")
	}
}

func TestImportAddsOnlyWhatTheStoreDoesNotHold(t *testing.T) {
	a := seedTransfer(t)
	path := exported(t, a)

	// b holds a part of a, and one request, one tool call and one session of its own.
	b := seedSessions(t)
	if _, err := b.InsertRequests([]Request{{ID: "own", Source: SourceCodex, SessionID: "x1", Time: day(5), Output: num(5)}}); err != nil {
		t.Fatal(err)
	}
	if err := b.InsertToolCalls([]ToolCall{
		{ID: "1", Source: SourceClaudeCode, RequestID: "a", Name: "Bash"}, // also in a
		{ID: "own", Source: SourceCodex, RequestID: "own", Name: "shell"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.UpsertSessions([]Session{{ID: "x1", Source: SourceCodex, Title: str("only here")}}); err != nil {
		t.Fatal(err)
	}
	if err := b.SetWatermark("b.jsonl", Watermark{Offset: 9}); err != nil {
		t.Fatal(err)
	}
	if err := b.AddSkipped([]Skipped{{Source: SourceCodex, Path: "b.jsonl", Line: 1, Reason: "r"}}); err != nil {
		t.Fatal(err)
	}
	local := rowCounts(t, b.db)

	added, err := b.Import(path)
	if err != nil || added != 0 {
		t.Fatalf("added = %d, err = %v; want 0: b already holds every request of a", added, err)
	}
	inFile := rowCounts(t, a.db)
	want := map[string]int{
		"request":   inFile["request"] + 1,
		"session":   inFile["session"] + 1,
		"tool_call": inFile["tool_call"] + 1,
		"skill_use": inFile["skill_use"],
		"skipped":   local["skipped"], // the state of this computer stays as it was
		"watermark": local["watermark"],
	}
	if got := rowCounts(t, b.db); !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %v\nwant %v", got, want)
	}
	if w, _ := b.Watermark("a.jsonl"); w != (Watermark{}) {
		t.Errorf("watermark of a.jsonl = %+v; a watermark must not travel", w)
	}
}

func TestImportGivesASessionTheValuesOfTheFile(t *testing.T) {
	a := open(t)
	err := a.UpsertSessions([]Session{
		{ID: "s1", Source: SourceClaudeCode, Project: str(`C:\file`), Title: str("from the file")},
		{ID: "s2", Source: SourceClaudeCode},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := exported(t, a)

	b := open(t)
	err = b.UpsertSessions([]Session{
		{ID: "s1", Source: SourceClaudeCode, Project: str(`C:\store`), Title: str("from the store")},
		{ID: "s2", Source: SourceClaudeCode, Title: str("kept")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Import(path); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"claude-code:s1": `C:\file|from the file`, "claude-code:s2": "|kept"} {
		var got string
		if err := b.db.QueryRow(`SELECT coalesce(project, '') || '|' || coalesce(title, '') FROM session WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, err = %v; want %q", id, got, err, want)
		}
	}
}

func TestImportRefusesAFileItCannotTrustAndLeavesTheStoreAsItWas(t *testing.T) {
	good := exported(t, seedTransfer(t))
	dir := filepath.Dir(good)
	// changed makes a copy of the good file and runs a statement in it.
	changed := func(name, statement string) string {
		t.Helper()
		raw, err := os.ReadFile(good)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		file, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.Exec(statement); err != nil {
			t.Fatal(err)
		}
		return path
	}
	text := filepath.Join(dir, "text.sqlite")
	if err := os.WriteFile(text, []byte("this is no database, and it is longer than a SQLite header of 100 bytes, so that the header check reads all of it"), 0o644); err != nil {
		t.Fatal(err)
	}
	wholeStore := filepath.Join(dir, "store.db")
	other, err := Open(wholeStore)
	if err != nil {
		t.Fatal(err)
	}
	other.Close()

	// b holds no request of the file: a refused import that had added some would show.
	b := open(t)
	if _, err := b.InsertRequests([]Request{{ID: "own", Source: SourceCodex, SessionID: "x1", Time: day(5), Output: num(5)}}); err != nil {
		t.Fatal(err)
	}
	before := rowCounts(t, b.db)
	for name, path := range map[string]string{
		"a missing file":             filepath.Join(dir, "missing.sqlite"),
		"a file that is no database": text,
		"a store, not an export":     wholeStore,
		"another application's file": changed("other-app.sqlite", `PRAGMA application_id = 7`),
		"a newer version":            changed("newer.sqlite", fmt.Sprintf(`PRAGMA user_version = %d`, exportVersion+1)),
		"no version":                 changed("unversioned.sqlite", `PRAGMA user_version = 0`),
		"a missing column":           changed("column.sqlite", `ALTER TABLE tool_call DROP COLUMN name`),
		"a missing table":            changed("table.sqlite", `DROP TABLE skill_use`),
		"a view in place of a table": changed("view.sqlite", `ALTER TABLE tool_call RENAME TO hidden; CREATE VIEW tool_call AS SELECT id, request_id, name FROM hidden`),
		// The requests of this file are added before its session is refused: they must be taken back.
		"a row the store refuses": changed("null.sqlite", `INSERT INTO session (id) VALUES ('x')`),
	} {
		added, err := b.Import(path)
		if err == nil || added != 0 {
			t.Errorf("%s: added = %d, err = %v; want 0 and an error", name, added, err)
		}
		if after := rowCounts(t, b.db); !reflect.DeepEqual(after, before) {
			t.Errorf("%s: rows = %v\nwant %v", name, after, before)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "missing.sqlite")); err == nil {
		t.Error("importing a missing file must not create it")
	}
	// The store still works, and a good file is imported after the refused ones.
	if added, err := b.Import(good); err != nil || added != 7 {
		t.Errorf("the good file: added = %d, err = %v; want 7, nil", added, err)
	}
}
