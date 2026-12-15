// Local store prototype (task 4): load the deduplicated Claude Code requests into
// modernc.org/sqlite and time a group-by query, at real size and at 100x real size.
//
//	go -C prototype/store run .
package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type row struct {
	id, day, model, effort, version string
	in, out, cw, cr                 int64
}

func main() {
	rows := loadClaude()
	fmt.Printf("deduplicated requests: %d\n", len(rows))

	for _, copies := range []int{1, 100} {
		// The scratch DB stays inside the project (the working directory is prototype/store) and is removed below.
		path := fmt.Sprintf("proto-%d.db", copies)
		os.Remove(path)
		db, err := sql.Open("sqlite", path)
		check(err)
		_, err = db.Exec(`CREATE TABLE request (
			id TEXT PRIMARY KEY, day TEXT, model TEXT, effort TEXT, version TEXT,
			input INTEGER, output INTEGER, cache_write INTEGER, cache_read INTEGER)`)
		check(err)

		start := time.Now()
		tx, err := db.Begin()
		check(err)
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO request VALUES (?,?,?,?,?,?,?,?,?)`)
		check(err)
		for c := 0; c < copies; c++ {
			for _, r := range rows {
				_, err := stmt.Exec(fmt.Sprintf("%d:%s", c, r.id), r.day, r.model, r.effort, r.version, r.in, r.out, r.cw, r.cr)
				check(err)
			}
		}
		check(tx.Commit())
		insert := time.Since(start)

		var n int
		check(db.QueryRow(`SELECT count(*) FROM request`).Scan(&n))

		start = time.Now()
		res, err := db.Query(`SELECT day, model, effort, version, count(*), sum(input), sum(output), sum(cache_write), sum(cache_read)
			FROM request GROUP BY day, model, effort, version`)
		check(err)
		groups := 0
		for res.Next() {
			groups++
		}
		res.Close()
		query := time.Since(start)

		start = time.Now()
		res, err = db.Query(`SELECT model, sum(output) FROM request WHERE day >= '2026-12-01' AND effort = 'high' GROUP BY model`)
		check(err)
		for res.Next() {
		}
		res.Close()
		filtered := time.Since(start)

		db.Close()
		info, _ := os.Stat(path)
		fmt.Printf("x%-3d rows=%-7d insert=%-9v group-by 4 dims=%-9v (%d groups) filtered group-by=%-9v file=%d KB\n",
			copies, n, insert.Round(time.Millisecond), query.Round(100*time.Microsecond), groups, filtered.Round(100*time.Microsecond), info.Size()/1024)
		os.Remove(path)
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// loadClaude repeats the dedup rule that prototype/claude/main.go measured: first record per message.id + requestId.
func loadClaude() []row {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".claude", "projects")
	seen := map[string]bool{}
	var rows []row
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		r := bufio.NewReaderSize(f, 1<<20)
		for {
			line, err := r.ReadBytes('\n')
			var rec struct {
				Type, Timestamp, RequestID, Version, Effort string
				Message                                     struct {
					ID, Model string
					Usage     *struct {
						Input      int64 `json:"input_tokens"`
						Output     int64 `json:"output_tokens"`
						CacheWrite int64 `json:"cache_creation_input_tokens"`
						CacheRead  int64 `json:"cache_read_input_tokens"`
					}
				}
			}
			if json.Unmarshal(line, &rec) == nil && rec.Type == "assistant" && rec.Message.Usage != nil && rec.Message.Model != "<synthetic>" {
				key := rec.Message.ID + "|" + rec.RequestID
				if !seen[key] {
					seen[key] = true
					day := "unknown"
					if t, err := time.Parse(time.RFC3339Nano, rec.Timestamp); err == nil {
						day = t.Local().Format("2006-01-02")
					}
					u := rec.Message.Usage
					rows = append(rows, row{key, day, rec.Message.Model, rec.Effort, rec.Version, u.Input, u.Output, u.CacheWrite, u.CacheRead})
				}
			}
			if err == io.EOF || err != nil {
				break
			}
		}
		return nil
	})
	return rows
}
