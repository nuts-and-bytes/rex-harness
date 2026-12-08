#!/usr/bin/env bash
set -euo pipefail

project=$(cd "$(dirname "$0")/../../.." && pwd)
fixture="$project/internal/superagent/testdata/agy-command-approval.txt"
rex_cli=$(command -v rex)
proof=$(mktemp -d /tmp/rex-hub-approval-proof.XXXXXX)
scratch=$(mktemp -d /tmp/rxverify.XXXXXX)
server_pid=
supervisor_started=false
socket="unix://$scratch/rex.sock"
proof_home="$scratch/isolation"
printf 'Evidence: %s\n' "$proof"

isolated_hub() {
  env -u REX_BLOCK -u REX_SESSION HOME="$proof_home" REX_SERVER="$socket" \
    PATH="$scratch/bin:$PATH" "$hub_bin" "$@"
}

isolated_rex() {
  env -u REX_BLOCK -u REX_SESSION "$rex_cli" --autostart=false -S "$socket" "$@"
}

cleanup() {
  if "$supervisor_started"; then
    isolated_hub sa supervisor stop > "$proof/supervisor-stop.json" || true
  fi
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf -- "$scratch"
}
trap cleanup EXIT

mkdir -p "$scratch/bin" "$proof_home/.config/rex"
hub_bin=${1:-"$scratch/rex-hub"}
if [[ $# == 0 ]]; then
  (cd "$project" && go build -o "$hub_bin" .)
fi
[[ "$hub_bin" == /* && -x "$hub_bin" ]]

# The isolated supervisor may inspect process pressure, but must not see or
# clean up any processes belonging to the live workstation.
printf '#!/bin/sh\nexit 0\n' > "$scratch/bin/ps"
chmod +x "$scratch/bin/ps"
touch "$scratch/rex.lua" "$proof/router-inbox.txt" "$proof/worker-input.txt"

"$rex_cli" server run --listen "$socket" --config "$scratch/rex.lua" \
  --state-dir "$scratch/state" --restore=false > "$proof/rex.log" 2>&1 &
server_pid=$!
for ((attempt = 0; attempt < 40; attempt++)); do
  [[ -S "$scratch/rex.sock" ]] && break
  sleep .1
done
isolated_rex server status --json > "$proof/rex-status.json"
jq -e --argjson pid "$server_pid" '.pid == $pid and .session_count == 0' "$proof/rex-status.json" >/dev/null

cat > "$scratch/router.py" <<'PY'
import sys
import termios

mode = termios.tcgetattr(sys.stdin)
mode[3] &= ~termios.ECHO
termios.tcsetattr(sys.stdin, termios.TCSANOW, mode)
print("Router ready", flush=True)
for line in sys.stdin:
    with open(sys.argv[1], "a") as received:
        received.write(line)
PY
cat > "$scratch/worker.py" <<'PY'
from pathlib import Path
import os
import select
import sys
import tty

mode_file, fixture, received = map(Path, sys.argv[1:])
tty.setcbreak(sys.stdin)
mode = None
while True:
    requested = mode_file.read_text().strip()
    if requested != mode:
        mode = requested
        sys.stdout.write("\033[3J\033[2J\033[H")
        if mode == "approval":
            sys.stdout.write(fixture.read_text())
        else:
            sys.stdout.write('Worker resumed\nfmt.Println("Checks passed")\n')
        sys.stdout.flush()
    if select.select([sys.stdin], [], [], .1)[0]:
        with received.open("ab") as sink:
            sink.write(os.read(sys.stdin.fileno(), 4096))
PY

set_worker_screen() {
  printf '%s\n' "$1" > "$scratch/mode.next"
  mv "$scratch/mode.next" "$scratch/mode"
}

set_worker_screen approval
python_cli=$(command -v python3)
isolated_rex new super-agent --shell=none -c "$scratch" --json -- \
  "$python_cli" "$scratch/router.py" "$proof/router-inbox.txt" > "$scratch/router.json"
isolated_rex new superagent-workers --shell=none -c "$scratch" --json -- \
  "$python_cli" "$scratch/worker.py" "$scratch/mode" "$fixture" "$proof/worker-input.txt" > "$scratch/worker.json"
router_session=$(jq -er .session_id "$scratch/router.json")
router_block=$(jq -er '.initial_windows[0].block_ids[0]' "$scratch/router.json")
worker_session=$(jq -er .session_id "$scratch/worker.json")
worker_block=$(jq -er '.initial_windows[0].block_ids[0]' "$scratch/worker.json")

capture_worker() {
  isolated_rex capture -s "$worker_session" -b "$worker_block" --trim
}

jq -n --arg router_session "$router_session" --arg router_block "$router_block" \
  --arg worker_session "$worker_session" --arg worker_block "$worker_block" \
  '{version:1, router:{agent:"agy",rex_session:$router_session,rex_block:$router_block},
    workers:[{id:"approval-replay",codename:"#99",role:"验货助手",status:"running",agent:"agy",
              rex_session:$worker_session,rex_block:$worker_block}], events:[]}' \
  > "$proof_home/.config/rex/superagent.json"

for ((attempt = 0; attempt < 40; attempt++)); do
  capture_worker > "$proof/worker-first-approval.txt"
  isolated_rex capture -s "$router_session" -b "$router_block" --trim > "$proof/router-ready.txt"
  if grep -q 'Yes, run command' "$proof/worker-first-approval.txt" && grep -q 'Router ready' "$proof/router-ready.txt"; then
    break
  fi
  sleep .1
done
grep -q 'Yes, run command' "$proof/worker-first-approval.txt"
grep -q 'Router ready' "$proof/router-ready.txt"

notice_count() {
  awk '/^\[回报 · #99 · 待定\]/{count++} END{print count+0}' "$proof/router-inbox.txt"
}
wait_for_notice() {
  local want=$1 start=$SECONDS
  while (( SECONDS - start < 17 )); do
    if [[ $(notice_count) == "$want" ]]; then
      printf 'Notice %s arrived after %ss\n' "$want" "$((SECONDS - start))" | tee -a "$proof/checks.txt"
      return
    fi
    sleep .2
  done
  printf 'Timed out waiting for notice %s\n' "$want" >&2
  return 1
}

isolated_hub sa supervisor start | tee "$proof/supervisor-start.json"
supervisor_started=true
jq -e '.started_new == true' "$proof/supervisor-start.json" >/dev/null
wait_for_notice 1
jq -e '.workers[0].status == "waiting"' "$proof_home/.config/rex/superagent.json" >/dev/null
sleep 16
[[ $(notice_count) == 1 ]]
printf 'One notice while the same approval stayed open\n' | tee -a "$proof/checks.txt"

set_worker_screen resumed
sleep 16
capture_worker > "$proof/worker-resumed.txt"
grep -q 'Worker resumed' "$proof/worker-resumed.txt"
[[ $(notice_count) == 1 ]]
jq -e '.workers[0].status == "running"' "$proof_home/.config/rex/superagent.json" >/dev/null
printf 'Normal code output sent no approval notice\n' | tee -a "$proof/checks.txt"

set_worker_screen approval
wait_for_notice 2
capture_worker > "$proof/worker-second-approval.txt"
grep -q 'Yes, run command' "$proof/worker-second-approval.txt"
[[ ! -s "$proof/worker-input.txt" ]]
isolated_hub sa supervisor status | tee "$proof/supervisor-status.json"
jq -e '.alive == true' "$proof/supervisor-status.json" >/dev/null
jq -e '.workers[0].status == "waiting"' "$proof_home/.config/rex/superagent.json" >/dev/null
grep -Fq "printf 'sample only' > /tmp/rex-approval-sample/approval-probe.txt" "$proof/router-inbox.txt"
printf 'Same approval notified after recovery. Worker got no input and returned to waiting.\n' | tee -a "$proof/checks.txt"
