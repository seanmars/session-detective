package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"session-detective/internal/ingest"
	"session-detective/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// App is the Wails service whose methods the frontend calls through the bindings.
type App struct {
	st      *store.Store
	openErr error // why the store could not be opened; every method returns it

	refresh sync.Mutex // one ingest, export or import at a time: an export holds the data of one moment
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

const exportFilter = "*.sqlite"

// chosen returns the path that a file dialog gave, or "" when the user chose no file.
// Windows reports a closed dialog as an error and the other systems as an empty path, and Wails
// has no error value to tell a closed dialog from a failed one: both mean that no file was chosen.
func chosen(path string, err error) string {
	if err != nil {
		return ""
	}
	return path
}

// ExportData asks the user for a file and writes the session data of the store to it.
// It returns the file's path, or "" when the user chose no file.
func (a *App) ExportData() (string, error) {
	if a.openErr != nil {
		return "", a.openErr
	}
	path := chosen(application.Get().Dialog.SaveFile().
		SetFilename("session-detective-"+time.Now().Format("20060102")+".sqlite").
		AddFilter("Session Detective export", exportFilter).
		PromptForSingleSelection())
	if path == "" {
		return "", nil
	}
	a.refresh.Lock()
	defer a.refresh.Unlock()
	return path, a.st.Export(path)
}

// Imported says what ImportData did.
type Imported struct {
	Path          string `json:"path"`          // the export file; "" when the user chose no file
	RequestsAdded int    `json:"requestsAdded"` // requests the store did not hold before
}

// ImportData asks the user for an export file and adds its session data to the store.
func (a *App) ImportData() (Imported, error) {
	if a.openErr != nil {
		return Imported{}, a.openErr
	}
	path := chosen(application.Get().Dialog.OpenFile().
		AddFilter("Session Detective export", exportFilter).
		PromptForSingleSelection())
	if path == "" {
		return Imported{}, nil
	}
	a.refresh.Lock()
	defer a.refresh.Unlock()
	added, err := a.st.Import(path)
	return Imported{Path: path, RequestsAdded: added}, err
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
