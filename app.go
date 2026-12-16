package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"session-detective/internal/ingest"
	"session-detective/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// App is the Wails service whose methods the frontend calls through the bindings.
type App struct {
	st      *store.Store
	openErr error // why the store could not be opened; every method returns it

	refresh sync.Mutex // one ingest at a time: two at once read the same source files
}

func NewApp() *App {
	return &App{}
}

// ServiceStartup opens the app's own store. The sources are never written to.
// A store that cannot be opened does not stop the app: every method returns the error.
func (a *App) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	a.st, a.openErr = openStore()
	return nil
}

func (a *App) ServiceShutdown() error {
	if a.st != nil {
		return a.st.Close()
	}
	return nil
}

func openStore() (*store.Store, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(config, "session-detective")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	st, err := store.Open(filepath.Join(dir, "store.db"))
	if err != nil {
		return nil, fmt.Errorf("open the store in %s: %w", dir, err)
	}
	return st, nil
}

// Refresh ingests what is new in the source files of Claude Code, Codex and Antigravity.
func (a *App) Refresh() (ingest.Summary, error) {
	if a.openErr != nil {
		return ingest.Summary{}, a.openErr
	}
	roots, err := ingest.DefaultRoots()
	if err != nil {
		return ingest.Summary{}, err
	}
	a.refresh.Lock()
	defer a.refresh.Unlock()
	return ingest.Run(a.st, roots)
}

// Breakdown returns the measures of the filtered requests for each value of a dimension:
// "day", "source", "model", "effort" or "cliVersion".
func (a *App) Breakdown(filter store.Filter, dimension string) ([]store.Row, error) {
	if a.openErr != nil {
		return nil, a.openErr
	}
	return a.st.Breakdown(filter, dimension)
}

// Totals returns the measures of all the filtered requests.
func (a *App) Totals(filter store.Filter) (store.Measures, error) {
	if a.openErr != nil {
		return store.Measures{}, a.openErr
	}
	return a.st.Totals(filter)
}

// SkippedCount returns how many source records were left out because they could not be parsed.
func (a *App) SkippedCount() (int, error) {
	if a.openErr != nil {
		return 0, a.openErr
	}
	return a.st.SkippedCount()
}

// Tools returns how often each tool was called by the filtered requests, the most called first.
func (a *App) Tools(filter store.Filter) ([]store.CallRow, error) {
	if a.openErr != nil {
		return nil, a.openErr
	}
	return a.st.Tools(filter)
}

// Skills returns how often each skill was used by the filtered requests, the most used first.
func (a *App) Skills(filter store.Filter) ([]store.CallRow, error) {
	if a.openErr != nil {
		return nil, a.openErr
	}
	return a.st.Skills(filter)
}

// Sessions returns the sessions that have a filtered request, the most recently active first.
func (a *App) Sessions(filter store.Filter) ([]store.SessionRow, error) {
	if a.openErr != nil {
		return nil, a.openErr
	}
	return a.st.Sessions(filter)
}

// SessionDetail returns the usage of one whole session, with and without its subagents.
func (a *App) SessionDetail(id string) (store.SessionDetail, error) {
	if a.openErr != nil {
		return store.SessionDetail{}, a.openErr
	}
	return a.st.SessionDetail(id)
}
