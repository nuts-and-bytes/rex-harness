package superagent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// StructuredRunResult is written by a Worker or its Stop Hook into REX_RESULT_FILE
// so the supervisor can ingest completion state and artifacts deterministically
// without relying on fragile terminal screen scraping.
type StructuredRunResult struct {
	WorkerID   string    `json:"worker_id"`
	Status     string    `json:"status"` // "completed" | "failed" | "decision_needed"
	Summary    string    `json:"summary"`
	Artifacts  []string  `json:"artifacts,omitempty"`
	ExitCode   int       `json:"exit_code"`
	FinishedAt time.Time `json:"finished_at"`
}

// AgentAdapter abstracts engine-specific CLI invocation and structured completion channels
// (inspired by Multica's provider adapter layer), making it trivial to add new CLIs
// (codex, agy, grok, claude, opencode, etc.) without tangling runtime orchestration.
type AgentAdapter interface {
	Name() string
	CompletionChannel() string // "structured_stop_hook" | "structured_result_file" | "pane_fallback"
	SupportsWorktree() bool
	ResultFilePath(stateDir, workerID string) string
}

type baseAdapter struct {
	name             string
	channel          string
	supportsWorktree bool
}

func (a baseAdapter) Name() string              { return a.name }
func (a baseAdapter) CompletionChannel() string { return a.channel }
func (a baseAdapter) SupportsWorktree() bool    { return a.supportsWorktree }
func (a baseAdapter) ResultFilePath(stateDir, workerID string) string {
	return filepath.Join(stateDir, "results", workerID+".json")
}

var adapterRegistry = map[string]AgentAdapter{
	"codex": baseAdapter{name: "codex", channel: "structured_stop_hook", supportsWorktree: true},
	"agy":   baseAdapter{name: "agy", channel: "structured_result_file", supportsWorktree: true},
	"grok":  baseAdapter{name: "grok", channel: "structured_result_file", supportsWorktree: false},
	"claude": baseAdapter{name: "claude", channel: "structured_result_file", supportsWorktree: true},
}

// GetAgentAdapter returns the registered adapter for an engine name (falling back to codex).
func GetAgentAdapter(agent string) AgentAdapter {
	key := strings.ToLower(strings.TrimSpace(agent))
	if ad, ok := adapterRegistry[key]; ok {
		return ad
	}
	return adapterRegistry["codex"]
}

// ListAgentAdapters returns all registered CLI adapters sorted by name.
func ListAgentAdapters() []AgentAdapter {
	out := make([]AgentAdapter, 0, len(adapterRegistry))
	for _, ad := range adapterRegistry {
		out = append(out, ad)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// WriteStructuredResult atomically persists a Worker's structured outcome to REX_RESULT_FILE.
func WriteStructuredResult(path string, res StructuredRunResult) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("result path is empty")
	}
	if res.FinishedAt.IsZero() {
		res.FinishedAt = time.Now()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, raw, 0o644)
}

func (r *Runtime) structuredResultsDir() string {
	base := ActiveStateDir()
	if r.path != "" && r.path != DefaultPath() {
		base = filepath.Dir(r.path)
	}
	return filepath.Join(base, "results")
}

// processStructuredResults ingests any structured JSON result files dropped by workers/hooks
// and transitions worker state without needing terminal screen capture.
func (r *Runtime) processStructuredResults() {
	dir := r.structuredResultsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		fullPath := filepath.Join(dir, ent.Name())
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		var res StructuredRunResult
		if json.Unmarshal(raw, &res) != nil || strings.TrimSpace(res.WorkerID) == "" {
			continue
		}
		kind := EventCompleted
		switch strings.ToLower(strings.TrimSpace(res.Status)) {
		case "failed":
			kind = EventFailed
		case "decision_needed":
			kind = EventDecisionNeeded
		}
		_, _ = r.ReportEvent(ReportRequest{
			WorkerID:  res.WorkerID,
			Kind:      kind,
			Summary:   strings.TrimSpace(res.Summary),
			Artifacts: res.Artifacts,
		})
		_ = os.Remove(fullPath)
	}
}
