#!/usr/bin/env bash
set -euo pipefail

project=$(cd "$(dirname "$0")/../../.." && pwd)
proof=$(mktemp -d /tmp/rex-hub-delivery-proof.XXXXXX)
scratch=$(mktemp -d /tmp/rxdelivery.XXXXXX)
socket="unix://$scratch/rex.sock"
test_home="$scratch/home"
state="$test_home/.config/rex/superagent.json"
test_rex=$(command -v rex)
test_python=$(command -v python3)
server_pid=
export RX_VERIFY_REAL_REX="$test_rex" RX_VERIFY_SOCKET="$socket"
export RX_VERIFY_FAULT="$scratch/fault" RX_VERIFY_FAULT_LOG="$proof/faults.txt"
export RX_VERIFY_PYTHON="$test_python" RX_VERIFY_SCRATCH="$scratch" RX_VERIFY_PROOF="$proof"
printf 'Evidence: %s\n' "$proof"

isolated_hub() {
  env -u REX_BLOCK -u REX_SESSION HOME="$test_home" REX_SERVER="$socket" \
    PATH="$scratch/bin:$PATH" "$hub_bin" "$@"
}

isolated_rex() {
  env -u REX_BLOCK -u REX_SESSION "$test_rex" --autostart=false -S "$socket" "$@"
}

cleanup() {
  if [[ -s "$test_home/.config/rex/supervisor.pid" ]]; then
    isolated_hub sa supervisor stop > "$proof/supervisor-stop.json" || true
  fi
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  if [[ -f "$test_home/.config/rex/supervisor.log" ]]; then
    cp "$test_home/.config/rex/supervisor.log" "$proof/supervisor.log"
  fi
  [[ ! -f "$state" ]] || cp "$state" "$proof/ledger.json"
  rm -rf -- "$scratch"
}
trap cleanup EXIT

mkdir -p "$scratch/bin" "$test_home/.config/rex"
hub_bin=${1:-"$scratch/rex-harness"}
if [[ $# == 0 ]]; then
  (cd "$project" && go build -o "$hub_bin" .)
fi
[[ "$hub_bin" == /* && -x "$hub_bin" ]]
printf '#!/bin/sh\nexit 0\n' > "$scratch/bin/ps"
cat > "$scratch/bin/rex" <<'WRAPPER'
#!/bin/bash
set -eu
[[ "${REX_SERVER:-}" == "$RX_VERIFY_SOCKET" ]] || exit 97
args=" $* "
fault=$(cat "$RX_VERIFY_FAULT")
if { [[ "$fault" == inventory ]] && [[ "$args" == *' ls --json '* ]]; } ||
   { [[ "$fault" == launch ]] && [[ "$args" == *' run '* ]]; }; then
  printf '%s\n' "$fault" >> "$RX_VERIFY_FAULT_LOG"
  printf 'connecting to API control: dial unix server.sock: connect: operation not permitted\n' >&2
  exit 4
fi
if [[ "$args" == *' run '* && "${!#}" == grok ]]; then
  launch=()
  for argument in "$@"; do
    case "$argument" in
      --interactive) launch+=(--shell=none) ;;
      grok) launch+=("$RX_VERIFY_PYTHON" "$RX_VERIFY_SCRATCH/prompt.py" "$RX_VERIFY_PROOF/queued-inbox.txt" '›' 0) ;;
      *) launch+=("$argument") ;;
    esac
  done
  exec "$RX_VERIFY_REAL_REX" --autostart=false "${launch[@]}"
fi
exec "$RX_VERIFY_REAL_REX" --autostart=false "$@"
WRAPPER
chmod +x "$scratch/bin/"*
printf 'healthy\n' > "$RX_VERIFY_FAULT"
printf '{"macos_enabled":false,"feishu_enabled":false}\n' > "$test_home/.config/rex/notify.json"
touch "$scratch/rex.lua" "$proof/router-inbox.txt" "$proof/queued-inbox.txt" "$proof/faults.txt"
printf '42\n' > "$proof/upstream.txt"

cat > "$scratch/prompt.py" <<'PY'
import os
from pathlib import Path
import sys
import time
import tty

inbox = Path(sys.argv[1])
prompt = sys.argv[2]
swallow = int(sys.argv[3])
echo_delay = float(sys.argv[4]) if len(sys.argv) > 4 else 0
tty.setcbreak(sys.stdin)
draft = ""
history = []
border = "─" * 50

def render():
    print("\033[3J\033[2J\033[H" + "\n".join(history + [
        border, f"{prompt} {draft}", border, "? for shortcuts   auto · Gemini 4 Neon"
    ]), flush=True)

render()
while data := os.read(sys.stdin.fileno(), 65536):
    for ch in data.decode("utf-8", errors="replace"):
        if ch in "\n\r" and draft:
            if swallow:
                swallow -= 1
                inbox.with_suffix(".enters").write_text("模拟第一次回车被吞，草稿仍在输入框\n")
            else:
                submitted = draft
                draft = ""
                if echo_delay:
                    render()
                    time.sleep(echo_delay)
                history.append(f"{prompt} {submitted}")
                with inbox.open("a") as out:
                    print(submitted, file=out)
        elif ord(ch) >= 32:
            draft += ch
    render()
PY

"$test_rex" server run --listen "$socket" --config "$scratch/rex.lua" \
  --state-dir "$scratch/state" --restore=false > "$proof/rex.log" 2>&1 &
server_pid=$!
for ((i = 0; i < 50; i++)); do
  [[ -S "$scratch/rex.sock" ]] && break
  sleep .1
done
isolated_rex server status --json > "$proof/rex-status.json"
jq -e --argjson pid "$server_pid" '.pid == $pid and .session_count == 0' "$proof/rex-status.json" >/dev/null

isolated_rex new super-agent --shell=none -c "$scratch" --json -- \
  "$test_python" "$scratch/prompt.py" "$proof/router-inbox.txt" '>' 1 1.2 > "$scratch/router.json"
isolated_rex new superagent-workers --shell=none -c "$scratch" --json -- \
  "$test_python" "$scratch/prompt.py" "$proof/upstream-inbox.txt" '›' 0 > "$scratch/worker.json"
router_session=$(jq -er .session_id "$scratch/router.json")
router_block=$(jq -er '.initial_windows[0].block_ids[0]' "$scratch/router.json")
worker_session=$(jq -er .session_id "$scratch/worker.json")
upstream_block=$(jq -er '.initial_windows[0].block_ids[0]' "$scratch/worker.json")
isolated_rex run -s "$worker_session" -c "$scratch" --focus=false --json -- \
  "$test_python" "$scratch/prompt.py" "$proof/hook-inbox.txt" '»' 0 > "$scratch/hook.json"
hook_block=$(jq -er '.block_ids[0]' "$scratch/hook.json")

jq -n --arg rs "$router_session" --arg rb "$router_block" --arg ws "$worker_session" \
  --arg ub "$upstream_block" --arg hb "$hook_block" --arg cwd "$scratch" \
  '{version:1,run_id:"isolated",router:{agent:"agy",rex_session:$rs,rex_block:$rb},workers:[
    {id:"upstream",codename:"#90",role:"前置验收",agent:"grok",status:"running",cwd:$cwd,rex_session:$ws,rex_block:$ub},
    {id:"hook-worker",codename:"#91",role:"停止钩子验收",agent:"codex",status:"running",cwd:$cwd,rex_session:$ws,rex_block:$hb}
  ],events:[]}' > "$state"

wait_for() {
  local label=$1 start=$SECONDS
  shift
  while (( SECONDS-start < 40 )); do
    if "$@"; then
      printf '%s（%ss）\n' "$label" "$((SECONDS-start))" | tee -a "$proof/checks.txt"
      return
    fi
    sleep .2
  done
  printf '验收超时：%s\n' "$label" >&2
  return 1
}
connected() { isolated_hub sa supervisor status | jq -e --argjson want "$1" '.alive and .rex_connected == $want' >/dev/null; }
hub_started() { isolated_hub sa supervisor start; }
router_capture() { isolated_rex capture -s "$router_session" -b "$router_block" --trim; }
queue_waiting() { jq -e --arg id "$queue_id" '.workers[] | select(.id==$id) | .status == "queued" and (.spawn_retry_at != null and (.spawn_retry_at | startswith("0001") | not))' "$state" >/dev/null; }
receipts_recorded() { jq -e '[.events[] | select(.kind=="completed" and .delivered_to_router and .router_delivery.evidence=="terminal_transcript")] | length == 2' "$state" >/dev/null; }
queued_running() { jq -e --arg id "$queue_id" '.workers[] | select(.id==$id) | .status=="running" and (.rex_block | length > 0)' "$state" >/dev/null; }
hook_consumed() { jq -e 'any(.events[]; .kind=="completed" and .worker_id=="hook-worker")' "$state" >/dev/null; }

hub_started | tee "$proof/supervisor-start.json"
jq -e '.started_new' "$proof/supervisor-start.json" >/dev/null
wait_for '后台监督员已连通隔离 Rex' connected true
isolated_hub sa dispatch --agent grok --role '排队验收' --project '隔离验收' \
  --cwd "$scratch" --task '接收前置交接' --after '#90' > "$proof/queued.json"
jq -e '.status=="queued"' "$proof/queued.json" >/dev/null
queue_id=$(jq -er .id "$proof/queued.json")

printf 'inventory\n' > "$RX_VERIFY_FAULT"
wait_for '监督员进入连接失败状态' connected false
isolated_rex block inspect -s "$worker_session" "$upstream_block" --json > "$proof/upstream-during-fault.json"
jq -e '[.workers[] | select(.codename=="#90" or .codename=="#91") | .status] == ["running","running"]
  and ([.events[] | select(.kind=="watchdog_alert")] | length == 0)' "$state" >/dev/null
cp "$state" "$proof/ledger-during-fault.json"

isolated_hub sa report --worker upstream --kind completed --summary '前置已验收，结果为 42' \
  --artifact "$proof/upstream.txt" > "$proof/report.json"
jq -e '.kind=="completed" and .delivered_to_router==false' "$proof/report.json" >/dev/null
printf '{"hook_event_name":"Stop","last_assistant_message":"验收完成。钩子结果已复核。"}\n' |
  env REX_BLOCK="$hook_block" HOME="$test_home" REX_SERVER="$socket" PATH="$scratch/bin:$PATH" "$hub_bin" sa codex-stop
wait_for 'Codex Stop 在 Rex 断连期间仍写入完工事件' hook_consumed
[[ ! -s "$proof/router-inbox.txt" ]]

printf 'launch\n' > "$RX_VERIFY_FAULT"
wait_for '补派收到 exit 4 后保留同一个排队助手' queue_waiting
wait_for '两条完工回执在主控提交后各留有送达证据' receipts_recorded
[[ -s "$proof/router-inbox.enters" ]]
router_capture > "$proof/router-after-delivery.txt"
for code in '#90' '#91'; do
  id=$(jq -er --arg code "$code" '.events[] | select(.kind=="completed" and .codename==$code) | .id' "$state")
  [[ $(grep -Fc "[回报 · $code · 完成] [$id]" "$proof/router-inbox.txt") == 1 ]]
  [[ $(grep -Fc "[回报 · $code · 完成] [$id]" "$proof/router-after-delivery.txt") == 1 ]]
done
printf '提交后短暂清空输入框，延迟显示回执期间未重复粘贴\n' | tee -a "$proof/checks.txt"

printf 'healthy\n' > "$RX_VERIFY_FAULT"
wait_for '连接恢复后自动拉起同一个排队助手' queued_running
queue_block=$(jq -er --arg id "$queue_id" '.workers[] | select(.id==$id) | .rex_block' "$state")
isolated_rex block inspect -s "$worker_session" "$queue_block" --json > "$proof/queued-pane.json"
wait_for '已在新窗格收到前置交接' grep -q '前置已验收' "$proof/queued-inbox.txt"

isolated_hub sa supervisor stop > "$proof/supervisor-restart-stop.json"
jq -e '.stopped' "$proof/supervisor-restart-stop.json" >/dev/null
hub_started > "$proof/supervisor-restart-start.json"
wait_for '只换监督员，新进程确认连通' connected true
isolated_rex server status --json | jq -e --argjson pid "$server_pid" '.pid == $pid' >/dev/null
router_capture > "$proof/router-after-restart.txt"
isolated_rex block inspect -s "$worker_session" "$queue_block" --json > "$proof/queued-pane-after-restart.json"
[[ $(grep -c ' · 完成\]' "$proof/router-inbox.txt") -eq 2 ]]
isolated_hub sa supervisor status > "$proof/supervisor-status.json"

printf 'inventory\n' > "$RX_VERIFY_FAULT"
blocked_home="$scratch/blocked-home"
if env -u REX_BLOCK -u REX_SESSION HOME="$blocked_home" REX_SERVER="$socket" PATH="$scratch/bin:$PATH" \
  "$hub_bin" sa supervisor start > "$proof/restricted-start.txt" 2>&1; then
  printf '受限启动竟然成功\n' >&2
  exit 1
fi
grep -q 'operation not permitted' "$proof/restricted-start.txt"
[[ ! -e "$blocked_home/.config/rex/supervisor.pid" ]]
printf '权限受限的调用者无法注册一个假在线监督员\n' | tee -a "$proof/checks.txt"
