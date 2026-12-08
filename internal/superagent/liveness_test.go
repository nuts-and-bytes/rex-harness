package superagent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
)

func newLivenessTestRuntime(t *testing.T) (*Runtime, func(string)) {
	t.Helper()
	r := newTestRuntime(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	modePath := filepath.Join(dir, "mode")
	t.Setenv("HOME", dir)
	t.Setenv("REX_TEST_MODE_PATH", modePath)
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte(`#!/bin/sh
mode=$(cat "$REX_TEST_MODE_PATH")
while [ "${1#--autostart=}" != "$1" ] || [ "${1#--timeout=}" != "$1" ]; do shift; done
dial_error() {
  echo 'Error: REX_SERVER: connecting to Rex server unix:///tmp/rex.sock: connecting to API control: failed to WebSocket dial: dial unix /tmp/rex.sock: connect: operation not permitted' >&2
  exit 4
}
case "$1" in
  ls)
    case "$mode" in
      unreachable) dial_error ;;
      bad-json) printf 'null\n'; exit 0 ;;
    esac
    printf '{"sessions":[{"session_id":"sess","label":"superagent-workers"}]}\n'
    ;;
  block)
    case "$mode" in
      blocks-unreachable) dial_error ;;
      missing) printf '{"blocks":[]}\n'; exit 0 ;;
    esac
    printf '{"blocks":[{"block_id":"existing-worker"},{"block_id":"queued-worker"}]}\n'
    ;;
  new) echo 'must not create a session after a failed lookup' >&2; exit 99 ;;
  run)
    case "$mode" in
      launch-unreachable) dial_error ;;
      launch-no-socket)
        echo 'Error: REX_SERVER: no Rex server is running at /tmp/rex.sock, and autostart is disabled' >&2
        exit 4
        ;;
      launch-rejected) echo 'Error: invalid spawn command' >&2; exit 2 ;;
    esac
    printf '{"block_ids":["queued-worker"]}\n'
    ;;
  capture) printf 'Codex ready, 100%% context left\n' ;;
  send|send-key) ;;
  *) exit 99 ;;
esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	r.rex = rexctl.New()
	return r, func(mode string) {
		t.Helper()
		if err := os.WriteFile(modePath, []byte(mode), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWatchdogSocketFailurePreservesLiveWorker(t *testing.T) {
	for _, mode := range []string{"unreachable", "blocks-unreachable", "bad-json"} {
		t.Run(mode, func(t *testing.T) {
			r, setMode := newLivenessTestRuntime(t)
			old := time.Now().Add(-time.Minute)
			r.state.Workers = []WorkerTask{{
				ID: "wk-existing", Codename: "#01", Agent: "codex", RexSession: "sess",
				RexBlock: "existing-worker", Status: WorkerRunning, CreatedAt: old, UpdatedAt: old,
			}}
			r.saveLocked()
			setMode(mode)
			r.watchdogTick(false)
			st := r.Snapshot()
			if w := st.Workers[0]; w.Status != WorkerRunning || w.WatchdogWarned || len(st.Events) != 0 {
				t.Fatalf("Rex read error looked like a worker exit: %+v, events: %+v", w, st.Events)
			}
			setMode("ok")
			r.watchdogTick(false)
			if w := r.Snapshot().Workers[0]; w.Status != WorkerRunning || w.RexBlock != "existing-worker" {
				t.Fatalf("live worker did not survive recovery: %+v", w)
			}
		})
	}
}

func TestWatchdogRequiresLaunchGraceAndTwoAuthoritativeMisses(t *testing.T) {
	r, setMode := newLivenessTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{{
		ID: "wk-existing", Codename: "#01", Agent: "codex", RexSession: "sess",
		RexBlock: "existing-worker", Status: WorkerWaiting, RexStartedAt: now,
		CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour),
	}}
	r.saveLocked()
	setMode("missing")
	r.watchdogTick(false)
	if len(r.workerPaneMisses) != 0 || len(r.Snapshot().Events) != 0 {
		t.Fatal("a pane created inside the launch grace period was suspected missing")
	}

	r.state.Workers[0].RexStartedAt = now.Add(-time.Minute)
	r.saveLocked()
	r.watchdogTick(false)
	miss, noted := r.workerPaneMisses["wk-existing"]
	if !noted || len(r.Snapshot().Events) != 0 {
		t.Fatal("the first successful absence check must be recorded without raising an exit alert")
	}
	miss.first = now.Add(-time.Minute)
	r.workerPaneMisses["wk-existing"] = miss
	setMode("unreachable")
	r.watchdogTick(false)
	setMode("missing")
	r.watchdogTick(false)
	if len(r.Snapshot().Events) != 0 {
		t.Fatal("a connection failure between observations must reset the missing pane evidence")
	}

	r.workerPaneMisses["wk-existing"] = miss
	r.watchdogTick(false)
	r.watchdogTick(false)
	st := r.Snapshot()
	if w := st.Workers[0]; w.Status != WorkerFailed || !w.WatchdogWarned || w.RexBlock != "" {
		t.Fatalf("confirmed exit failed to persist or left a stale pane to reap: %+v", w)
	}
	if len(st.Events) != 1 || st.Events[0].Kind != EventWatchdogAlert {
		t.Fatalf("expected exactly one exit event, got %+v", st.Events)
	}
}

func TestAfterQueueRetriesRexConnectionFailure(t *testing.T) {
	r, setMode := newLivenessTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{
		{ID: "wk-upstream", Codename: "#01", Status: WorkerDone, CreatedAt: now, UpdatedAt: now},
		{ID: "wk-downstream", Codename: "#02", Agent: "codex", Status: WorkerQueued,
			DependsOn: []string{"#01"}, CreatedAt: now, UpdatedAt: now},
	}
	r.saveLocked()
	assertQueued := func() {
		t.Helper()
		st := r.Snapshot()
		if w := st.Workers[1]; w.Status != WorkerQueued || w.ID != "wk-downstream" || w.RexBlock != "" {
			t.Fatalf("socket failure dropped the queued task: %+v", w)
		}
		for _, ev := range st.Events {
			if ev.Kind == EventFailed || ev.Kind == EventSpawned {
				t.Fatalf("premature terminal/spawn event: %+v", ev)
			}
		}
	}
	for _, mode := range []string{"unreachable", "launch-unreachable", "launch-no-socket"} {
		setMode(mode)
		if got := r.ProcessQueue(); got != 0 {
			t.Fatalf("ProcessQueue launched %d tasks with simulated %s", got, mode)
		}
		assertQueued()
		r.state.Workers[1].SpawnRetryAt = time.Now().Add(-time.Minute)
		r.saveLocked()
	}
	setMode("ok")
	if got := r.ProcessQueue(); got != 1 {
		t.Fatalf("ProcessQueue launched %d tasks after recovery", got)
	}
	st := r.Snapshot()
	if w := st.Workers[1]; w.Status != WorkerRunning || w.RexBlock != "queued-worker" {
		t.Fatalf("same queued task did not recover: %+v", w)
	}
	if got := r.ProcessQueue(); got != 0 {
		t.Fatalf("ProcessQueue launched %d duplicate tasks after recovery", got)
	}
	if len(st.Events) != 1 || st.Events[0].Kind != EventSpawned || !strings.Contains(st.Events[0].Summary, "自动补位") {
		t.Fatalf("expected one spawn event, got %+v", st.Events)
	}
}

func TestQueueDoesNotRetryRejectedLaunch(t *testing.T) {
	r, setMode := newLivenessTestRuntime(t)
	now := time.Now()
	r.state.Workers = []WorkerTask{{
		ID: "wk-queued", Codename: "#01", Agent: "codex", Status: WorkerQueued,
		CreatedAt: now, UpdatedAt: now,
	}}
	r.saveLocked()
	setMode("launch-rejected")
	if got := r.ProcessQueue(); got != 0 {
		t.Fatalf("ProcessQueue launched %d tasks despite rejection", got)
	}
	if w := r.Snapshot().Workers[0]; w.Status != WorkerFailed || !strings.Contains(w.Summary, "invalid spawn command") {
		t.Fatalf("expected launch rejection to be surfaced instead of retried: %+v", w)
	}
}
