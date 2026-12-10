package superagent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// VerifierResult records one deterministic command/script verification execution.
type VerifierResult struct {
	Name       string `json:"name"`
	Command    string `json:"command"`
	Passed     bool   `json:"passed"`
	ExitCode   int    `json:"exit_code"`
	Output     string `json:"output,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// VerifierReport summarizes all deterministic verifiers executed at completion gate time.
type VerifierReport struct {
	Passed  bool             `json:"passed"`
	Results []VerifierResult `json:"results,omitempty"`
}

const verifierTimeout = 60 * time.Second

// RunCompletionVerifiers executes deterministic verifiers ("Write Verifiers, Not Just Prompts"):
//  1. Explicit WorkerTask.VerifyCmd (from `--verify` or an Agent Profile)
//  2. Project-local executable checks in `<stateDir>/flywheel/checks/verify-*.{sh,py}`
//
// Any non-zero exit fails the completion gate and returns exact stdout/stderr so the worker
// can self-repair without human intervention.
func (r *Runtime) RunCompletionVerifiers(w WorkerTask) VerifierReport {
	rep := VerifierReport{Passed: true}
	workDir := strings.TrimSpace(w.WorktreePath)
	if workDir == "" {
		workDir = strings.TrimSpace(w.Cwd)
	}
	if workDir == "" {
		workDir, _ = os.Getwd()
	}

	type checkItem struct {
		name string
		cmd  string
	}
	var checks []checkItem

	if vc := strings.TrimSpace(w.VerifyCmd); vc != "" {
		checks = append(checks, checkItem{name: "verify_cmd", cmd: vc})
	}

	// Only auto-run project-local `verify-*.sh` / `verify-*.py` scripts from this workspace's checks dir
	// (avoid running unrelated legacy global checks on new projects).
	checksDir := filepath.Join(r.flywheelDir(), "checks")
	if entries, err := os.ReadDir(checksDir); err == nil {
		var names []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			n := e.Name()
			if strings.HasPrefix(n, "verify-") && (strings.HasSuffix(n, ".sh") || strings.HasSuffix(n, ".py")) {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			full := filepath.Join(checksDir, n)
			if strings.HasSuffix(n, ".py") {
				checks = append(checks, checkItem{name: n, cmd: fmt.Sprintf("python3 %q", full)})
			} else {
				checks = append(checks, checkItem{name: n, cmd: fmt.Sprintf("bash %q", full)})
			}
		}
	}

	if len(checks) == 0 {
		return rep
	}

	for _, chk := range checks {
		res := executeDeterministicVerifier(chk.name, chk.cmd, workDir, w)
		rep.Results = append(rep.Results, res)
		if !res.Passed {
			rep.Passed = false
			break // Fail fast and bounce raw stderr back to the worker
		}
	}
	return rep
}

func executeDeterministicVerifier(name, command, workDir string, w WorkerTask) VerifierResult {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), verifierTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "zsh", "-lc", command)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = append(os.Environ(),
		"REX_PROJECT="+w.Project,
		"REX_WORKER_ID="+w.ID,
		"REX_WORKER_CWD="+workDir,
	)

	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	elapsed := time.Since(start).Milliseconds()

	out := strings.TrimSpace(buf.String())
	if runes := []rune(out); len(runes) > 360 {
		out = "…" + string(runes[len(runes)-359:])
	}

	if err == nil {
		return VerifierResult{
			Name:       name,
			Command:    command,
			Passed:     true,
			ExitCode:   0,
			Output:     out,
			DurationMs: elapsed,
		}
	}

	code := 1
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if ctx.Err() == context.DeadlineExceeded {
		code = 124
		out = strings.TrimSpace(out + " [verifier timeout 60s]")
	}
	return VerifierResult{
		Name:       name,
		Command:    command,
		Passed:     false,
		ExitCode:   code,
		Output:     out,
		DurationMs: elapsed,
	}
}
