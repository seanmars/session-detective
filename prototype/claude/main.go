// Feasibility prototype for the Claude Code source (task 1).
// It reads ~/.claude/projects/**/*.jsonl read-only and reports what can be extracted.
//
//	go run prototype/claude/main.go
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type usage struct {
	Input      *int64 `json:"input_tokens"`
	Output     *int64 `json:"output_tokens"`
	CacheWrite *int64 `json:"cache_creation_input_tokens"`
	CacheRead  *int64 `json:"cache_read_input_tokens"`
}

type record struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	RequestID   string `json:"requestId"`
	Version     string `json:"version"`
	Effort      string `json:"effort"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *usage `json:"usage"`
	} `json:"message"`
}

type tokens struct{ in, out, cw, cr int64 }

func (t *tokens) add(u tokens) { t.in += u.in; t.out += u.out; t.cw += u.cw; t.cr += u.cr }

func val(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

type request struct {
	tok      tokens
	day      string
	model    string
	files    map[string]bool
	copies   int
	differed bool
}

func main() {
	home, _ := os.UserHomeDir()
	root := filepath.Join(home, ".claude", "projects")
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		root = filepath.Join(dir, "projects")
	}

	var files, subagentFiles, lines, badLines, assistant, synthetic int
	var hasUsage, hasModel, hasEffort, hasVersion, hasMsgID, hasReqID, hasTimestamp int
	var raw tokens
	types := map[string]int{}
	efforts := map[string]int{}
	versions := map[string]int{}
	requests := map[string]*request{}
	samples := map[string]string{}

	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		files++
		if strings.Contains(filepath.ToSlash(path), "/subagents/") {
			subagentFiles++
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		r := bufio.NewReaderSize(f, 1<<20)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 1 {
				lines++
				var rec record
				if json.Unmarshal(line, &rec) != nil {
					badLines++
				} else {
					types[rec.Type]++
					if rec.Type == "api-request" || rec.Type == "cost-state" {
						if _, ok := samples[rec.Type]; !ok {
							samples[rec.Type] = shape(line)
						}
					}
					if rec.Type == "assistant" {
						if rec.Message.Model == "<synthetic>" {
							synthetic++
						} else {
							assistant++
							if rec.Message.Model != "" {
								hasModel++
							}
							if rec.Effort != "" {
								hasEffort++
							}
							efforts[rec.Effort]++
							if rec.Version != "" {
								hasVersion++
							}
							versions[rec.Version]++
							if rec.Message.ID != "" {
								hasMsgID++
							}
							if rec.RequestID != "" {
								hasReqID++
							}
							if rec.Timestamp != "" {
								hasTimestamp++
							}
							if u := rec.Message.Usage; u != nil {
								hasUsage++
								t := tokens{val(u.Input), val(u.Output), val(u.CacheWrite), val(u.CacheRead)}
								raw.add(t)
								key := rec.Message.ID + "|" + rec.RequestID
								q := requests[key]
								if q == nil {
									q = &request{tok: t, model: rec.Message.Model, day: localDay(rec.Timestamp), files: map[string]bool{}}
									requests[key] = q
								} else if q.tok != t {
									q.differed = true
									// Keep the largest value of each field: a later streaming record holds the final count.
									q.tok = tokens{max(q.tok.in, t.in), max(q.tok.out, t.out), max(q.tok.cw, t.cw), max(q.tok.cr, t.cr)}
								}
								q.copies++
								q.files[path] = true
							}
						}
					}
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				break
			}
		}
		return nil
	})

	var dedup tokens
	var multiCopy, differed, crossFile int
	byDayModel := map[string]*tokens{}
	for _, q := range requests {
		dedup.add(q.tok)
		if q.copies > 1 {
			multiCopy++
		}
		if q.differed {
			differed++
		}
		if len(q.files) > 1 {
			crossFile++
		}
		k := q.day + "  " + q.model
		if byDayModel[k] == nil {
			byDayModel[k] = &tokens{}
		}
		byDayModel[k].add(q.tok)
	}

	fmt.Printf("root: %s\n", root)
	fmt.Printf("files: %d (subagent files: %d), lines: %d, unparsable lines: %d\n", files, subagentFiles, lines, badLines)
	fmt.Printf("assistant records: %d (plus %d <synthetic>, excluded)\n\n", assistant, synthetic)

	fmt.Println("field availability on assistant records:")
	for _, row := range []struct {
		name string
		n    int
	}{{"usage", hasUsage}, {"model", hasModel}, {"effort", hasEffort}, {"version", hasVersion}, {"message.id", hasMsgID}, {"requestId", hasReqID}, {"timestamp", hasTimestamp}} {
		fmt.Printf("  %-11s %6d / %d  (%.1f%%)\n", row.name, row.n, assistant, pct(row.n, assistant))
	}

	fmt.Println("\ntoken totals:               input       output  cache_write    cache_read")
	fmt.Printf("  before dedup       %12d %12d %12d %13d\n", raw.in, raw.out, raw.cw, raw.cr)
	fmt.Printf("  after dedup        %12d %12d %12d %13d\n", dedup.in, dedup.out, dedup.cw, dedup.cr)
	fmt.Printf("unique requests (message.id + requestId): %d\n", len(requests))
	fmt.Printf("  with more than one record: %d\n", multiCopy)
	fmt.Printf("  whose records carry different usage: %d\n", differed)
	fmt.Printf("  that appear in more than one file: %d\n", crossFile)

	fmt.Println("\neffort values:", counts(efforts))
	fmt.Println("version values:", counts(versions))
	fmt.Println("record types:", counts(types))

	fmt.Println("\nlast 12 day/model rows (local time):  input  output  cache_write  cache_read")
	keys := make([]string, 0, len(byDayModel))
	for k := range byDayModel {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys[max(0, len(keys)-12):] {
		t := byDayModel[k]
		fmt.Printf("  %-40s %9d %9d %11d %12d\n", k, t.in, t.out, t.cw, t.cr)
	}

	for _, name := range []string{"api-request", "cost-state"} {
		fmt.Printf("\nshape of first %q record:\n  %s\n", name, samples[name])
	}
}

func localDay(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return "unknown"
	}
	return t.Local().Format("2006-01-02")
}

func pct(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(n) / float64(total)
}

func counts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
	var b strings.Builder
	for i, k := range keys {
		if i == 20 {
			fmt.Fprintf(&b, " ... (%d more)", len(keys)-20)
			break
		}
		if k == "" {
			k = "(empty)"
			fmt.Fprintf(&b, " %s=%d", k, m[""])
			continue
		}
		fmt.Fprintf(&b, " %s=%d", k, m[k])
	}
	return b.String()
}

// shape prints the keys and value types of a record, without its string contents.
func shape(line []byte) string {
	var v any
	if json.Unmarshal(line, &v) != nil {
		return "(unparsable)"
	}
	return describe(v, 0)
}

func describe(v any, depth int) string {
	switch x := v.(type) {
	case map[string]any:
		if depth >= 3 {
			return "{...}"
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+": "+describe(x[k], depth+1))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case []any:
		if len(x) == 0 {
			return "[]"
		}
		return "[" + describe(x[0], depth+1) + fmt.Sprintf(" x%d]", len(x))
	case string:
		return "string"
	case float64:
		return fmt.Sprintf("%v", x)
	case bool:
		return "bool"
	default:
		return "null"
	}
}
