package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// Unknown is the key of the rows whose dimension value is NULL: the source does not have it.
const Unknown = "(unknown)"

// dimensions maps a dimension name to its column in request.
var dimensions = map[string]string{
	"day":        "day",
	"source":     "source",
	"model":      "model",
	"effort":     "effort",
	"cliVersion": "cli_version",
	"agent":      "agent",
}

// Filter is the filter state that all charts share. An empty field does not filter.
type Filter struct {
	From        string   `json:"from"` // first local day, YYYY-MM-DD
	To          string   `json:"to"`   // last local day, inclusive
	Sources     []string `json:"sources"`
	Models      []string `json:"models"`
	Efforts     []string `json:"efforts"`
	CLIVersions []string `json:"cliVersions"`
	Agents      []string `json:"agents"`
	Tools       []string `json:"tools"` // keeps the requests that called one of these tools
}

// Measures are the numbers that are summed over requests.
type Measures struct {
	Requests   int64 `json:"requests"`
	Sessions   int64 `json:"sessions"`
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheWrite int64 `json:"cacheWrite"`
	CacheRead  int64 `json:"cacheRead"`
}

// Row is the measures of one value of a dimension.
type Row struct {
	Key string `json:"key"`
	Measures
}

const measureColumns = `count(*), count(DISTINCT session_id),
	coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0),
	coalesce(sum(cache_write_tokens), 0), coalesce(sum(cache_read_tokens), 0)`

// where builds the WHERE clause of a filter.
func (f Filter) where() (string, []any) {
	var conds []string
	var args []any
	if f.From != "" {
		conds = append(conds, "day >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		conds = append(conds, "day <= ?")
		args = append(args, f.To)
	}
	in := func(column string, values []string) {
		if len(values) == 0 {
			return
		}
		var alts []string
		var marks []string
		for _, v := range values {
			if v == Unknown {
				alts = append(alts, column+" IS NULL")
				continue
			}
			marks = append(marks, "?")
			args = append(args, v)
		}
		if len(marks) > 0 {
			alts = append(alts, column+" IN ("+strings.Join(marks, ",")+")")
		}
		conds = append(conds, "("+strings.Join(alts, " OR ")+")")
	}
	in("source", f.Sources)
	in("model", f.Models)
	in("effort", f.Efforts)
	in("cli_version", f.CLIVersions)
	in("agent", f.Agents)
	if len(f.Tools) > 0 {
		marks := make([]string, len(f.Tools))
		for i, name := range f.Tools {
			marks[i] = "?"
			args = append(args, name)
		}
		conds = append(conds, "request.id IN (SELECT request_id FROM tool_call WHERE name IN ("+strings.Join(marks, ",")+"))")
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// Breakdown returns the measures of the filtered requests for each value of a dimension:
// "day", "source", "model", "effort", "cliVersion" or "agent". The rows are sorted by key.
func (s *Store) Breakdown(f Filter, dimension string) ([]Row, error) {
	column, ok := dimensions[dimension]
	if !ok {
		return nil, fmt.Errorf("unknown dimension %q", dimension)
	}
	where, args := f.where()
	rows, err := s.db.Query(`SELECT coalesce(`+column+`, ?), `+measureColumns+` FROM request`+where+` GROUP BY 1 ORDER BY 1`,
		append([]any{Unknown}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Row{}
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Key, &r.Requests, &r.Sessions, &r.Input, &r.Output, &r.CacheWrite, &r.CacheRead); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Totals returns the measures of all the filtered requests.
func (s *Store) Totals(f Filter) (Measures, error) {
	where, args := f.where()
	var m Measures
	err := s.db.QueryRow(`SELECT `+measureColumns+` FROM request`+where, args...).
		Scan(&m.Requests, &m.Sessions, &m.Input, &m.Output, &m.CacheWrite, &m.CacheRead)
	return m, err
}

// SkippedCount returns how many source records were left out because they could not be parsed.
func (s *Store) SkippedCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM skipped`).Scan(&n)
	return n, err
}

// SessionRow is one session with the measures of its filtered requests, its subagents' requests included.
type SessionRow struct {
	ID               string `json:"id"`
	Source           string `json:"source"`
	Project          string `json:"project"`
	Title            string `json:"title"`
	First            int64  `json:"first"` // unix seconds of the first and the last request; 0 when unknown
	Last             int64  `json:"last"`
	SubagentRequests int64  `json:"subagentRequests"`
	Measures
}

// MaxSessions is the largest number of sessions that Sessions returns.
const MaxSessions = 500

// Sessions returns the sessions that have a filtered request, the most recently active first.
func (s *Store) Sessions(f Filter) ([]SessionRow, error) {
	where, args := f.where()
	// The join brings in only columns whose names are not in request: the filter's column names stay unambiguous.
	rows, err := s.db.Query(`SELECT session_id, source, coalesce(project, ''), coalesce(title, ''),
			coalesce(min(ts), 0), coalesce(max(ts), 0), sum(is_subagent), `+measureColumns+`
		FROM request LEFT JOIN (SELECT id AS sid, project, title FROM session) ON sid = session_id`+where+`
		GROUP BY session_id ORDER BY max(ts) DESC, session_id LIMIT ?`, append(args, MaxSessions)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []SessionRow{}
	for rows.Next() {
		var r SessionRow
		if err := rows.Scan(&r.ID, &r.Source, &r.Project, &r.Title, &r.First, &r.Last, &r.SubagentRequests,
			&r.Requests, &r.Sessions, &r.Input, &r.Output, &r.CacheWrite, &r.CacheRead); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DetailRow is the usage of one combination of agent, model, effort and CLI version inside a session.
type DetailRow struct {
	Agent      string `json:"agent"`
	Model      string `json:"model"`
	Effort     string `json:"effort"`
	CLIVersion string `json:"cliVersion"`
	IsSubagent bool   `json:"isSubagent"`
	Measures
}

// ToolRow is how often one tool was called.
type ToolRow struct {
	Key      string `json:"key"` // the tool's name
	Calls    int64  `json:"calls"`
	Sessions int64  `json:"sessions"` // sessions that called it at least once
}

const toolColumns = `name, count(*), count(DISTINCT session_id)
	FROM tool_call JOIN request ON request.id = tool_call.request_id`

func scanTools(rows *sql.Rows) ([]ToolRow, error) {
	defer rows.Close()
	out := []ToolRow{}
	for rows.Next() {
		var r ToolRow
		if err := rows.Scan(&r.Key, &r.Calls, &r.Sessions); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Tools returns how often each tool was called by the filtered requests, the most called first.
func (s *Store) Tools(f Filter) ([]ToolRow, error) {
	where, args := f.where()
	rows, err := s.db.Query(`SELECT `+toolColumns+where+` GROUP BY name ORDER BY 2 DESC, 1`, args...)
	if err != nil {
		return nil, err
	}
	return scanTools(rows)
}

// SessionDetail is the usage of one whole session.
type SessionDetail struct {
	Self          Measures    `json:"self"`          // the session's own requests
	WithSubagents Measures    `json:"withSubagents"` // its subagents' requests included
	Rows          []DetailRow `json:"rows"`
	Tools         []ToolRow   `json:"tools"` // by the session and its subagents
}

// SessionDetail returns the usage of the session with the ID that Sessions gave.
func (s *Store) SessionDetail(id string) (SessionDetail, error) {
	detail := SessionDetail{Rows: []DetailRow{}, Tools: []ToolRow{}}
	// The session's own requests first, then each subagent's.
	rows, err := s.db.Query(`SELECT coalesce(agent, ?), coalesce(model, ?), coalesce(effort, ?), coalesce(cli_version, ?), is_subagent, `+measureColumns+`
		FROM request WHERE session_id = ? GROUP BY 1, 2, 3, 4, 5 ORDER BY 5, 1, 2, 3, 4`, Unknown, Unknown, Unknown, Unknown, id)
	if err != nil {
		return detail, err
	}
	defer rows.Close()

	for rows.Next() {
		var r DetailRow
		if err := rows.Scan(&r.Agent, &r.Model, &r.Effort, &r.CLIVersion, &r.IsSubagent,
			&r.Requests, &r.Sessions, &r.Input, &r.Output, &r.CacheWrite, &r.CacheRead); err != nil {
			return detail, err
		}
		detail.Rows = append(detail.Rows, r)
		detail.WithSubagents.add(r.Measures)
		if !r.IsSubagent {
			detail.Self.add(r.Measures)
		}
	}
	if err := rows.Err(); err != nil {
		return detail, err
	}

	tools, err := s.db.Query(`SELECT `+toolColumns+` WHERE session_id = ? GROUP BY name ORDER BY 2 DESC, 1`, id)
	if err != nil {
		return detail, err
	}
	detail.Tools, err = scanTools(tools)
	return detail, err
}

// add sums the measures of another part of the same session.
func (m *Measures) add(part Measures) {
	m.Sessions = 1
	m.Requests += part.Requests
	m.Input += part.Input
	m.Output += part.Output
	m.CacheWrite += part.CacheWrite
	m.CacheRead += part.CacheRead
}
