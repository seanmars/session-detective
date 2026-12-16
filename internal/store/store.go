// Package store is the app's local store: one common schema for every source.
//
// The fact table is request, and its grain is one API request. A session is a rollup of its requests.
package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Source names. Each source adapter writes exactly one of them.
const (
	SourceClaudeCode  = "claude-code"
	SourceCodex       = "codex"
	SourceAntigravity = "antigravity"
)

const schema = `
CREATE TABLE IF NOT EXISTS request (
	id                 TEXT PRIMARY KEY, -- deduplication key, prefixed with the source
	source             TEXT NOT NULL,
	session_id         TEXT NOT NULL,    -- the parent session, also for a subagent's request
	is_subagent        INTEGER NOT NULL,
	ts                 INTEGER,          -- unix seconds, UTC
	day                TEXT,             -- local date of ts, YYYY-MM-DD
	model              TEXT,
	effort             TEXT,
	cli_version        TEXT,
	input_tokens       INTEGER,
	output_tokens      INTEGER,
	cache_write_tokens INTEGER,
	cache_read_tokens  INTEGER,
	agent              TEXT              -- "main", or the agent type of a subagent
);
CREATE INDEX IF NOT EXISTS request_session ON request (session_id);

CREATE TABLE IF NOT EXISTS session (
	id      TEXT PRIMARY KEY, -- prefixed with the source
	source  TEXT NOT NULL,
	project TEXT,             -- working directory
	title   TEXT
);

-- One row per tool call. A request makes none, one or several.
CREATE TABLE IF NOT EXISTS tool_call (
	id         TEXT PRIMARY KEY, -- prefixed with the source
	request_id TEXT NOT NULL,    -- request.id of the request that made the call
	name       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tool_call_request ON tool_call (request_id);
CREATE INDEX IF NOT EXISTS tool_call_name ON tool_call (name);

-- One row per use of a skill. A request uses a skill when it calls the Skill tool,
-- or when it is the first request after the user typed the skill's command.
CREATE TABLE IF NOT EXISTS skill_use (
	id         TEXT PRIMARY KEY, -- prefixed with the source
	request_id TEXT NOT NULL,    -- request.id of the request that used the skill
	name       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS skill_use_request ON skill_use (request_id);
CREATE INDEX IF NOT EXISTS skill_use_name ON skill_use (name);

CREATE TABLE IF NOT EXISTS skipped (
	source TEXT NOT NULL,
	path   TEXT NOT NULL,
	line   INTEGER NOT NULL, -- 1-based line of a JSONL file, or the row index of a database source
	reason TEXT NOT NULL,
	PRIMARY KEY (source, path, line)
);

CREATE TABLE IF NOT EXISTS watermark (
	path     TEXT PRIMARY KEY, -- a source file
	offset   INTEGER NOT NULL, -- bytes already ingested, for a file that is read in parts
	lines    INTEGER NOT NULL, -- lines already ingested
	size     INTEGER NOT NULL, -- size and modification time when the file was last ingested,
	mod_time INTEGER NOT NULL  -- for a file that is read as a whole
);
`

// Request is one API request. A field the source does not have stays invalid and is stored as NULL.
type Request struct {
	ID         string // unique within Source
	Source     string
	SessionID  string // unique within Source; the parent session for a subagent's request
	IsSubagent bool
	Time       time.Time // zero when unknown
	Model      sql.NullString
	Effort     sql.NullString
	CLIVersion sql.NullString
	Input      sql.NullInt64
	Output     sql.NullInt64
	CacheWrite sql.NullInt64
	CacheRead  sql.NullInt64
	Agent      sql.NullString // AgentMain, or the agent type of a subagent
}

// AgentMain is the agent of a request that the session itself made, not one of its subagents.
const AgentMain = "main"

// Session describes one session, thread or conversation.
type Session struct {
	ID      string // unique within Source
	Source  string
	Project sql.NullString
	Title   sql.NullString
}

// ToolCall is one call of a tool, made by a request.
type ToolCall struct {
	ID        string // unique within Source
	Source    string
	RequestID string // Request.ID of the request that made the call
	Name      string
}

// SkillUse is one use of a skill, by a request.
type SkillUse struct {
	ID        string // unique within Source
	Source    string
	RequestID string // Request.ID of the request that used the skill
	Name      string
}

// Skipped is one source record that an adapter could not parse and left out.
type Skipped struct {
	Source string
	Path   string
	Line   int
	Reason string
}

type Store struct {
	db *sql.DB
}

// Open opens the store at path and creates the schema when it is missing.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// One connection: the app is the only writer, and an in-memory database exists per connection.
	db.SetMaxOpenConns(1)
	if err := setUp(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// setUp creates the schema, and upgrades a store that an older version of the app made.
func setUp(db *sql.DB) error {
	// A store from before tool calls or skill uses were recorded has requests and not both of their tables.
	var beforeCalls bool
	err := db.QueryRow(`SELECT (SELECT count(*) FROM sqlite_master WHERE name = 'request') > 0
		AND (SELECT count(*) FROM sqlite_master WHERE name IN ('tool_call', 'skill_use')) < 2`).Scan(&beforeCalls)
	if err != nil {
		return err
	}
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	if err := addAgentColumn(db); err != nil {
		return fmt.Errorf("upgrade schema: %w", err)
	}
	if beforeCalls {
		// The next ingest reads every source file again and finds the tool calls and the skill uses in it.
		if _, err := db.Exec(`DELETE FROM watermark`); err != nil {
			return fmt.Errorf("upgrade schema: %w", err)
		}
	}
	return nil
}

// addAgentColumn upgrades a store made before requests had an agent. It clears the watermarks, so the
// next ingest reads every source file again and fills in the agent of the requests it finds there.
// A request whose source file is gone keeps no agent.
func addAgentColumn(db *sql.DB) error {
	var has bool
	err := db.QueryRow(`SELECT count(*) > 0 FROM pragma_table_info('request') WHERE name = 'agent'`).Scan(&has)
	if err != nil || has {
		return err
	}
	_, err = db.Exec(`ALTER TABLE request ADD COLUMN agent TEXT; DELETE FROM watermark`)
	return err
}

func (s *Store) Close() error { return s.db.Close() }

// InsertRequests adds the requests that the store does not hold yet and returns how many it added.
// A request whose ID is already stored is left as it is, so ingesting the same data twice changes nothing.
func (s *Store) InsertRequests(requests []Request) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO request VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	// Only for a store that was upgraded: a request stored before it had an agent gets one.
	fill, err := tx.Prepare(`UPDATE request SET agent = ? WHERE id = ? AND agent IS NULL`)
	if err != nil {
		return 0, err
	}
	defer fill.Close()

	added := 0
	for _, r := range requests {
		var ts sql.NullInt64
		var day sql.NullString
		if !r.Time.IsZero() {
			ts = sql.NullInt64{Int64: r.Time.Unix(), Valid: true}
			day = sql.NullString{String: r.Time.Local().Format("2006-01-02"), Valid: true}
		}
		res, err := stmt.Exec(key(r.Source, r.ID), r.Source, key(r.Source, r.SessionID), r.IsSubagent, ts, day,
			r.Model, r.Effort, r.CLIVersion, r.Input, r.Output, r.CacheWrite, r.CacheRead, r.Agent)
		if err != nil {
			return 0, fmt.Errorf("insert request %s: %w", r.ID, err)
		}
		n, _ := res.RowsAffected()
		added += int(n)
		if n == 0 && r.Agent.Valid {
			if _, err := fill.Exec(r.Agent, key(r.Source, r.ID)); err != nil {
				return 0, fmt.Errorf("set agent of request %s: %w", r.ID, err)
			}
		}
	}
	return added, tx.Commit()
}

// sessionConflict is what happens to a session that is stored already: a later value replaces
// an earlier one, but never with NULL.
const sessionConflict = `ON CONFLICT (id) DO UPDATE SET
	project = coalesce(excluded.project, session.project),
	title   = coalesce(excluded.title, session.title)`

// UpsertSessions stores the sessions. A later value replaces an earlier one, but never with NULL.
func (s *Store) UpsertSessions(sessions []Session) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO session VALUES (?,?,?,?) ` + sessionConflict)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, sess := range sessions {
		if _, err := stmt.Exec(key(sess.Source, sess.ID), sess.Source, sess.Project, sess.Title); err != nil {
			return fmt.Errorf("upsert session %s: %w", sess.ID, err)
		}
	}
	return tx.Commit()
}

// InsertToolCalls adds the tool calls that the store does not hold yet.
func (s *Store) InsertToolCalls(calls []ToolCall) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO tool_call VALUES (?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, c := range calls {
		if _, err := stmt.Exec(key(c.Source, c.ID), key(c.Source, c.RequestID), c.Name); err != nil {
			return fmt.Errorf("insert tool call %s: %w", c.ID, err)
		}
	}
	return tx.Commit()
}

// InsertSkillUses adds the skill uses that the store does not hold yet.
func (s *Store) InsertSkillUses(uses []SkillUse) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO skill_use VALUES (?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, u := range uses {
		if _, err := stmt.Exec(key(u.Source, u.ID), key(u.Source, u.RequestID), u.Name); err != nil {
			return fmt.Errorf("insert skill use %s: %w", u.ID, err)
		}
	}
	return tx.Commit()
}

// AddSkipped records the skipped source records. The same record is stored once.
func (s *Store) AddSkipped(skipped []Skipped) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO skipped VALUES (?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, sk := range skipped {
		if _, err := stmt.Exec(sk.Source, sk.Path, sk.Line, sk.Reason); err != nil {
			return fmt.Errorf("add skipped %s:%d: %w", sk.Path, sk.Line, err)
		}
	}
	return tx.Commit()
}

// Watermark says how far a source file has been ingested.
type Watermark struct {
	Offset  int64
	Lines   int
	Size    int64
	ModTime int64 // unix nanoseconds
}

// Watermark returns the watermark of a source file. It is the zero value for a file never ingested.
func (s *Store) Watermark(path string) (Watermark, error) {
	var w Watermark
	err := s.db.QueryRow(`SELECT offset, lines, size, mod_time FROM watermark WHERE path = ?`, path).
		Scan(&w.Offset, &w.Lines, &w.Size, &w.ModTime)
	if err == sql.ErrNoRows {
		return Watermark{}, nil
	}
	return w, err
}

func (s *Store) SetWatermark(path string, w Watermark) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO watermark VALUES (?,?,?,?,?)`, path, w.Offset, w.Lines, w.Size, w.ModTime)
	return err
}

// key makes an ID unique across sources.
func key(source, id string) string { return source + ":" + id }
