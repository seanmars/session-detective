package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// An export file is a SQLite database that holds the tables of transferTables and nothing else.
// The two numbers in its header say that this app made it, and in which form.
const (
	exportApplicationID = 0x53444558 // "SDEX"
	exportVersion       = 1
)

// transferTables are the tables that hold the session data, each with its columns as schema gives them.
// The watermarks and the skipped records are about the source files of one computer: they stay in the store.
var transferTables = []struct{ name, columns string }{
	{"request", "id, source, session_id, is_subagent, ts, day, model, effort, cli_version, input_tokens, output_tokens, cache_write_tokens, cache_read_tokens, agent"},
	{"session", "id, source, project, title"},
	{"tool_call", "id, request_id, name"},
	{"skill_use", "id, request_id, name"},
}

// attach opens the database file at path beside the store, as "transfer". The caller calls the
// returned function when it is done with the file.
func (s *Store) attach(path string) (func(), error) {
	if _, err := s.db.Exec(`ATTACH DATABASE ? AS transfer`, path); err != nil {
		return nil, err
	}
	return func() { s.db.Exec(`DETACH DATABASE transfer`) }, nil
}

// Export writes the session data to a new export file at path. It replaces a file that is there.
// The file holds the data of one moment: a write to the store waits until the export is done.
func (s *Store) Export(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err := s.export(path)
	if err != nil {
		os.Remove(path) // no half-written file stays behind
	}
	return err
}

func (s *Store) export(path string) error {
	detach, err := s.attach(path)
	if err != nil {
		return err
	}
	defer detach()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, t := range transferTables {
		if _, err := tx.Exec(`CREATE TABLE transfer.` + t.name + ` AS SELECT ` + t.columns + ` FROM main.` + t.name); err != nil {
			return fmt.Errorf("export %s: %w", t.name, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA transfer.application_id = %d; PRAGMA transfer.user_version = %d`,
		exportApplicationID, exportVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// Import adds the session data of the export file at path to the store, and returns how many requests
// it added. A row the store already holds stays as it is, so importing the same file twice changes
// nothing. A session that is in both gets the file's project and title, where the file has one.
//
// The file is not trusted: Import checks it first, and it reads rows from it and runs nothing in it.
// When Import returns an error, the store is as it was.
func (s *Store) Import(path string) (int, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err // attaching a file that is not there would make an empty one
	}
	detach, err := s.attach(path)
	if err != nil {
		return 0, err
	}
	defer detach()
	if err := checkExportFile(s.db); err != nil {
		return 0, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	added := 0
	for _, t := range transferTables {
		insert, onConflict := `INSERT OR IGNORE`, ``
		if t.name == "session" {
			insert, onConflict = `INSERT`, ` WHERE true `+sessionConflict // WHERE separates the SELECT from ON CONFLICT
		}
		res, err := tx.Exec(insert + ` INTO main.` + t.name + ` (` + t.columns + `) SELECT ` + t.columns + ` FROM transfer.` + t.name + onConflict)
		if err != nil {
			return 0, fmt.Errorf("import %s: %w", t.name, err)
		}
		if t.name == "request" {
			n, _ := res.RowsAffected()
			added = int(n)
		}
	}
	return added, tx.Commit()
}

var errNotAnExport = errors.New("the file is not a Session Detective export")

// checkExportFile says whether the attached file is an export file that this version of the app can read.
func checkExportFile(db *sql.DB) error {
	var applicationID, version int
	if err := db.QueryRow(`PRAGMA transfer.application_id`).Scan(&applicationID); err != nil {
		return errNotAnExport // not a SQLite database
	}
	if err := db.QueryRow(`PRAGMA transfer.user_version`).Scan(&version); err != nil || applicationID != exportApplicationID || version < 1 {
		return errNotAnExport
	}
	if version > exportVersion {
		return errors.New("the export was made by a newer version of Session Detective")
	}
	for _, t := range transferTables {
		// A view has columns too, and reading it would run the SELECT that the file gives for it.
		var isTable bool
		err := db.QueryRow(`SELECT count(*) = 1 FROM transfer.sqlite_master WHERE type = 'table' AND name = ?`, t.name).Scan(&isTable)
		if err != nil {
			return err
		}
		if !isTable {
			return fmt.Errorf("the export is damaged: it has no table %s", t.name)
		}
		var columns int
		err = db.QueryRow(`SELECT count(*) FROM pragma_table_info(?, 'transfer') WHERE instr(?, ', ' || name || ',') > 0`,
			t.name, ", "+t.columns+",").Scan(&columns)
		if err != nil {
			return err
		}
		if columns != strings.Count(t.columns, ",")+1 {
			return fmt.Errorf("the export is damaged: table %s does not have every column", t.name)
		}
	}
	return nil
}
