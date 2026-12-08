#!/usr/bin/env bash
set -euo pipefail

project=$(cd "$(dirname "$0")/../../.." && pwd)
rex_cli=$(command -v rex)
python_cli=$(command -v python3)
proof=$(mktemp -d /tmp/rex-hub-steer-proof.XXXXXX)
scratch=$(mktemp -d /tmp/rxsteer.XXXXXX)
socket="unix://$scratch/rex.sock"
proof_home="$scratch/home"
server_pid=
printf 'Evidence: %s\n' "$proof"

cleanup() {
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf -- "$scratch"
}
trap cleanup EXIT

isolated_rex() {
  env -u REX_BLOCK -u REX_SESSION "$rex_cli" --autostart=false -S "$socket" "$@"
}

hub_bin=${1:-"$scratch/rex-hub"}
if [[ $# == 0 ]]; then
  (cd "$project" && go build -o "$hub_bin" .)
fi
[[ "$hub_bin" == /* && -x "$hub_bin" ]]
mkdir -p "$proof_home/.config/rex"
touch "$scratch/rex.lua"

cat > "$scratch/worker.py" <<'PY'
import os
import select
import sys
import time
import tty

received_path, transitions_path = sys.argv[1:]
tty.setraw(sys.stdin)
divider = '────────────────────────────────────────────────────────────────────────────────'
history = '» Old task\n\n• Working (18s • esc to interrupt)\n• Conversation compacted\n• Old task ended\n'
text = bytearray()
accepted = ''
enters = 0
compacting_until = None

def render():
    state = '» ' + (text.decode('utf-8', 'replace') or 'Ask Codex to do anything')
    if compacting_until is not None:
        status = '• Compacting conversation...'
    elif accepted:
        status = '» ' + accepted + '\n\n• Working (1s • esc to interrupt)'
    else:
        status = ''
    screen = f'{history}\n{status}\n\n{divider}\n{state}\n{divider}\n  GPT-6.2 · demo\n  ← for agents · ? for shortcuts'
    sys.stdout.write('\033[3J\033[2J\033[H' + screen.replace('\n', '\r\n'))
    sys.stdout.flush()

render()
while True:
    if compacting_until is not None and time.monotonic() >= compacting_until:
        compacting_until = None
        render()
        with open(transitions_path, 'a') as transitions:
            transitions.write('COMPACTION_CLEARED\n')
    if not select.select([sys.stdin], [], [], .05)[0]:
        continue
    raw = os.read(sys.stdin.fileno(), 8192)
    if not raw:
        break
    for byte in raw:
        if byte not in (10, 13):
            text.append(byte)
            continue
        enters += 1
        with open(transitions_path, 'a') as transitions:
            transitions.write(f'ENTER_{enters}\n')
        if enters == 1:
            # Simulate the interactive CLI retaining the draft when compaction
            # starts during the first Enter. Keep the original bytes visible.
            compacting_until = time.monotonic() + 1.2
        elif compacting_until is None and text:
            accepted = text.decode('utf-8')
            text.clear()
            with open(received_path, 'a') as received:
                received.write(accepted + '\n')
    render()
PY

"$rex_cli" server run --listen "$socket" --config "$scratch/rex.lua" \
  --state-dir "$scratch/state" --restore=false > "$proof/rex.log" 2>&1 &
server_pid=$!
for ((attempt = 0; attempt < 40; attempt++)); do
  [[ -S "$scratch/rex.sock" ]] && break
  sleep .1
done
isolated_rex server status --json | jq -e --argjson pid "$server_pid" \
  '.pid == $pid and .session_count == 0' >/dev/null

isolated_rex new steer-replay --shell=none -c "$scratch" --json -- \
  "$python_cli" "$scratch/worker.py" "$proof/accepted.txt" "$proof/transitions.txt" > "$proof/worker.json"
worker_session=$(jq -er .session_id "$proof/worker.json")
worker_block=$(jq -er '.initial_windows[0].block_ids[0]' "$proof/worker.json")
jq -n --arg s "$worker_session" --arg b "$worker_block" \
  '{version:1, workers:[{id:"steer-replay",codename:"#99",agent:"codex",status:"running",rex_session:$s,rex_block:$b}]}' \
  > "$proof_home/.config/rex/superagent.json"

for ((attempt = 0; attempt < 40; attempt++)); do
  isolated_rex capture -b "$worker_block" --trim > "$proof/worker-before.txt"
  grep -q 'Ask Codex to do anything' "$proof/worker-before.txt" && break
  sleep .1
done
grep -q 'Ask Codex to do anything' "$proof/worker-before.txt"
message='验货：第一下回车被压缩吞掉后，原本的长指令应只提交一次，并进入 Working。'
message="$message $message $message"
env -u REX_BLOCK -u REX_SESSION HOME="$proof_home" REX_SERVER="$socket" \
  "$hub_bin" sa steer --worker '#99' --message "$message" | tee "$proof/steer.json"
jq -e '.ok == true and .status == "submitted" and .enter_retries == 1' "$proof/steer.json" >/dev/null
isolated_rex capture -b "$worker_block" --trim > "$proof/worker-after.txt"
diff -u <(printf 'ENTER_1\nCOMPACTION_CLEARED\nENTER_2\n') "$proof/transitions.txt"
[[ $(wc -l < "$proof/accepted.txt") -eq 1 ]]
grep -Fq "$message" "$proof/accepted.txt"
grep -Fq 'Working (1s' "$proof/worker-after.txt"
jq -e '.workers[0].steer_count == 1 and .workers[0].status == "running"' \
  "$proof_home/.config/rex/superagent.json" >/dev/null
printf '通过：第一次回车被吞，压缩结束后只补一次回车，长指令只提交一次，窗格进入 Working。\n' | tee "$proof/checks.txt"
