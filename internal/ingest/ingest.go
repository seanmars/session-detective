// Package ingest reads the source files of every source into the local store.
//
// It reads only what is new since the last run, and it never changes a source file. A row stays
// in the store when its source file is deleted: Claude Code removes old transcripts.
package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"session-detective/internal/antigravity"
	"session-detective/internal/claudecode"
	"session-detective/internal/codex"
	"session-detective/internal/store"
)

// Roots are the directories that hold the source files. An empty or missing directory is no error.
type Roots struct {
	ClaudeCode  string   // holds <project>/<session>.jsonl
	Codex       []string // each holds YYYY/MM/DD/rollout-*.jsonl
	Antigravity []string // each holds <conversation>.db
}

// DefaultRoots returns the directories the three tools use for the current user.
func DefaultRoots() (Roots, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Roots{}, err
	}
	claude := filepath.Join(home, ".claude")
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		claude = dir
	}
	codexHome := filepath.Join(home, ".codex")
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		codexHome = dir
	}
	return Roots{
		ClaudeCode: filepath.Join(claude, "projects"),
		Codex:      []string{filepath.Join(codexHome, "sessions"), filepath.Join(codexHome, "archived_sessions")},
		Antigravity: []string{
			filepath.Join(home, ".gemini", "antigravity-cli", "conversations"),
			filepath.Join(home, ".gemini", "antigravity", "conversations"),
		},
	}, nil
}

// Summary says what one run did.
type Summary struct {
	FilesRead     int      `json:"filesRead"`     // source files that had something new
	RequestsAdded int      `json:"requestsAdded"` // requests the store did not hold before
	Skipped       int      `json:"skipped"`       // source records left out in this run because they could not be parsed
	Errors        []string `json:"errors"`        // source files that could not be read; the run went on without them
}

// Run ingests everything that is new under roots.
func Run(st *store.Store, roots Roots) (Summary, error) {
	var sum Summary

	// A fixed file order makes a run repeatable: a request that is in two transcripts
	// (a forked or resumed session copies its history) goes to the first of them.
	for _, path := range files(roots.ClaudeCode, func(name string) bool { return strings.HasSuffix(name, ".jsonl") }) {
		if err := ingestClaudeCode(st, path, &sum); err != nil {
			sum.Errors = append(sum.Errors, fmt.Sprintf("%s: %v", path, err))
		}
	}
	for _, root := range roots.Codex {
		isRollout := func(name string) bool {
			return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
		}
		for _, path := range files(root, isRollout) {
			err := ingestWhole(st, path, []string{path}, &sum, func() (parsed, error) {
				f, err := os.Open(path)
				if err != nil {
					return parsed{}, err
				}
				defer f.Close()
				res, err := codex.Parse(f, path)
				return parsed{requests: res.Requests, tools: res.Tools, sessions: res.Sessions, skipped: res.Skipped}, err
			})
			if err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("%s: %v", path, err))
			}
		}
	}
	for _, root := range roots.Antigravity {
		for _, path := range files(root, func(name string) bool { return strings.HasSuffix(name, ".db") }) {
			// SQLite keeps recent writes in the -wal file: a change there is a change of the database.
			err := ingestWhole(st, path, []string{path, path + "-wal"}, &sum, func() (parsed, error) {
				res, err := antigravity.ParseDB(path)
				return parsed{requests: res.Requests, tools: res.Tools, sessions: res.Sessions, skipped: res.Skipped}, err
			})
			if err != nil {
				sum.Errors = append(sum.Errors, fmt.Sprintf("%s: %v", path, err))
			}
		}
	}
	return sum, nil
}

// files returns the files under root that match, sorted by path.
func files(root string, match func(name string) bool) []string {
	var out []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && match(d.Name()) {
			out = append(out, path)
		}
		return nil // an unreadable directory is left out
	})
	slices.Sort(out)
	return out
}

type parsed struct {
	requests []store.Request
	tools    []store.ToolCall
	skills   []store.SkillUse // only Claude Code records the use of a skill
	sessions []store.Session
	skipped  []store.Skipped
}

// save writes what was parsed. The caller sets the watermark after it: when a run stops between
// the two, the next run reads the same data again, and the store keeps each request once.
func save(st *store.Store, p parsed, sum *Summary) error {
	added, err := st.InsertRequests(p.requests)
	if err != nil {
		return err
	}
	if err := st.InsertToolCalls(p.tools); err != nil {
		return err
	}
	if err := st.InsertSkillUses(p.skills); err != nil {
		return err
	}
	if err := st.UpsertSessions(p.sessions); err != nil {
		return err
	}
	if err := st.AddSkipped(p.skipped); err != nil {
		return err
	}
	sum.FilesRead++
	sum.RequestsAdded += added
	sum.Skipped += len(p.skipped)
	return nil
}

// ingestClaudeCode reads the lines of a transcript that were added since the last run.
func ingestClaudeCode(st *store.Store, path string, sum *Summary) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	mark, err := st.Watermark(path)
	if err != nil {
		return err
	}
	if info.Size() == mark.Offset {
		return nil
	}
	if info.Size() < mark.Offset {
		mark = store.Watermark{} // the file was replaced by a shorter one: read it from the start
	}

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(mark.Offset, io.SeekStart); err != nil {
		return err
	}
	res, err := claudecode.Parse(f, path, mark.Lines+1, subagentType(path))
	if err != nil {
		return err
	}
	if res.Lines == 0 {
		return nil // only an incomplete line or an unanswered skill command is new
	}
	if err := save(st, parsed{res.Requests, res.Tools, res.Skills, res.Sessions, res.Skipped}, sum); err != nil {
		return err
	}
	return st.SetWatermark(path, store.Watermark{Offset: mark.Offset + res.Bytes, Lines: mark.Lines + res.Lines})
}

// subagentType returns the agent type of a Claude Code subagent transcript: agent-<id>.jsonl has an
// agent-<id>.meta.json beside it. It returns "" for a session's own transcript, and when there is no such file.
// Only agentType is read: the file's other fields describe the conversation.
func subagentType(transcript string) string {
	if filepath.Base(filepath.Dir(transcript)) != "subagents" {
		return ""
	}
	raw, err := os.ReadFile(strings.TrimSuffix(transcript, ".jsonl") + ".meta.json")
	if err != nil {
		return ""
	}
	var meta struct {
		AgentType string `json:"agentType"`
	}
	if json.Unmarshal(raw, &meta) != nil {
		return ""
	}
	return meta.AgentType
}

// ingestWhole reads a source file again, as a whole, when it or one of its companion files changed.
func ingestWhole(st *store.Store, path string, watch []string, sum *Summary, parse func() (parsed, error)) error {
	var now store.Watermark
	for _, name := range watch {
		info, err := os.Stat(name)
		if err != nil {
			if name == path {
				return err
			}
			continue // a companion file does not have to exist
		}
		now.Size += info.Size()
		now.ModTime = max(now.ModTime, info.ModTime().UnixNano())
	}
	mark, err := st.Watermark(path)
	if err != nil {
		return err
	}
	if mark == now {
		return nil
	}
	p, err := parse()
	if err != nil {
		return err
	}
	if err := save(st, p, sum); err != nil {
		return err
	}
	return st.SetWatermark(path, now)
}
